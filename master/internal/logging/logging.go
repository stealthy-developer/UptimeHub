// Package logging sets up structured logging for the master.
package logging

import (
	"io"
	"log"
	"log/slog"
	"os"
	"strings"
)

// Setup installs a structured logger as the default for both log/slog and
// the standard log package, so existing log.Printf calls are structured too.
// format is "json" or "text"; level is debug, info, warn or error.
func Setup(format, level string) *slog.Logger {
	return setup(os.Stdout, format, level)
}

func setup(w io.Writer, format, level string) *slog.Logger {
	opts := &slog.HandlerOptions{Level: ParseLevel(level)}
	var h slog.Handler
	if strings.EqualFold(format, "text") {
		h = slog.NewTextHandler(w, opts)
	} else {
		h = slog.NewJSONHandler(w, opts)
	}
	logger := slog.New(h).With("service", "uptimehub-master")
	slog.SetDefault(logger)
	// slog.SetDefault routes the log package through the handler; drop the
	// log package's own timestamp prefix, the handler adds "time".
	log.SetFlags(0)
	return logger
}

// ParseLevel turns a level name into a slog level (default info).
func ParseLevel(s string) slog.Level {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "debug":
		return slog.LevelDebug
	case "warn", "warning":
		return slog.LevelWarn
	case "error":
		return slog.LevelError
	default:
		return slog.LevelInfo
	}
}
