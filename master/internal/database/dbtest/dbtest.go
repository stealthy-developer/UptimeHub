// Package dbtest gives each test an empty database with UptimeHub's schema.
//
// That is a SQLite file, so the tests need nothing else. Set DATABASE_URL to
// run the same tests on a disposable PostgreSQL server instead:
//
//	DATABASE_URL='host=localhost user=postgres password=postgres sslmode=disable' \
//	  go test -p 1 ./internal/...
package dbtest

import (
	"os"
	"path/filepath"
	"testing"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/stealthy-developer/UptimeHub/master/internal/database"
)

// New returns a database for one test. On PostgreSQL it is called name.
func New(t *testing.T, name string) *gorm.DB {
	t.Helper()
	var db *gorm.DB
	if os.Getenv("DATABASE_URL") != "" {
		db = Postgres(t, name)
	} else {
		db = SQLite(t)
	}
	if err := database.Migrate(db); err != nil {
		t.Fatal(err)
	}
	return db
}

// SQLite returns an empty database file, without the schema
func SQLite(t *testing.T) *gorm.DB {
	t.Helper()
	db, err := database.OpenSQLite(filepath.Join(t.TempDir(), "uptimehub.db"), quiet())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { closeDB(db) })
	return db
}

// Postgres returns an empty database on the server at DATABASE_URL, without
// the schema. It skips the test when there is none.
func Postgres(t *testing.T, name string) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set")
	}
	admin, err := gorm.Open(postgres.Open(dsn), quiet())
	if err != nil {
		t.Fatal(err)
	}
	admin.Exec("DROP DATABASE IF EXISTS " + name)
	if err := admin.Exec("CREATE DATABASE " + name).Error; err != nil {
		t.Fatal(err)
	}
	db, err := gorm.Open(postgres.Open(dsn+" dbname="+name), quiet())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		closeDB(db)
		admin.Exec("DROP DATABASE IF EXISTS " + name)
		closeDB(admin)
	})
	return db
}

func quiet() *gorm.Config {
	return &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)}
}

func closeDB(db *gorm.DB) {
	if pool, err := db.DB(); err == nil {
		pool.Close()
	}
}
