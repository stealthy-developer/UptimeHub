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
  server copy-to-postgres [--once]
                         copy everything in the database file (SQLITE_PATH) to
                         an empty PostgreSQL database (DB_HOST, DB_PASSWORD and
                         so on), while UptimeHub is stopped. The file stays.
                         With --once, a copy that is already there is fine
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
	case name == "copy-to-postgres" && (len(args) == 0 || (len(args) == 1 && args[0] == "--once")):
		return copyToPostgres(cfg, len(args) == 1)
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

// copyToPostgres moves an install from its file to a PostgreSQL server
func copyToPostgres(cfg *config.Config, once bool) error {
	if cfg.DBDriver != config.Postgres {
		return errors.New("tell where the PostgreSQL database is: DB_HOST, DB_USER, DB_PASSWORD and DB_NAME")
	}
	quiet := func() *gorm.Config { return &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)} }
	to, err := database.Open(cfg, quiet())
	if err != nil {
		return err
	}
	if once {
		if copied, err := database.WasCopied(to); err != nil {
			return err
		} else if copied {
			fmt.Println("The data is in PostgreSQL already")
			return nil
		}
	}

	if _, err := os.Stat(cfg.SQLitePath); err != nil { // opening would create a missing file
		return fmt.Errorf("no database file: %w", err)
	}
	from, err := database.OpenSQLiteAlone(cfg.SQLitePath, quiet())
	if err != nil {
		return err
	}
	fmt.Printf("Copying %s to the database %s on %s\n", cfg.SQLitePath, cfg.DBName, cfg.DBHost)
	err = database.CopyToPostgres(from, to, func(table string, rows int64) { fmt.Printf("  %-22s %d rows\n", table, rows) })
	if pool, poolErr := from.DB(); poolErr == nil {
		pool.Close()
	}
	if errors.Is(err, database.ErrNotEmpty) {
		return fmt.Errorf("%w. Give DB_NAME an empty database", err)
	}
	if err != nil {
		return fmt.Errorf("nothing was copied: %w", err)
	}
	fmt.Println("Everything is in PostgreSQL. Start UptimeHub with the same DB_* settings.")
	fmt.Println("The file is still there. Nothing that happens from now on gets into it.")
	return nil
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
