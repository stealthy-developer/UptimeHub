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
	"github.com/stealthy-developer/UptimeHub/master/internal/services"
	"github.com/stealthy-developer/UptimeHub/master/internal/setup"
)

const usage = `Usage:
  server                 run UptimeHub
  server backup FILE     copy the database file while UptimeHub is running;
                         "-" writes the copy to the standard output
  server reset-password [EMAIL]
                         give a user a new password and print it; without
                         EMAIL the first admin (ADMIN_EMAIL)
  server check-config FILE
                         find mistakes in a file for CONFIG_FILE, before the
                         server gets it; "-" reads the standard input
  server healthcheck     exit with 0 when UptimeHub is running and ready
  server version         print the version`

// runCommand runs one of the small commands next to the server itself. The
// container image has no shell or other tools, so they are part of it.
func runCommand(name string, args []string) error {
	cfg := config.Load()
	switch {
	case name == "backup" && len(args) == 1:
		return backup(cfg, args[0])
	case name == "reset-password" && len(args) <= 1:
		email := cfg.AdminEmail
		if len(args) == 1 {
			email = args[0]
		}
		return resetPassword(cfg, email)
	case name == "check-config" && len(args) == 1:
		return checkConfig(args[0])
	case name == "healthcheck" && len(args) == 0:
		return healthcheck("http://127.0.0.1:" + cfg.AppPort + "/readyz")
	case name == "version" && len(args) == 0:
		fmt.Println(version)
		return nil
	default:
		return fmt.Errorf("no such command: %s\n\n%s", strings.Join(append([]string{name}, args...), " "), usage)
	}
}

// openDatabase opens the database of the server that runs next to this command
func openDatabase(cfg *config.Config) (*gorm.DB, error) {
	if cfg.DBDriver == config.SQLite {
		// Opening would create a missing file
		if _, err := os.Stat(cfg.SQLitePath); err != nil {
			return nil, fmt.Errorf("no database file: %w", err)
		}
	}
	return database.Open(cfg, &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
}

// checkConfig is for a pipeline or a pull request, where neither the database
// nor the secrets of the server are at hand
func checkConfig(path string) error {
	in := os.Stdin
	if path != "-" {
		f, err := os.Open(path) //nolint:gosec // G304: whoever types the command names the file
		if err != nil {
			return err
		}
		defer f.Close()
		in = f
	}
	data, err := io.ReadAll(in)
	if err != nil {
		return err
	}
	plan, problems := setup.Read(data, false)
	if len(problems) > 0 {
		return fmt.Errorf("the file has mistakes:\n  %s", strings.Join(problems, "\n  "))
	}
	fmt.Printf("The file is fine: %d services, %d alert channels\n", len(plan.Services), len(plan.Channels))
	if len(plan.Missing) > 0 {
		fmt.Println("The server needs these environment variables:", strings.Join(plan.Missing, ", "))
	}
	return nil
}

func resetPassword(cfg *config.Config, email string) error {
	db, err := openDatabase(cfg)
	if err != nil {
		return err
	}
	password, err := services.ResetPassword(db, email)
	if err != nil {
		return err
	}
	// The answer for whoever typed the command. It goes to their terminal, not
	// to the server's log.
	answer := "New password for " + email + ": " + password + "\n" +
		"Their sessions were signed out. Choose another password under Admin → Account.\n"
	if cfg.NoPasswords {
		answer += "PASSWORD_LOGIN is false, so it only works after you change that.\n"
	}
	_, err = os.Stdout.WriteString(answer)
	return err
}

func backup(cfg *config.Config, file string) error {
	if cfg.DBDriver != config.SQLite {
		return errors.New("UptimeHub keeps its data in PostgreSQL here; back it up with pg_dump")
	}
	db, err := openDatabase(cfg)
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
