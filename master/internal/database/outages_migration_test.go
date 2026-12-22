package database

import (
	"path/filepath"
	"testing"

	"gorm.io/gorm"

	"github.com/stealthy-developer/UptimeHub/master/internal/database/migrations"
	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

// An upgrade must not send alerts again for incidents that the version before
// has told people about, and still has to tell when an open one is over
func TestMigrationKeepsToldIncidentsQuiet(t *testing.T) {
	for name, tt := range map[string]struct {
		open func(*testing.T) *gorm.DB
		all  func() ([]migrations.Migration, error)
	}{
		"sqlite":   {func(t *testing.T) *gorm.DB { return openFile(t, filepath.Join(t.TempDir(), "uptimehub.db")) }, migrations.SQLite},
		"postgres": {func(t *testing.T) *gorm.DB { return freshDB(t, "uptimehub_migrate_outages") }, migrations.Postgres},
	} {
		t.Run(name, func(t *testing.T) {
			db := tt.open(t)
			all, err := tt.all()
			if err != nil {
				t.Fatal(err)
			}
			var before []migrations.Migration
			for _, m := range all {
				if m.Version < 7 {
					before = append(before, m)
				}
			}
			if err := migrate(db, before, "CREATE TABLE schema_migrations (version integer PRIMARY KEY, name text NOT NULL)"); err != nil {
				t.Fatal(err)
			}
			for _, stmt := range []string{
				`INSERT INTO services (id, name, url, status, is_public) VALUES
					('00000000-0000-0000-0000-000000000001', 'shop', 'http://shop', 'down', false)`,
				`INSERT INTO incidents (id, service_id, title, status, severity, started_at, resolved_at, is_manual) VALUES
					('00000000-0000-0000-0000-000000000011', '00000000-0000-0000-0000-000000000001', 'open', 'investigating', 'major', '2026-12-22 10:00:00.000000000+00:00', NULL, false),
					('00000000-0000-0000-0000-000000000012', '00000000-0000-0000-0000-000000000001', 'over', 'resolved', 'major', '2026-12-21 10:00:00.000000000+00:00', '2026-12-21 11:00:00.000000000+00:00', false),
					('00000000-0000-0000-0000-000000000013', NULL, 'by hand', 'investigating', 'minor', '2026-12-20 10:00:00.000000000+00:00', NULL, true)`,
			} {
				if err := db.Exec(stmt).Error; err != nil {
					t.Fatal(err)
				}
			}
			if err := Migrate(db); err != nil {
				t.Fatal(err)
			}
			assertModelsMatchSchema(t, db)

			var incidents []models.Incident
			if err := db.Order("started_at DESC").Find(&incidents).Error; err != nil || len(incidents) != 3 {
				t.Fatalf("incidents = %+v, %v", incidents, err)
			}
			open, over, byHand := incidents[0], incidents[1], incidents[2]
			if open.OutageID == nil || *open.OutageID != open.ID || open.AlertedAt == nil || open.RecoveryAlertedAt != nil {
				t.Errorf("open incident: %+v", open)
			}
			if over.AlertedAt == nil || over.RecoveryAlertedAt == nil || !over.RecoveryAlertedAt.Equal(*over.ResolvedAt) {
				t.Errorf("resolved incident: %+v", over)
			}
			if byHand.OutageID != nil || byHand.AlertedAt != nil {
				t.Errorf("incident opened by hand: %+v", byHand)
			}
		})
	}
}
