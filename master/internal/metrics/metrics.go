// Package metrics is a small, dependency-free Prometheus text exposition
// for the master: counters and histograms with labels, plus gauges that are
// read when /metrics is scraped.
package metrics

import (
	"fmt"
	"io"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// Registry holds metric families and writes them in the Prometheus text
// format (version 0.0.4).
type Registry struct {
	mu         sync.Mutex
	families   []family
	collectors []func() []Gauge
}

type family interface {
	name() string
	write(w io.Writer)
}

// NewRegistry returns an empty registry.
func NewRegistry() *Registry { return &Registry{} }

func (r *Registry) register(f family) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.families = append(r.families, f)
}

// Render writes every metric, sorted by name.
func (r *Registry) Render(w io.Writer) {
	r.mu.Lock()
	fams := append([]family(nil), r.families...)
	collectors := append([]func() []Gauge(nil), r.collectors...)
	r.mu.Unlock()
	for _, collect := range collectors {
		for _, g := range collect() {
			fams = append(fams, g)
		}
	}
	sort.Slice(fams, func(i, j int) bool { return fams[i].name() < fams[j].name() })
	for _, f := range fams {
		f.write(w)
	}
}

// ─── Counter ────────────────────────────────────────────────────────

// CounterVec is a counter split by label values.
type CounterVec struct {
	n, help string
	labels  []string
	mu      sync.Mutex
	values  map[string]float64
}

// NewCounterVec registers a counter.
func (r *Registry) NewCounterVec(name, help string, labels ...string) *CounterVec {
	c := &CounterVec{n: name, help: help, labels: labels, values: map[string]float64{}}
	r.register(c)
	return c
}

// Add increases the counter for the label values (in the declared order).
func (c *CounterVec) Add(v float64, labelValues ...string) {
	key := labelKey(c.labels, labelValues)
	c.mu.Lock()
	c.values[key] += v
	c.mu.Unlock()
}

// Inc adds one.
func (c *CounterVec) Inc(labelValues ...string) { c.Add(1, labelValues...) }

func (c *CounterVec) name() string { return c.n }

func (c *CounterVec) write(w io.Writer) {
	c.mu.Lock()
	defer c.mu.Unlock()
	fmt.Fprintf(w, "# HELP %s %s\n# TYPE %s counter\n", c.n, escapeHelp(c.help), c.n)
	for _, k := range sortedKeys(c.values) {
		fmt.Fprintf(w, "%s%s %s\n", c.n, k, formatFloat(c.values[k]))
	}
}

// ─── Histogram ──────────────────────────────────────────────────────

// HistogramVec is a histogram split by label values.
type HistogramVec struct {
	n, help string
	labels  []string
	buckets []float64
	mu      sync.Mutex
	series  map[string]*histogram
}

type histogram struct {
	counts []uint64 // per bucket, not cumulative
	sum    float64
	count  uint64
}

// DefaultLatencyBuckets suit HTTP request durations in seconds.
var DefaultLatencyBuckets = []float64{0.005, 0.01, 0.025, 0.05, 0.1, 0.25, 0.5, 1, 2.5, 5, 10}

// NewHistogramVec registers a histogram with the given upper bounds.
func (r *Registry) NewHistogramVec(name, help string, buckets []float64, labels ...string) *HistogramVec {
	b := append([]float64(nil), buckets...)
	sort.Float64s(b)
	h := &HistogramVec{n: name, help: help, labels: labels, buckets: b, series: map[string]*histogram{}}
	r.register(h)
	return h
}

// Observe records one value for the label values.
func (h *HistogramVec) Observe(v float64, labelValues ...string) {
	key := labelKey(h.labels, labelValues)
	h.mu.Lock()
	defer h.mu.Unlock()
	s, ok := h.series[key]
	if !ok {
		s = &histogram{counts: make([]uint64, len(h.buckets))}
		h.series[key] = s
	}
	for i, ub := range h.buckets {
		if v <= ub {
			s.counts[i]++
			break
		}
	}
	s.sum += v
	s.count++
}

func (h *HistogramVec) name() string { return h.n }

func (h *HistogramVec) write(w io.Writer) {
	h.mu.Lock()
	defer h.mu.Unlock()
	fmt.Fprintf(w, "# HELP %s %s\n# TYPE %s histogram\n", h.n, escapeHelp(h.help), h.n)
	keys := make([]string, 0, len(h.series))
	for k := range h.series {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		s := h.series[k]
		var cum uint64
		for i, ub := range h.buckets {
			cum += s.counts[i]
			fmt.Fprintf(w, "%s_bucket%s %d\n", h.n, withLabel(k, "le", formatFloat(ub)), cum)
		}
		fmt.Fprintf(w, "%s_bucket%s %d\n", h.n, withLabel(k, "le", "+Inf"), s.count)
		fmt.Fprintf(w, "%s_sum%s %s\n", h.n, k, formatFloat(s.sum))
		fmt.Fprintf(w, "%s_count%s %d\n", h.n, k, s.count)
	}
}

// ─── Gauges read at scrape time ─────────────────────────────────────

// Sample is one gauge value with its label values.
type Sample struct {
	LabelValues []string
	Value       float64
}

type gaugeFunc struct {
	n, help string
	labels  []string
	collect func() []Sample
}

// NewGaugeFunc registers a gauge whose samples are read by collect on every
// scrape. collect may return nil to skip the metric (for example when the
// database can't be read).
func (r *Registry) NewGaugeFunc(name, help string, collect func() []Sample, labels ...string) {
	r.register(&gaugeFunc{n: name, help: help, labels: labels, collect: collect})
}

func (g *gaugeFunc) name() string { return g.n }

func (g *gaugeFunc) write(w io.Writer) {
	Gauge{Name: g.n, Help: g.help, Labels: g.labels, Samples: g.collect()}.write(w)
}

// Gauge is a gauge with the samples it has right now. No samples (nil)
// leaves the metric out.
type Gauge struct {
	Name, Help string
	Labels     []string
	Samples    []Sample
}

// NewCollector registers a function that returns several gauges at once, for
// figures that come from the same query. It runs on every scrape.
func (r *Registry) NewCollector(collect func() []Gauge) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.collectors = append(r.collectors, collect)
}

func (g Gauge) name() string { return g.Name }

func (g Gauge) write(w io.Writer) {
	if g.Samples == nil {
		return
	}
	fmt.Fprintf(w, "# HELP %s %s\n# TYPE %s gauge\n", g.Name, escapeHelp(g.Help), g.Name)
	lines := make([]string, 0, len(g.Samples))
	for _, s := range g.Samples {
		lines = append(lines, fmt.Sprintf("%s%s %s\n", g.Name, labelKey(g.Labels, s.LabelValues), formatFloat(s.Value)))
	}
	sort.Strings(lines)
	for _, l := range lines {
		_, _ = io.WriteString(w, l)
	}
}

// ─── Helpers ────────────────────────────────────────────────────────

// labelKey renders {a="x",b="y"}; missing values are empty strings.
func labelKey(names, values []string) string {
	if len(names) == 0 {
		return ""
	}
	var b strings.Builder
	b.WriteByte('{')
	for i, n := range names {
		if i > 0 {
			b.WriteByte(',')
		}
		v := ""
		if i < len(values) {
			v = values[i]
		}
		b.WriteString(n)
		b.WriteString(`="`)
		b.WriteString(escapeLabel(v))
		b.WriteByte('"')
	}
	b.WriteByte('}')
	return b.String()
}

// withLabel adds one more label to a rendered label set.
func withLabel(key, name, value string) string {
	extra := name + `="` + escapeLabel(value) + `"`
	if key == "" {
		return "{" + extra + "}"
	}
	return key[:len(key)-1] + "," + extra + "}"
}

func escapeLabel(s string) string {
	return strings.NewReplacer(`\`, `\\`, "\n", `\n`, `"`, `\"`).Replace(s)
}

func escapeHelp(s string) string {
	return strings.NewReplacer(`\`, `\\`, "\n", `\n`).Replace(s)
}

func formatFloat(v float64) string {
	switch {
	case math.IsInf(v, 1):
		return "+Inf"
	case math.IsInf(v, -1):
		return "-Inf"
	case math.IsNaN(v):
		return "NaN"
	}
	return strconv.FormatFloat(v, 'g', -1, 64)
}

func sortedKeys(m map[string]float64) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
