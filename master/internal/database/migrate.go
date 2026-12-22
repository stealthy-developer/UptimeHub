package database

import (
	"fmt"
	"log"

	"gorm.io/gorm"

	"github.com/stealthy-developer/UptimeHub/master/internal/database/dialect"
	"github.com/stealthy-developer/UptimeHub/master/internal/database/migrations"
)

// migrationLockID is the PostgreSQL advisory lock that keeps two masters
// starting at the same time from migrating at once.
const migrationLockID = 7_442_016_001

// Migrate applies pending SQL migrations in order, each in its own
// transaction, and records them in schema_migrations.
func Migrate(db *gorm.DB) error {
	if dialect.IsSQLite(db) {
		all, err := migrations.SQLite()
		if err != nil {
			return err
		}
		return migrate(db, all, `CREATE TABLE IF NOT EXISTS schema_migrations (
			version    integer PRIMARY KEY,
			name       text NOT NULL,
			applied_at text NOT NULL DEFAULT (strftime('%Y-%m-%d %H:%M:%f000+00:00', 'now'))
		)`)
	}

	all, err := migrations.Postgres()
	if err != nil {
		return err
	}
	// Pin one connection so the advisory lock and the migrations share it
	return db.Connection(func(conn *gorm.DB) error {
		if err := conn.Exec("SELECT pg_advisory_lock(?)", migrationLockID).Error; err != nil {
			return fmt.Errorf("lock migrations: %w", err)
		}
		defer conn.Exec("SELECT pg_advisory_unlock(?)", migrationLockID)

		return migrate(conn, all, `CREATE TABLE IF NOT EXISTS schema_migrations (
			version    bigint PRIMARY KEY,
			name       text NOT NULL,
			applied_at timestamptz NOT NULL DEFAULT now()
		)`)
	})
}

func migrate(db *gorm.DB, all []migrations.Migration, createTable string) error {
	if err := db.Exec(createTable).Error; err != nil {
		return fmt.Errorf("create schema_migrations: %w", err)
	}

	var done []int64
	if err := db.Raw("SELECT version FROM schema_migrations").Scan(&done).Error; err != nil {
		return fmt.Errorf("read schema_migrations: %w", err)
	}
	applied := make(map[int]bool, len(done))
	for _, v := range done {
		applied[int(v)] = true
	}

	for _, m := range all {
		if applied[m.Version] {
			continue
		}
		err := db.Transaction(func(tx *gorm.DB) error {
			for _, stmt := range m.Statements {
				if err := tx.Exec(stmt).Error; err != nil {
					return err
				}
			}
			return tx.Exec("INSERT INTO schema_migrations (version, name) VALUES (?, ?)", m.Version, m.Name).Error
		})
		if err != nil {
			return fmt.Errorf("migration %04d_%s: %w", m.Version, m.Name, err)
		}
		log.Printf("🗄️  Applied migration %04d_%s", m.Version, m.Name)
	}
	return nil
}
