package database

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

func openFile(t *testing.T, path string) *gorm.DB {
	t.Helper()
	db, err := OpenSQLite(path, &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if pool, err := db.DB(); err == nil {
			pool.Close()
		}
	})
	return db
}

func migratedFile(t *testing.T) *gorm.DB {
	t.Helper()
	db := openFile(t, filepath.Join(t.TempDir(), "sub folder", "uptime?hub.db")) // made if missing
	for i := 0; i < 2; i++ {                                                     // the second run must be a no-op
		if err := Migrate(db); err != nil {
			t.Fatalf("run %d: %v", i+1, err)
		}
	}
	return db
}

func pragma(t *testing.T, db *gorm.DB, name string) string {
	t.Helper()
	var value string
	if err := db.Raw("PRAGMA " + name).Row().Scan(&value); err != nil {
		t.Fatal(err)
	}
	return value
}

func TestSQLiteFile(t *testing.T) {
	db := migratedFile(t)
	assertModelsMatchSchema(t, db)
	for name, want := range map[string]string{
		"journal_mode": "wal", "foreign_keys": "1", "busy_timeout": "10000", "auto_vacuum": "2", "synchronous": "1",
	} {
		if got := pragma(t, db, name); got != want {
			t.Errorf("%s = %s, want %s", name, got, want)
		}
	}
}

func TestSQLiteStoresTimes(t *testing.T) {
	db := migratedFile(t)
	karachi := time.FixedZone("PKT", 5*3600)
	at := time.Date(2026, 12, 22, 3, 30, 0, 123456789, karachi) // still the 21st in UTC
	service := uuid.New()
	checks := []models.CheckResult{
		{ServiceID: service, AgentID: uuid.New(), IsUp: true, CheckedAt: at},
		{ServiceID: service, AgentID: uuid.New(), IsUp: false, CheckedAt: at.UTC().Add(time.Second)},
	}
	if err := db.Create(&checks).Error; err != nil {
		t.Fatal(err)
	}
	if checks[0].ID == uuid.Nil || checks[0].ID == checks[1].ID {
		t.Errorf("IDs = %s, %s", checks[0].ID, checks[1].ID)
	}

	var stored string
	if err := db.Raw("SELECT checked_at || '' FROM check_results ORDER BY checked_at").Row().Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(stored, "2026-12-21") {
		t.Errorf("stored %q, want UTC", stored)
	}

	var first models.CheckResult
	if err := db.Where("checked_at < ?", at.Add(time.Millisecond)).First(&first).Error; err != nil {
		t.Fatal(err)
	}
	if want := at.Truncate(time.Microsecond); !first.CheckedAt.Equal(want) || first.CheckedAt.Location() != time.UTC || !first.IsUp {
		t.Errorf("read %v (up: %v), want %v in UTC", first.CheckedAt, first.IsUp, want)
	}
	var newest struct{ At, Never *time.Time }
	if err := db.Raw("SELECT MAX(checked_at) AS at, (SELECT MAX(created_at) FROM services) AS never FROM check_results").Scan(&newest).Error; err != nil {
		t.Fatal(err)
	}
	if newest.At == nil || !newest.At.Equal(at.Add(time.Second).Truncate(time.Microsecond)) || newest.Never != nil {
		t.Errorf("MAX = %v, %v", newest.At, newest.Never)
	}

	// The database's own clock writes the same format
	var applied time.Time
	if err := db.Raw("SELECT applied_at FROM schema_migrations").Row().Scan(&applied); err != nil {
		t.Fatal(err)
	}
	if time.Since(applied) > time.Minute {
		t.Errorf("applied_at = %v", applied)
	}
}

func TestSQLiteFillsInDefaults(t *testing.T) {
	db := migratedFile(t)
	ch := models.NotificationChannel{Name: "c", Type: "webhook", Config: models.JSON{"url": "http://x"}}
	if err := db.Create(&ch).Error; err != nil {
		t.Fatal(err)
	}
	inc := models.Incident{Title: "t"}
	if err := db.Create(&inc).Error; err != nil {
		t.Fatal(err)
	}
	if ch.ID == uuid.Nil || ch.Enabled || inc.Status != "investigating" || time.Since(inc.StartedAt) > time.Minute {
		t.Errorf("channel %+v, incident %+v", ch, inc)
	}
	var back models.NotificationChannel
	if err := db.First(&back, "id = ?", ch.ID).Error; err != nil || back.Config["url"] != "http://x" {
		t.Errorf("read back %+v: %v", back, err)
	}
	if err := db.Create(&models.AlertLog{ChannelID: uuid.New(), IncidentID: inc.ID, Status: "sent"}).Error; err == nil {
		t.Error("an alert log for a missing channel was accepted")
	}
}

// Agents report while the master stores its own results and people load pages
func TestSQLiteWritesAtTheSameTime(t *testing.T) {
	db := migratedFile(t)
	const writers, rounds = 8, 25
	errs := make(chan error, writers)
	for w := 0; w < writers; w++ {
		go func() {
			var err error
			for i := 0; i < rounds && err == nil; i++ {
				err = db.Transaction(func(tx *gorm.DB) error {
					var n int64
					if err := tx.Model(&models.Service{}).Count(&n).Error; err != nil {
						return err
					}
					return tx.Create(&models.Service{Name: "s", Type: "http", URL: "http://x"}).Error
				})
			}
			errs <- err
		}()
	}
	for w := 0; w < writers; w++ {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
	var n int64
	db.Model(&models.Service{}).Count(&n)
	if n != writers*rounds {
		t.Errorf("%d rows, want %d", n, writers*rounds)
	}
}

func TestStoredSecret(t *testing.T) {
	path := filepath.Join(t.TempDir(), "uptimehub.db")
	db := openFile(t, path)
	if err := Migrate(db); err != nil {
		t.Fatal(err)
	}
	secret, err := StoredSecret(db, "jwt_secret")
	if err != nil || len(secret) != 64 {
		t.Fatalf("secret %q: %v", secret, err)
	}
	again, err := StoredSecret(openFile(t, path), "jwt_secret")
	if err != nil || again != secret {
		t.Errorf("after a restart: %q, %v; want %q", again, err, secret)
	}
	if other, _ := StoredSecret(db, "other"); other == secret {
		t.Error("two names share a secret")
	}
}

func TestBackupAndFreeSpace(t *testing.T) {
	db := migratedFile(t)
	service := uuid.New()
	var checks []models.CheckResult
	for i := 0; i < 5000; i++ {
		checks = append(checks, models.CheckResult{ServiceID: service, AgentID: service, CheckedAt: time.Now().Add(time.Duration(i) * time.Second)})
	}
	if err := db.CreateInBatches(checks, 500).Error; err != nil {
		t.Fatal(err)
	}

	copied := filepath.Join(t.TempDir(), "backup.db")
	if err := Backup(db, copied); err != nil {
		t.Fatal(err)
	}
	var n int64
	if err := openFile(t, copied).Model(&models.CheckResult{}).Count(&n).Error; err != nil || n != 5000 {
		t.Errorf("the copy has %d checks: %v", n, err)
	}
	if err := Backup(db, copied); err == nil {
		t.Error("a backup replaced a file that was there")
	}

	size := func() int64 {
		if err := db.WithContext(context.Background()).Exec("PRAGMA wal_checkpoint(TRUNCATE)").Error; err != nil {
			t.Fatal(err)
		}
		var file string
		if err := db.Raw("SELECT file FROM pragma_database_list WHERE name = 'main'").Row().Scan(&file); err != nil {
			t.Fatal(err)
		}
		info, err := os.Stat(file)
		if err != nil {
			t.Fatal(err)
		}
		return info.Size()
	}
	before := size()
	if err := db.Where("service_id = ?", service).Delete(&models.CheckResult{}).Error; err != nil {
		t.Fatal(err)
	}
	if err := FreeSpace(db); err != nil {
		t.Fatal(err)
	}
	if after := size(); after > before/2 {
		t.Errorf("the file went from %d to %d bytes after deleting everything", before, after)
	}
}
