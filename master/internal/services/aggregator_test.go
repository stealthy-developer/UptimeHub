package services

import (
	"testing"
	"time"
)

func TestCheckReach(t *testing.T) {
	for interval, want := range map[int]time.Duration{0: time.Minute, 5: time.Minute, 30: time.Minute, 60: 2 * time.Minute, 300: 10 * time.Minute} {
		if got := checkReach(interval); got != want {
			t.Errorf("checkReach(%d) = %s, want %s", interval, got, want)
		}
	}
}

func TestUptimePct(t *testing.T) {
	for _, tc := range []struct {
		name  string
		stats periodStats
		want  float64
	}{
		{"counts time, not checks", periodStats{Total: 3120, Successful: 2760, Covered: 86400, Up: 82800}, 95.83},
		{"always up", periodStats{Total: 10, Successful: 10, Covered: 300, Up: 300}, 100},
		{"always down", periodStats{Total: 10, Covered: 300}, 0},
		{"a single check just now", periodStats{Total: 1, Successful: 1}, 100},
		{"nothing", periodStats{}, 0},
	} {
		if got := tc.stats.uptimePct(); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}
