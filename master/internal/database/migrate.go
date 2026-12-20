package database

import (
	"fmt"
	"log"

	"gorm.io/gorm"

	"github.com/stealthy-developer/UptimeHub/master/internal/database/migrations"
)

// migrationLockID is the PostgreSQL advisory lock that keeps two masters
// starting at the same time from migrating at once.
const migrationLockID = 7_442_016_001

// Migrate applies pending SQL migrations in order, each in its own
// transaction, and records them in schema_migrations.
func Migrate(db *gorm.DB) error {
	all, err := migrations.All()
	if err != nil {
		return err
	}

	// Pin one connection so the advisory lock and the migrations share it
	return db.Connection(func(conn *gorm.DB) error {
		if err := conn.Exec("SELECT pg_advisory_lock(?)", migrationLockID).Error; err != nil {
			return fmt.Errorf("lock migrations: %w", err)
		}
		defer conn.Exec("SELECT pg_advisory_unlock(?)", migrationLockID)

		if err := conn.Exec(`CREATE TABLE IF NOT EXISTS schema_migrations (
			version    bigint PRIMARY KEY,
			name       text NOT NULL,
			applied_at timestamptz NOT NULL DEFAULT now()
		)`).Error; err != nil {
			return fmt.Errorf("create schema_migrations: %w", err)
		}

		var done []int64
		if err := conn.Raw("SELECT version FROM schema_migrations").Scan(&done).Error; err != nil {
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
			err := conn.Transaction(func(tx *gorm.DB) error {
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
	})
}
