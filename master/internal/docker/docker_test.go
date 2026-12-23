package docker

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

const listAnswer = `[
 {"Id":"aaa","Names":["/shop-web-1/db","/shop-db-1"],"Image":"postgres:17","State":"running","Status":"Up 2 hours (healthy)",
  "Labels":{"com.docker.compose.service":"db"},
  "Ports":[{"PrivatePort":5432,"Type":"tcp"},{"IP":"0.0.0.0","PrivatePort":80,"PublicPort":8080,"Type":"tcp"},{"IP":"::","PrivatePort":80,"PublicPort":8080,"Type":"tcp"},{"PrivatePort":53,"Type":"udp"}]},
 {"Id":"bbb","Names":["/old"],"Image":"alpine","State":"exited","Status":"Exited (137) 3 minutes ago","Labels":null,"Ports":[]},
 {"Id":"ccc","Names":[],"Image":"alpine","State":"removing","Status":"Removal In Progress"}
]`

func fakeDocker() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /containers/json", func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("all") != "1" {
			w.WriteHeader(http.StatusBadRequest)
		}
		w.Write([]byte(listAnswer))
	})
	mux.HandleFunc("GET /containers/{name}/json", func(w http.ResponseWriter, r *http.Request) {
		switch r.PathValue("name") {
		case "old":
			w.Write([]byte(`{"State":{"Status":"exited","Running":false,"ExitCode":137,"OOMKilled":true}}`))
		case "shop-db-1":
			w.Write([]byte(`{"State":{"Status":"running","Running":true,"ExitCode":0,"Health":{"Status":"healthy"}}}`))
		case "refused":
			w.WriteHeader(http.StatusForbidden)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	return mux
}

func TestClient(t *testing.T) {
	overTCP := httptest.NewServer(fakeDocker())
	defer overTCP.Close()

	socket := filepath.Join(t.TempDir(), "docker.sock")
	listener, err := net.Listen("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	overSocket := &httptest.Server{Listener: listener, Config: &http.Server{Handler: fakeDocker()}} //nolint:gosec // G112: a test server
	overSocket.Start()
	defer overSocket.Close()

	for _, host := range []string{strings.Replace(overTCP.URL, "http://", "tcp://", 1), "unix://" + socket} {
		c, err := New(host)
		if err != nil {
			t.Fatal(err)
		}
		list, err := c.Containers(context.Background())
		if err != nil {
			t.Fatal(err)
		}
		if len(list) != 2 || list[0].Name != "shop-db-1" || list[1].Name != "old" || !reflect.DeepEqual(list[0].Ports, []int{5432, 80}) {
			t.Errorf("%s: containers = %+v", host, list)
		}
		if s, err := c.State(context.Background(), "shop-db-1"); err != nil || !s.Running || s.Health != "healthy" {
			t.Errorf("%s: state = %+v, %v", host, s, err)
		}
		if s, err := c.State(context.Background(), "old"); err != nil || s.Problem() != "Container stopped (out of memory)" {
			t.Errorf("%s: state = %+v, %v", host, s, err)
		}
		if _, err := c.State(context.Background(), "../gone"); !errors.Is(err, ErrNotFound) {
			t.Errorf("%s: missing container: %v", host, err)
		}
		if _, err := c.State(context.Background(), "refused"); err == nil || !strings.Contains(err.Error(), "CONTAINERS") {
			t.Errorf("%s: refused: %v", host, err)
		}
	}
}

func TestNewRefusesOtherAddresses(t *testing.T) {
	for _, host := range []string{"", "docker:2375", "ssh://me@server", "/var/run/docker.sock", "unix://", "tcp://"} {
		if _, err := New(host); err == nil {
			t.Errorf("%q was accepted", host)
		}
	}
}

func TestProblem(t *testing.T) {
	for want, s := range map[string]State{
		"":                                         {Status: "running", Running: true},
		"Container is unhealthy":                   {Status: "running", Running: true, Health: "unhealthy"},
		"Container is paused":                      {Status: "paused", Running: true},
		"Container is not started":                 {Status: "created"},
		"Container stopped":                        {Status: "exited"},
		"Container stopped (exit code 1)":          {Status: "exited", ExitCode: 1},
		"Container stopped (out of memory)":        {Status: "exited", ExitCode: 137, OOMKilled: true},
		"Container keeps restarting (exit code 2)": {Status: "restarting", Running: true, ExitCode: 2},
	} {
		if got := s.Problem(); got != want {
			t.Errorf("%+v: %q, want %q", s, got, want)
		}
	}
	for _, health := range []string{"healthy", "starting"} {
		if got := (State{Status: "running", Running: true, Health: health}).Problem(); got != "" {
			t.Errorf("%s: %q", health, got)
		}
	}
}
