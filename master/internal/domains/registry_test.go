package domains

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

func TestExpiry(t *testing.T) {
	var asked []string
	var server *httptest.Server
	listOK := true
	server = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked = append(asked, r.URL.Path)
		switch r.URL.Path {
		case "/dns.json":
			if !listOK {
				w.WriteHeader(http.StatusBadGateway)
				return
			}
			fmt.Fprintf(w, `{"version":"1.0","services":[[["com","net"],["http://old.example/","%s/com"]],[["uk"],["%s/uk/"]],[["xy"],["http://only.example/"]]]}`, server.URL, server.URL)
		case "/com/domain/example.com":
			fmt.Fprint(w, `{"objectClassName":"domain","events":[{"eventAction":"registration","eventDate":"1995-08-14T04:00:00Z"},{"eventAction":"expiration","eventDate":"2027-08-13T04:00:00.5Z"}]}`)
		case "/uk/domain/example.co.uk":
			fmt.Fprint(w, `{"events":[{"eventAction":"last changed","eventDate":"2026-01-01T00:00:00Z"}]}`)
		case "/com/domain/busy.com":
			w.WriteHeader(http.StatusTooManyRequests)
		case "/com/domain/broken.com":
			fmt.Fprint(w, `<html>`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	r := NewRegistries()
	r.list, r.client.Transport = server.URL+"/dns.json", server.Client().Transport

	listOK = false
	if _, err := r.Expiry(t.Context(), "example.com"); !errors.Is(err, ErrNoList) {
		t.Errorf("without the list: %v", err)
	}
	listOK = true
	if got, err := r.Expiry(t.Context(), "example.com"); err != nil || !got.Equal(time.Date(2027, 8, 13, 4, 0, 0, 0, time.UTC)) {
		t.Errorf("example.com: %v, %v", got, err)
	}
	for _, domain := range []string{"example.co.uk", "gone.com", "example.pk", "example.xy", "com"} {
		if _, err := r.Expiry(t.Context(), domain); !errors.Is(err, ErrNotTold) {
			t.Errorf("%s: %v", domain, err)
		}
	}
	for _, domain := range []string{"busy.com", "broken.com"} {
		if _, err := r.Expiry(t.Context(), domain); err == nil || errors.Is(err, ErrNotTold) || errors.Is(err, ErrNoList) {
			t.Errorf("%s: %v", domain, err)
		}
	}
	lists := 0
	for _, path := range asked {
		if path == "/dns.json" {
			lists++
		}
	}
	if lists != 2 {
		t.Errorf("the list was read %d times", lists)
	}
}
