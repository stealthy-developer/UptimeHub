// Package domains finds out until when a domain name is registered. It asks
// the registries with RDAP, the successor of WHOIS, which needs no account.
package domains

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"
)

var (
	// ErrNotTold is returned when the registry doesn't tell when a domain runs
	// out. Some countries' registries don't.
	ErrNotTold = errors.New("the registry doesn't tell when this domain runs out")
	// ErrNoList is returned when not even the list of registries can be read,
	// so that asking for other domains is no use either
	ErrNoList = errors.New("the list of registries can't be read")
)

const (
	// List is IANA's list of who is the registry of which domains
	List = "https://data.iana.org/rdap/dns.json"

	listAge   = 7 * 24 * time.Hour
	maxAnswer = 4 << 20
)

// Registries asks the registries of the world
type Registries struct {
	list   string // address of the list
	client *http.Client

	mu     sync.Mutex
	base   map[string]string // the registry's address by the end of the name, such as com
	readAt time.Time
}

// NewRegistries creates it; nothing is asked until Expiry is called
func NewRegistries() *Registries {
	return &Registries{list: List, client: &http.Client{
		Timeout: 15 * time.Second,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= 5 || (req.URL.Scheme != "https" && via[0].URL.Scheme == "https") {
				return errors.New("redirected to somewhere else")
			}
			return nil
		},
	}}
}

// Expiry returns when a domain (such as example.com) runs out
func (r *Registries) Expiry(ctx context.Context, domain string) (time.Time, error) {
	registry, err := r.registryOf(ctx, domain)
	if err != nil {
		return time.Time{}, err
	}
	var answer struct {
		Events []struct {
			Action string `json:"eventAction"`
			Date   string `json:"eventDate"`
		} `json:"events"`
	}
	status, err := r.get(ctx, registry+"domain/"+url.PathEscape(domain), &answer)
	if status == http.StatusNotFound {
		return time.Time{}, ErrNotTold
	}
	if err != nil {
		return time.Time{}, err
	}
	for _, event := range answer.Events {
		if event.Action != "expiration" {
			continue
		}
		if at, err := time.Parse(time.RFC3339, event.Date); err == nil {
			return at.UTC().Truncate(time.Second), nil
		}
	}
	return time.Time{}, ErrNotTold
}

// registryOf returns the address of a domain's registry, with a slash at the
// end
func (r *Registries) registryOf(ctx context.Context, domain string) (string, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.base == nil || time.Since(r.readAt) > listAge {
		if err := r.readList(ctx); err != nil && r.base == nil {
			return "", fmt.Errorf("%w: %w", ErrNoList, err)
		}
	}
	// The list has ends such as com, and could have some with a dot
	for end := domain; ; {
		_, rest, more := strings.Cut(end, ".")
		if !more {
			return "", ErrNotTold
		}
		if base, ok := r.base[rest]; ok {
			return base, nil
		}
		end = rest
	}
}

func (r *Registries) readList(ctx context.Context) error {
	var list struct {
		Services [][][]string `json:"services"` // pairs of ends and addresses
	}
	if _, err := r.get(ctx, r.list, &list); err != nil {
		return err
	}
	base := map[string]string{}
	for _, entry := range list.Services {
		if len(entry) != 2 {
			continue
		}
		address := ""
		for _, a := range entry[1] {
			if strings.HasPrefix(a, "https://") {
				address = strings.TrimSuffix(a, "/") + "/"
				break
			}
		}
		if address == "" {
			continue
		}
		for _, end := range entry[0] {
			base[strings.ToLower(end)] = address
		}
	}
	if len(base) == 0 {
		return errors.New("it is empty")
	}
	r.base, r.readAt = base, time.Now()
	return nil
}

// get reads a JSON answer into out, and returns the status code when there was
// an answer
func (r *Registries) get(ctx context.Context, address string, out interface{}) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Accept", "application/rdap+json, application/json")
	req.Header.Set("User-Agent", "UptimeHub")
	resp, err := r.client.Do(req)
	if err != nil {
		return 0, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return resp.StatusCode, fmt.Errorf("the registry answered with status %d", resp.StatusCode)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxAnswer)).Decode(out); err != nil {
		return resp.StatusCode, fmt.Errorf("the registry's answer can't be read: %w", err)
	}
	return resp.StatusCode, nil
}
