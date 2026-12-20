package logging

import (
	"bytes"
	"encoding/json"
	"log"
	"log/slog"
	"testing"
)

func TestSetupJSONRoutesStdlibLog(t *testing.T) {
	var buf bytes.Buffer
	defer slog.SetDefault(slog.Default())
	setup(&buf, "json", "info")

	log.Printf("hello %d", 42)
	var rec map[string]any
	if err := json.Unmarshal(bytes.TrimSpace(buf.Bytes()), &rec); err != nil {
		t.Fatalf("not JSON: %q (%v)", buf.String(), err)
	}
	if rec["msg"] != "hello 42" || rec["service"] != "uptimehub-master" || rec["level"] != "INFO" {
		t.Fatalf("unexpected record: %v", rec)
	}

	buf.Reset()
	slog.Debug("hidden")
	if buf.Len() != 0 {
		t.Fatalf("debug logged at info level: %q", buf.String())
	}
}

func TestParseLevel(t *testing.T) {
	cases := map[string]slog.Level{"debug": slog.LevelDebug, "WARN": slog.LevelWarn, "error": slog.LevelError, "": slog.LevelInfo, "nope": slog.LevelInfo}
	for in, want := range cases {
		if got := ParseLevel(in); got != want {
			t.Errorf("ParseLevel(%q) = %v, want %v", in, got, want)
		}
	}
}
