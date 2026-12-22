package database

import (
	"fmt"
	"log"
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

	if cfg.DBDriver == config.SQLite {
		db, err := OpenSQLite(cfg.SQLitePath, gormCfg)
		if err != nil {
			return nil, fmt.Errorf("failed to open the database file: %w", err)
		}
		if err := Migrate(db); err != nil {
			return nil, fmt.Errorf("failed to run migrations: %w", err)
		}
		log.Printf("✅ Database file %s opened and migrations applied", cfg.SQLitePath)
		return db, nil
	}

	db, err := gorm.Open(postgres.Open(cfg.DSN()), gormCfg)
	if err != nil {
		return nil, fmt.Errorf("failed to connect to database: %w", err)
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
