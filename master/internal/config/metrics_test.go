package config

import "testing"

func TestMetricsServicesNeedsConsent(t *testing.T) {
	tests := []struct {
		name, setting, token string
		want                 bool
	}{
		{"off by default", "", "", false},
		{"on with a token", "", "secret", true},
		{"asked for", "true", "", true},
		{"turned off", "false", "secret", false},
		{"not a boolean", "maybe", "", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("METRICS_SERVICES", tt.setting)
			t.Setenv("METRICS_TOKEN", tt.token)
			if got := Load().MetricsServices; got != tt.want {
				t.Errorf("MetricsServices = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestPublicURLHasNoTrailingSlash(t *testing.T) {
	t.Setenv("PUBLIC_URL", " https://status.example.com/ ")
	if got := Load().PublicURL; got != "https://status.example.com" {
		t.Errorf("PublicURL = %q", got)
	}
}
