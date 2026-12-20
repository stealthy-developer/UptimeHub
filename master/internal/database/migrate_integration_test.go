//go:build integration

// Run with a disposable PostgreSQL:
//
//	DATABASE_URL='host=localhost user=postgres password=postgres dbname=postgres sslmode=disable' \
//	  go test -tags=integration ./internal/database/
package database

import (
	"os"
	"testing"

	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

var allModels = []interface{}{
	&models.AgentGroup{}, &models.Agent{}, &models.Service{}, &models.CheckResult{},
	&models.UptimeAggregation{}, &models.Incident{}, &models.IncidentUpdate{},
	&models.MaintenanceWindow{}, &models.AdminUser{}, &models.NotificationChannel{},
	&models.AlertLog{},
}

// freshDB creates an empty database for one test and returns a connection.
func freshDB(t *testing.T, name string) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set")
	}
	admin, err := gorm.Open(postgres.Open(dsn), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	admin.Exec("DROP DATABASE IF EXISTS " + name)
	if err := admin.Exec("CREATE DATABASE " + name).Error; err != nil {
		t.Fatal(err)
	}
	db, err := gorm.Open(postgres.Open(dsn+" dbname="+name), &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			sqlDB.Close()
		}
		admin.Exec("DROP DATABASE IF EXISTS " + name)
	})
	return db
}

// assertModelsMatchSchema fails when a model field has no column, so a
// model change without a migration is caught.
func assertModelsMatchSchema(t *testing.T, db *gorm.DB) {
	t.Helper()
	for _, m := range allModels {
		stmt := &gorm.Statement{DB: db}
		if err := stmt.Parse(m); err != nil {
			t.Fatal(err)
		}
		for _, f := range stmt.Schema.Fields {
			if f.DBName == "" {
				continue
			}
			if !db.Migrator().HasColumn(m, f.DBName) {
				t.Errorf("table %s has no column %s (field %s); add a migration", stmt.Schema.Table, f.DBName, f.Name)
			}
		}
	}
}

func TestMigrateFreshDatabase(t *testing.T) {
	db := freshDB(t, "uptimehub_migrate_fresh")
	for i := 0; i < 2; i++ { // the second run must be a no-op
		if err := Migrate(db); err != nil {
			t.Fatalf("run %d: %v", i+1, err)
		}
	}
	assertModelsMatchSchema(t, db)

	var count int64
	db.Raw("SELECT count(*) FROM schema_migrations").Scan(&count)
	if count == 0 {
		t.Fatal("no migrations recorded")
	}
}

// Databases created before versioned migrations were made by AutoMigrate;
// the baseline must adopt them without errors.
func TestMigrateAutoMigratedDatabase(t *testing.T) {
	db := freshDB(t, "uptimehub_migrate_legacy")
	if err := db.AutoMigrate(allModels...); err != nil {
		t.Fatal(err)
	}
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	assertModelsMatchSchema(t, db)

	// Alerts that aren't stored incidents (test and agent alerts) can be logged
	ch := models.NotificationChannel{Name: "c", Type: "webhook"}
	if err := db.Create(&ch).Error; err != nil {
		t.Fatal(err)
	}
	logEntry := models.AlertLog{ChannelID: ch.ID, IncidentID: ch.ID, Status: "sent"}
	if err := db.Create(&logEntry).Error; err != nil {
		t.Fatalf("alert log for an unstored incident: %v", err)
	}
}

func TestHashLegacyTokens(t *testing.T) {
	db := freshDB(t, "uptimehub_migrate_tokens")
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	if err := db.Exec("INSERT INTO agent_groups (name, token) VALUES ('g', 'abc123')").Error; err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := hashLegacyTokens(db); err != nil {
			t.Fatal(err)
		}
	}
	var token string
	db.Raw("SELECT token FROM agent_groups WHERE name = 'g'").Scan(&token)
	want := "sha256:6ca13d52ca70c883e0f0bb101e425a89e8624de51db2d2392593af6a84118090"
	if token != want {
		t.Fatalf("token = %q, want %q", token, want)
	}
}
