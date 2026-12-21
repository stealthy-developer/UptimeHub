package metrics

import (
	"strings"
	"testing"
)

func TestExposition(t *testing.T) {
	r := NewRegistry()
	c := r.NewCounterVec("app_requests_total", "Requests.", "method", "route")
	c.Inc("GET", "/a")
	c.Inc("GET", "/a")
	c.Inc("POST", `/b"x`)
	h := r.NewHistogramVec("app_duration_seconds", "Durations.", []float64{0.1, 1}, "route")
	h.Observe(0.05, "/a")
	h.Observe(0.5, "/a")
	h.Observe(5, "/a")
	r.NewGaugeFunc("app_things", "Things.", func() []Sample {
		return []Sample{{LabelValues: []string{"up"}, Value: 3}, {LabelValues: []string{"down"}, Value: 1}}
	}, "status")
	r.NewGaugeFunc("app_skipped", "Skipped.", func() []Sample { return nil })

	var b strings.Builder
	r.Render(&b)
	got := b.String()

	want := `# HELP app_duration_seconds Durations.
# TYPE app_duration_seconds histogram
app_duration_seconds_bucket{route="/a",le="0.1"} 1
app_duration_seconds_bucket{route="/a",le="1"} 2
app_duration_seconds_bucket{route="/a",le="+Inf"} 3
app_duration_seconds_sum{route="/a"} 5.55
app_duration_seconds_count{route="/a"} 3
# HELP app_requests_total Requests.
# TYPE app_requests_total counter
app_requests_total{method="GET",route="/a"} 2
app_requests_total{method="POST",route="/b\"x"} 1
# HELP app_things Things.
# TYPE app_things gauge
app_things{status="down"} 1
app_things{status="up"} 3
`
	if got != want {
		t.Fatalf("exposition mismatch:\n--- got ---\n%s\n--- want ---\n%s", got, want)
	}
}

func TestNoLabels(t *testing.T) {
	r := NewRegistry()
	r.NewCounterVec("plain_total", "Plain.").Inc()
	h := r.NewHistogramVec("plain_seconds", "Plain.", []float64{1})
	h.Observe(2)
	var b strings.Builder
	r.Render(&b)
	for _, line := range []string{"plain_total 1\n", `plain_seconds_bucket{le="+Inf"} 1`, "plain_seconds_count 1\n"} {
		if !strings.Contains(b.String(), line) {
			t.Errorf("missing %q in:\n%s", line, b.String())
		}
	}
}
