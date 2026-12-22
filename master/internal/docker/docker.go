// Package docker reads containers from a Docker server. It uses the few
// parts of its API that UptimeHub needs and never changes anything.
package docker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// maxAnswer is the longest answer read, in bytes; a thousand containers need
// about 3 MB
const maxAnswer = 32 << 20

// ErrNotFound is returned for a container that doesn't exist
var ErrNotFound = errors.New("container not found")

// Client talks to one Docker server
type Client struct {
	http *http.Client
	base string
}

// New creates a client for an address in the form of DOCKER_HOST:
// unix:///var/run/docker.sock or tcp://socket-proxy:2375
func New(host string) (*Client, error) {
	u, err := url.Parse(host)
	if err != nil {
		return nil, fmt.Errorf("DOCKER_HOST: %w", err)
	}
	transport := &http.Transport{MaxIdleConns: 4, IdleConnTimeout: time.Minute}
	base := ""
	switch {
	case u.Scheme == "unix" && u.Path != "":
		var dialer net.Dialer
		transport.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, "unix", u.Path)
		}
		base = "http://docker"
	case (u.Scheme == "tcp" || u.Scheme == "http") && u.Host != "":
		base = "http://" + u.Host
	default:
		return nil, fmt.Errorf("DOCKER_HOST must look like unix:///var/run/docker.sock or tcp://host:2375, not %q", host)
	}
	return &Client{http: &http.Client{Transport: transport, Timeout: 10 * time.Second}, base: base}, nil
}

// Container is one container, running or not
type Container struct {
	ID    string
	Name  string
	Image string
	// ImageID tells apart images with the same name, such as two builds of
	// app:latest
	ImageID string
	State   string // created, running, paused, restarting, exited, removing or dead
	Status  string // for people: "Up 2 hours (healthy)"
	Labels  map[string]string
	Ports   []int // TCP ports the image opens
}

// Containers lists all containers, stopped ones too
func (c *Client) Containers(ctx context.Context) ([]Container, error) {
	var rows []struct {
		ID      string `json:"Id"`
		Names   []string
		Image   string
		ImageID string
		State   string
		Status  string
		Labels  map[string]string
		Ports   []struct {
			PrivatePort int
			Type        string
		}
	}
	if err := c.get(ctx, "/containers/json?all=1", &rows); err != nil {
		return nil, err
	}
	out := make([]Container, 0, len(rows))
	for _, r := range rows {
		item := Container{ID: r.ID, Name: containerName(r.Names), Image: r.Image, ImageID: r.ImageID, State: r.State, Status: r.Status, Labels: r.Labels}
		if item.Name == "" {
			continue
		}
		seen := map[int]bool{}
		for _, p := range r.Ports { // once for every address it is published at
			if p.Type == "tcp" && !seen[p.PrivatePort] {
				seen[p.PrivatePort] = true
				item.Ports = append(item.Ports, p.PrivatePort)
			}
		}
		out = append(out, item)
	}
	return out, nil
}

// containerName picks the container's own name; links add more, such as
// "/web/db"
func containerName(names []string) string {
	for _, n := range names {
		if n = strings.TrimPrefix(n, "/"); n != "" && !strings.Contains(n, "/") {
			return n
		}
	}
	return ""
}

// State is how a container is doing
type State struct {
	Status    string // as in Container.State
	Running   bool
	ExitCode  int
	OOMKilled bool
	Health    string // healthy, unhealthy or starting; empty without a health check
	StartedAt time.Time
}

// State returns the state of the container with this name
func (c *Client) State(ctx context.Context, name string) (State, error) {
	var answer struct {
		State struct {
			Status    string
			Running   bool
			ExitCode  int
			OOMKilled bool
			StartedAt time.Time
			Health    *struct{ Status string }
		}
	}
	if err := c.get(ctx, "/containers/"+url.PathEscape(name)+"/json", &answer); err != nil {
		return State{}, err
	}
	s := State{Status: answer.State.Status, Running: answer.State.Running, ExitCode: answer.State.ExitCode, OOMKilled: answer.State.OOMKilled, StartedAt: answer.State.StartedAt}
	if h := answer.State.Health; h != nil && h.Status != "none" {
		s.Health = h.Status
	}
	return s, nil
}

// Problem says in a few words what is wrong with the container, or nothing
// when it runs and is healthy, or has just started and doesn't know yet
func (s State) Problem() string {
	switch {
	case s.Status == "restarting":
		return "Container keeps restarting" + s.exit()
	case s.Status == "paused":
		return "Container is paused"
	case !s.Running && (s.Status == "created" || s.Status == ""):
		return "Container is not started"
	case !s.Running:
		return "Container stopped" + s.exit()
	case s.Health == "unhealthy":
		return "Container is unhealthy"
	}
	return ""
}

func (s State) exit() string {
	switch {
	case s.OOMKilled:
		return " (out of memory)"
	case s.ExitCode != 0:
		return fmt.Sprintf(" (exit code %d)", s.ExitCode)
	}
	return ""
}

func (c *Client) get(ctx context.Context, path string, out interface{}) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+path, nil)
	if err != nil {
		return err
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("docker is not reachable: %w", err)
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusNotFound:
		return ErrNotFound
	case resp.StatusCode == http.StatusForbidden:
		return errors.New("docker refused the request: a socket proxy has to allow CONTAINERS")
	case resp.StatusCode != http.StatusOK:
		return fmt.Errorf("docker answered %s", resp.Status)
	}
	if err := json.NewDecoder(io.LimitReader(resp.Body, maxAnswer)).Decode(out); err != nil {
		return fmt.Errorf("docker's answer is not readable: %w", err)
	}
	return nil
}
