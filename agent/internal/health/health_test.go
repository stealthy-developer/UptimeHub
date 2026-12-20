package health

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func get(t *testing.T, h http.Handler, path string) (int, string) {
	t.Helper()
	w := httptest.NewRecorder()
	h.ServeHTTP(w, httptest.NewRequest(http.MethodGet, path, nil))
	return w.Code, w.Body.String()
}

func TestProbes(t *testing.T) {
	s := NewState()
	s.SetBufferLen(func() int { return 7 })
	s.AddDropped(2)
	h := Handler(s)

	if code, _ := get(t, h, "/livez"); code != http.StatusOK {
		t.Fatalf("livez = %d", code)
	}
	if code, body := get(t, h, "/readyz"); code != http.StatusServiceUnavailable || !strings.Contains(body, "not registered") {
		t.Fatalf("readyz before registration = %d %s", code, body)
	}
	s.SetRegistered()
	if code, body := get(t, h, "/readyz"); code != http.StatusServiceUnavailable || !strings.Contains(body, "no config") {
		t.Fatalf("readyz before config = %d %s", code, body)
	}
	s.ConfigSynced(4)
	if code, _ := get(t, h, "/readyz"); code != http.StatusOK {
		t.Fatalf("readyz when ready = %d", code)
	}

	s.ReportResult(nil, time.Unix(1700000000, 0))
	s.ReportResult(errors.New("down"), time.Now())
	_, body := get(t, h, "/metrics")
	for _, want := range []string{
		"uptimehub_agent_ready 1\n",
		"uptimehub_agent_services 4\n",
		"uptimehub_agent_buffered_results 7\n",
		"uptimehub_agent_dropped_results_total 2\n",
		`uptimehub_agent_reports_total{result="ok"} 1`,
		`uptimehub_agent_reports_total{result="error"} 1`,
		"uptimehub_agent_last_report_timestamp_seconds 1.7e+09\n",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("metrics missing %q:\n%s", want, body)
		}
	}
}
