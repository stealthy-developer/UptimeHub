package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/stealthy-developer/UptimeHub/master/internal/config"
	"github.com/stealthy-developer/UptimeHub/master/internal/database"
)

const usage = `Usage:
  server                 run UptimeHub
  server backup FILE     copy the database file while UptimeHub is running;
                         "-" writes the copy to the standard output
  server healthcheck     exit with 0 when UptimeHub is running and ready
  server version         print the version`

// runCommand runs one of the small commands next to the server itself. The
// container image has no shell or other tools, so they are part of it.
func runCommand(name string, args []string) error {
	cfg := config.Load()
	switch {
	case name == "backup" && len(args) == 1:
		return backup(cfg, args[0])
	case name == "healthcheck" && len(args) == 0:
		return healthcheck("http://127.0.0.1:" + cfg.AppPort + "/readyz")
	case name == "version" && len(args) == 0:
		fmt.Println(version)
		return nil
	default:
		return fmt.Errorf("no such command: %s\n\n%s", strings.Join(append([]string{name}, args...), " "), usage)
	}
}

func backup(cfg *config.Config, file string) error {
	if cfg.DBDriver != config.SQLite {
		return errors.New("UptimeHub keeps its data in PostgreSQL here; back it up with pg_dump")
	}
	// Opening would create a missing file, and the backup would be empty
	if _, err := os.Stat(cfg.SQLitePath); err != nil {
		return fmt.Errorf("no database file: %w", err)
	}
	db, err := database.OpenSQLite(cfg.SQLitePath, &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		return err
	}
	if file != "-" {
		if err := database.Backup(db, file); err != nil {
			return fmt.Errorf("backup failed: %w", err)
		}
		fmt.Println("Saved a copy of", cfg.SQLitePath, "as", file)
		return nil
	}

	// Next to the database, where there is room for it
	dir, err := os.MkdirTemp(filepath.Dir(cfg.SQLitePath), "backup-")
	if err != nil {
		return fmt.Errorf("backup failed: %w", err)
	}
	defer os.RemoveAll(dir)
	path := filepath.Join(dir, "uptimehub.db")
	if err := database.Backup(db, path); err != nil {
		return fmt.Errorf("backup failed: %w", err)
	}
	saved, err := os.Open(path) //nolint:gosec // G304: the file made above
	if err != nil {
		return fmt.Errorf("backup failed: %w", err)
	}
	defer saved.Close()
	_, err = io.Copy(os.Stdout, saved)
	return err
}

func healthcheck(url string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("not ready: %s", resp.Status)
	}
	return nil
}
