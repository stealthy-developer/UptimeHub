package database

import (
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/stealthy-developer/UptimeHub/master/internal/config"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Connect opens the configured database, a PostgreSQL server or a SQLite
// file, and applies schema migrations
func Connect(cfg *config.Config) (*gorm.DB, error) {
	logLevel := logger.Warn
	if cfg.IsDevelopment() {
		logLevel = logger.Info
	}

	gormCfg := &gorm.Config{Logger: logger.Default.LogMode(logLevel)}

	db, err := Open(cfg, gormCfg)
	if err != nil {
		return nil, err
	}
	if cfg.DBDriver == config.SQLite {
		if err := Migrate(db); err != nil {
			return nil, fmt.Errorf("failed to run migrations: %w", err)
		}
		log.Printf("✅ Database file %s opened and migrations applied", cfg.SQLitePath)
		return db, nil
	}

	sqlDB, err := db.DB()
	if err != nil {
		return nil, fmt.Errorf("failed to get underlying DB: %w", err)
	}

	// Connection pool settings
	sqlDB.SetMaxIdleConns(10)
	sqlDB.SetMaxOpenConns(50)
	sqlDB.SetConnMaxLifetime(time.Hour)

	// Apply versioned schema migrations (internal/database/migrations)
	if err := Migrate(db); err != nil {
		return nil, fmt.Errorf("failed to run migrations: %w", err)
	}

	if err := hashLegacyTokens(db); err != nil {
		return nil, fmt.Errorf("failed to hash stored tokens: %w", err)
	}

	log.Println("✅ Database connected and migrations applied")
	return db, nil
}

// Open opens the configured database as it is
func Open(cfg *config.Config, gormCfg *gorm.Config) (*gorm.DB, error) {
	if cfg.DBDriver == config.SQLite {
		db, err := OpenSQLite(cfg.SQLitePath, gormCfg)
		if err != nil {
			return nil, fmt.Errorf("failed to open the database file: %w", err)
		}
		return db, nil
	}
	db, err := openPostgres(cfg.DSN(), gormCfg)
	if err != nil {
		return nil, fmt.Errorf("failed to connect to database: %w", err)
	}
	return db, nil
}

// How long to wait for a PostgreSQL server that is still starting. A
// liveness probe allows a little more than that.
const (
	connectFor   = 40 * time.Second
	connectPause = 2 * time.Second
)

// openPostgres connects, and waits while the server is starting, as it is when
// both are installed together
func openPostgres(dsn string, cfg *gorm.Config) (*gorm.DB, error) {
	deadline := time.Now().Add(connectFor)
	for {
		db, err := gorm.Open(postgres.Open(dsn), cfg)
		if err == nil || !worthWaiting(err) || time.Now().After(deadline) {
			return db, err
		}
		log.Printf("⏳ Waiting for the database: %v", err)
		time.Sleep(connectPause)
	}
}

// worthWaiting is false for a wrong password or a database that doesn't
// exist: waiting won't change those
func worthWaiting(err error) bool {
	text := err.Error()
	return !strings.Contains(text, "SQLSTATE 28") && !strings.Contains(text, "SQLSTATE 3D")
}
