package config

import (
	"os"
	"strings"
	"testing"
	"time"
)

func TestValidate(t *testing.T) {
	strongSecret := strings.Repeat("s", 32)

	tests := []struct {
		name    string
		env     string
		secret  string
		wantErr bool
	}{
		{"development allows default secret", "development", "change-me-in-production", false},
		{"development allows empty secret", "development", "", false},
		{"production makes a secret of its own", "production", "", false},
		{"production rejects default secret", "production", "change-me-in-production", true},
		{"production rejects compose placeholder", "production", "dev-jwt-secret-change-in-production", true},
		{"production rejects short secret", "production", "short", true},
		{"production accepts strong secret", "production", strongSecret, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := &Config{AppEnv: tt.env, DBDriver: Postgres, JWTSecret: tt.secret}
			err := cfg.Validate()
			if (err != nil) != tt.wantErr {
				t.Errorf("Validate() error = %v, wantErr %v", err, tt.wantErr)
			}
		})
	}
}

func TestDatabase(t *testing.T) {
	keys := []string{"DB_DRIVER", "DB_HOST", "DB_PORT", "DB_USER", "DB_PASSWORD", "DB_NAME", "DB_SSLMODE", "APP_ENV", "JWT_SECRET", "SQLITE_PATH"}
	secret := strings.Repeat("s", 32)
	for _, tt := range []struct {
		name       string
		env        map[string]string
		driver     string
		production bool
		wantErr    bool
	}{
		{"outside the image", nil, Postgres, true, false},
		{"in development", map[string]string{"APP_ENV": "development"}, Postgres, false, false},
		{"image without settings", map[string]string{"DB_DRIVER": "auto"}, SQLite, true, false},
		{"image with a database server", map[string]string{"DB_DRIVER": "auto", "DB_HOST": "postgres"}, Postgres, true, false},
		{"image with only a database password", map[string]string{"DB_DRIVER": "auto", "DB_PASSWORD": "x"}, Postgres, true, false},
		{"image in Compose with empty settings", map[string]string{"DB_DRIVER": "auto", "DB_HOST": "", "JWT_SECRET": "", "APP_ENV": "", "SQLITE_PATH": ""}, SQLite, true, false},
		{"file with a weak secret", map[string]string{"DB_DRIVER": "sqlite", "JWT_SECRET": "short"}, SQLite, true, true},
		{"file with a strong secret", map[string]string{"DB_DRIVER": "SQLite", "JWT_SECRET": secret}, SQLite, true, false},
		{"file in development", map[string]string{"DB_DRIVER": "sqlite", "APP_ENV": "development"}, SQLite, false, false},
		{"unknown", map[string]string{"DB_DRIVER": "mysql"}, "mysql", true, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			for _, key := range keys {
				if value, ok := tt.env[key]; ok {
					t.Setenv(key, value)
				} else {
					unsetenv(t, key)
				}
			}
			cfg := Load()
			if cfg.DBDriver != tt.driver || cfg.IsDevelopment() == tt.production {
				t.Errorf("driver %q in %s, want %q with production=%v", cfg.DBDriver, cfg.AppEnv, tt.driver, tt.production)
			}
			if err := cfg.Validate(); (err != nil) != tt.wantErr {
				t.Errorf("Validate() = %v, want an error: %v", err, tt.wantErr)
			}
		})
	}
}

// unsetenv removes a variable for the rest of the test
func unsetenv(t *testing.T, key string) {
	t.Helper()
	t.Setenv(key, "") // puts the old value back afterwards
	if err := os.Unsetenv(key); err != nil {
		t.Fatal(err)
	}
}

func TestValidateSSO(t *testing.T) {
	full := map[string]string{"OIDC_ISSUER": "https://login.example.com", "OIDC_CLIENT_ID": "uptimehub", "PUBLIC_URL": "https://status.example.com/"}
	for _, tt := range []struct {
		name    string
		env     map[string]string
		without string
		wantErr bool
	}{
		{"complete", nil, "", false},
		{"only single sign-on", map[string]string{"PASSWORD_LOGIN": "false"}, "", false},
		{"no way to sign in", map[string]string{"PASSWORD_LOGIN": "false"}, "OIDC_ISSUER", true},
		{"no client", nil, "OIDC_CLIENT_ID", true},
		{"no address to come back to", nil, "PUBLIC_URL", true},
		{"everybody is an owner", map[string]string{"OIDC_DEFAULT_ROLE": "owner"}, "", true},
		{"everybody may look", map[string]string{"OIDC_DEFAULT_ROLE": "Viewer"}, "", false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("DB_DRIVER", "sqlite")
			for _, env := range []map[string]string{full, tt.env} {
				for key, value := range env {
					t.Setenv(key, value)
				}
			}
			if tt.without != "" {
				t.Setenv(tt.without, "")
			}
			if err := Load().Validate(); (err != nil) != tt.wantErr {
				t.Errorf("Validate() = %v, want an error: %v", err, tt.wantErr)
			}
		})
	}
}

func TestStatusCopy(t *testing.T) {
	t.Setenv("DB_DRIVER", "sqlite")
	if cfg := Load(); cfg.StatusCopy.On() || cfg.Validate() != nil {
		t.Errorf("without settings: %+v, %v", cfg.StatusCopy, cfg.Validate())
	}
	t.Setenv("STATUS_COPY_TO", " s3://status ")
	if err := Load().Validate(); err == nil {
		t.Error("a bucket without keys is fine")
	}
	t.Setenv("STATUS_COPY_ACCESS_KEY_ID", "key")
	t.Setenv("STATUS_COPY_SECRET_ACCESS_KEY", "secret")
	cfg := Load()
	if err := cfg.Validate(); err != nil || cfg.StatusCopy.To != "s3://status" || cfg.StatusCopy.Interval != time.Minute {
		t.Errorf("complete: %v, %+v", err, cfg.StatusCopy)
	}
}

func TestSafeDefaults(t *testing.T) {
	for _, tt := range []struct {
		name    string
		env     map[string]string
		origins string
		proxies string
	}{
		{"production", map[string]string{"APP_ENV": "production"}, "", strings.Join(privateNetworks, " ")},
		{"development", map[string]string{"APP_ENV": "development"}, "http://localhost:3000", strings.Join(privateNetworks, " ")},
		{"no proxy", map[string]string{"APP_ENV": "production", "TRUSTED_PROXIES": "None"}, "", ""},
		{"own values", map[string]string{"APP_ENV": "production", "TRUSTED_PROXIES": "203.0.113.7, 198.51.100.0/24", "CORS_ORIGINS": "https://a.example.com"},
			"https://a.example.com", "203.0.113.7 198.51.100.0/24"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			unsetenv(t, "CORS_ORIGINS")
			unsetenv(t, "TRUSTED_PROXIES")
			for key, value := range tt.env {
				t.Setenv(key, value)
			}
			cfg := Load()
			if got := strings.Join(cfg.TrustedProxies, " "); cfg.CORSOrigins != tt.origins || got != tt.proxies {
				t.Errorf("origins %q and proxies %q, want %q and %q", cfg.CORSOrigins, got, tt.origins, tt.proxies)
			}
		})
	}
}

func TestMail(t *testing.T) {
	t.Setenv("DB_DRIVER", "sqlite")
	good := map[string]string{"SMTP_HOST": " smtp.example.com ", "SMTP_FROM": "Acme <status@example.com>", "PUBLIC_URL": "https://status.example.com/"}
	for _, tt := range []struct {
		name  string
		extra map[string]string
		ok    bool
	}{
		{"all that is needed", nil, true},
		{"off", map[string]string{"SMTP_HOST": "", "SMTP_FROM": "", "PUBLIC_URL": ""}, true},
		{"no sender", map[string]string{"SMTP_FROM": ""}, false},
		{"no public address", map[string]string{"PUBLIC_URL": ""}, false},
		{"bad port", map[string]string{"SMTP_PORT": "0"}, false},
		{"only a password", map[string]string{"SMTP_PASSWORD": "x"}, false},
		{"a login", map[string]string{"SMTP_USER": "u", "SMTP_PASSWORD": "x", "SMTP_PORT": "465"}, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			for key, value := range good {
				t.Setenv(key, value)
			}
			for key, value := range tt.extra {
				t.Setenv(key, value)
			}
			cfg := Load()
			if err := cfg.Validate(); (err == nil) != tt.ok {
				t.Errorf("Validate() = %v", err)
			}
		})
	}
}

func TestInternetCheck(t *testing.T) {
	for value, want := range map[string]int{"": 4, "true": 4, "false": 0, "0": 0, " 10.0.0.1:53 ,example.com:443": 2} {
		if got := internetCheck(value); len(got) != want {
			t.Errorf("INTERNET_CHECK=%q: %q", value, got)
		}
	}
	cfg := &Config{AppEnv: "development", DBDriver: Postgres, InternetCheck: []string{"1.1.1.1"}}
	if err := cfg.Validate(); err == nil || !strings.Contains(err.Error(), "INTERNET_CHECK") {
		t.Errorf("an address without a port: %v", err)
	}
}

func TestValuesThatMakeNoSense(t *testing.T) {
	t.Setenv("DB_DRIVER", "sqlite")
	for key, values := range map[string]map[string]bool{
		"CERT_WARN_DAYS":       {"": true, " 7 ": true, "0": true, "7d": false, "-1": false, "1.5": false},
		"AGENT_OFFLINE_AFTER":  {"": true, "300": true, "5m": true, "5 minutes": false, "-5": false, "-5m": false},
		"REMIND_AFTER":         {"": true, "0": true, "30m": true, "1800": true, "30": false, "soon": false},
		"STATUS_COPY_INTERVAL": {"": true, "90s": true, "often": false},
		"ALERT_GROUPING":       {"": true, "False": true, "1": true, "no": false},
	} {
		for value, ok := range values {
			t.Setenv(key, value)
			err := Load().Validate()
			if (err == nil) != ok || (err != nil && !strings.Contains(err.Error(), key)) {
				t.Errorf("%s=%q: %v", key, value, err)
			}
		}
		t.Setenv(key, "")
	}
	t.Setenv("AGENT_OFFLINE_AFTER", "5m")
	if got := Load().AgentOfflineAfter; got != 5*time.Minute {
		t.Errorf("5m is %s", got)
	}
}

// Empty is the same as not set, whatever the default is
func TestEmptyValues(t *testing.T) {
	for _, key := range []string{"DB_DRIVER", "ADMIN_EMAIL", "OIDC_SCOPES", "APP_PORT", "CERT_WARN_DAYS", "LOG_LEVEL"} {
		t.Setenv(key, "")
	}
	cfg := Load()
	if cfg.AdminEmail != "admin@uptimehub.local" || len(cfg.OIDC.Scopes) != 3 || cfg.AppPort != "8080" || cfg.CertWarnDays != 14 || cfg.LogLevel != "info" {
		t.Errorf("%+v", cfg)
	}
}

func TestDSN(t *testing.T) {
	cfg := &Config{DBHost: "db", DBPort: "5432", DBUser: "me", DBPassword: `it's a \ "secret"`, DBName: "uptimehub", DBSSLMode: "disable"}
	want := `host='db' user='me' password='it\'s a \\ "secret"' dbname='uptimehub' port='5432' sslmode='disable' TimeZone=UTC`
	if got := cfg.DSN(); got != want {
		t.Errorf("got  %s\nwant %s", got, want)
	}
}
