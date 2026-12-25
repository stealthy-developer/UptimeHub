// Tests of the PostgreSQL migrations. They need a disposable server:
//
//	DATABASE_URL='host=localhost user=postgres password=postgres dbname=postgres sslmode=disable' \
//	  go test ./internal/database/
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
	&models.AgentGroup{}, &models.Agent{}, &models.Service{}, &models.CheckResult{}, &models.CheckSummary{},
	&models.UptimeAggregation{}, &models.Incident{}, &models.IncidentUpdate{},
	&models.MaintenanceWindow{}, &models.AdminUser{}, &models.NotificationChannel{},
	&models.AlertLog{}, &models.Change{}, &models.Subscriber{}, &models.VisitorMail{},
	&models.ServicePlace{},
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

// Groups deleted before 0.1.1 left their services behind with their last
// status; 0004 cleans those up and leaves everything else alone.
func TestMigrationReleasesOrphanedServices(t *testing.T) {
	db := freshDB(t, "uptimehub_migrate_orphans")
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	// Go back to before 0004, with data from a deleted and a live group
	for _, stmt := range []string{
		"DELETE FROM schema_migrations WHERE version = 4",
		"ALTER TABLE agents DROP COLUMN cluster_id",
		`INSERT INTO agent_groups (id, name, token, deleted_at) VALUES
			('00000000-0000-0000-0000-000000000001', 'prod', 'a', now()),
			('00000000-0000-0000-0000-000000000002', 'live', 'b', NULL)`,
		`INSERT INTO agents (id, agent_group_id, name, token, deleted_at) VALUES
			('00000000-0000-0000-0000-000000000011', '00000000-0000-0000-0000-000000000001', 'gone', 'c', now()),
			('00000000-0000-0000-0000-000000000012', '00000000-0000-0000-0000-000000000002', 'here', 'd', NULL)`,
		`INSERT INTO services (name, url, status, is_public, source, agent_id) VALUES
			('found', 'http://a', 'up', true, 'discovered', '00000000-0000-0000-0000-000000000011'),
			('manual', 'http://b', 'up', true, 'manual', '00000000-0000-0000-0000-000000000011'),
			('live', 'http://c', 'up', true, 'discovered', '00000000-0000-0000-0000-000000000012')`,
	} {
		if err := db.Exec(stmt).Error; err != nil {
			t.Fatal(err)
		}
	}
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}

	var left []models.Service
	if err := db.Order("name").Find(&left).Error; err != nil {
		t.Fatal(err)
	}
	if len(left) != 2 || left[0].Name != "live" || left[1].Name != "manual" {
		t.Fatalf("services left: %+v", left)
	}
	if left[0].Status != "up" || left[0].AgentID == nil || !left[0].IsPublic {
		t.Errorf("the live agent's service changed: %+v", left[0])
	}
	if left[1].Status != "unknown" || left[1].AgentID != nil {
		t.Errorf("manual service not released: %+v", left[1])
	}
	// The deleted group's name is free again
	if err := db.Create(&models.AgentGroup{Name: "prod", Token: "e"}).Error; err != nil {
		t.Errorf("reuse a deleted group's name: %v", err)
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
