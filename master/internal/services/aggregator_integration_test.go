//go:build integration

// Run with a disposable PostgreSQL:
//
//	DATABASE_URL='host=localhost user=postgres password=postgres sslmode=disable' \
//	  go test -tags=integration ./internal/services/
package services

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/driver/postgres"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"

	"github.com/stealthy-developer/UptimeHub/master/internal/database"
	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

func testDB(t *testing.T, name string) *gorm.DB {
	t.Helper()
	dsn := os.Getenv("DATABASE_URL")
	if dsn == "" {
		t.Skip("DATABASE_URL not set")
	}
	quiet := &gorm.Config{Logger: logger.Default.LogMode(logger.Silent)}
	admin, err := gorm.Open(postgres.Open(dsn), quiet)
	if err != nil {
		t.Fatal(err)
	}
	admin.Exec("DROP DATABASE IF EXISTS " + name)
	if err := admin.Exec("CREATE DATABASE " + name).Error; err != nil {
		t.Fatal(err)
	}
	db, err := gorm.Open(postgres.Open(dsn+" dbname="+name), quiet)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if sqlDB, err := db.DB(); err == nil {
			sqlDB.Close()
		}
		admin.Exec("DROP DATABASE IF EXISTS " + name)
	})
	if err := database.Migrate(db); err != nil {
		t.Fatal(err)
	}
	return db
}

// dayOfChecks returns a day of checks as an agent makes them: every interval
// while the service is up, every 10 seconds while it is down
func dayOfChecks(serviceID uuid.UUID, day time.Time, interval, downFrom, downFor time.Duration) []models.CheckResult {
	var out []models.CheckResult
	for at := time.Duration(0); at < 24*time.Hour; {
		up := at < downFrom || at >= downFrom+downFor
		out = append(out, models.CheckResult{ServiceID: serviceID, AgentID: uuid.New(), IsUp: up, ResponseTime: 20, CheckedAt: day.Add(at)})
		if up {
			at += interval
		} else {
			at += 10 * time.Second
		}
	}
	return out
}

func TestUptimeCountsTimeNotChecks(t *testing.T) {
	db := testDB(t, "uptimehub_services_uptime")
	now := time.Now().UTC()
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	day := today.AddDate(0, 0, -5)

	ids := map[int]uuid.UUID{}
	for _, interval := range []int{30, 60, 300} {
		svc := models.Service{Name: "svc", Type: "http", URL: "http://x", CheckInterval: interval}
		if err := db.Create(&svc).Error; err != nil {
			t.Fatal(err)
		}
		ids[interval] = svc.ID
		results := dayOfChecks(svc.ID, day, time.Duration(interval)*time.Second, 10*time.Hour, time.Hour)
		if err := db.CreateInBatches(results, 500).Error; err != nil {
			t.Fatal(err)
		}
		// What versions before 0.1.1 stored for that day
		if err := db.Create(&models.UptimeAggregation{ServiceID: svc.ID, PeriodStart: day, PeriodEnd: day.AddDate(0, 0, 1),
			PeriodType: "daily", TotalChecks: 1, Successful: 0, UptimePct: 43.4}).Error; err != nil {
			t.Fatal(err)
		}
	}
	// A day whose raw results are gone keeps its stored value
	old := today.AddDate(0, 0, -40)
	if err := db.Create(&models.UptimeAggregation{ServiceID: ids[30], PeriodStart: old, PeriodEnd: old.AddDate(0, 0, 1),
		PeriodType: "daily", TotalChecks: 100, Successful: 99, UptimePct: 99}).Error; err != nil {
		t.Fatal(err)
	}

	NewAggregatorService(db, 90, 7).rebuildHistory(context.Background(), now)

	for interval, id := range ids {
		var agg models.UptimeAggregation
		if err := db.First(&agg, "service_id = ? AND period_start = ? AND period_type = 'daily'", id, day).Error; err != nil {
			t.Fatal(err)
		}
		// One hour down out of 24
		if agg.UptimePct < 95.7 || agg.UptimePct > 95.9 {
			t.Errorf("checked every %ds: uptime %.2f%%, want about 95.83%%", interval, agg.UptimePct)
		}
	}
	var kept models.UptimeAggregation
	if err := db.First(&kept, "service_id = ? AND period_start = ?", ids[30], old).Error; err != nil || kept.UptimePct != 99 {
		t.Errorf("day without raw results: %v %v, want 99", kept.UptimePct, err)
	}
}

func TestUptimeLeavesOutTimeWithoutChecks(t *testing.T) {
	db := testDB(t, "uptimehub_services_gap")
	day := time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, -3)
	svc := models.Service{Name: "svc", Type: "http", URL: "http://x", CheckInterval: 60}
	if err := db.Create(&svc).Error; err != nil {
		t.Fatal(err)
	}
	// One hour up, one hour down, then the agent goes silent
	var results []models.CheckResult
	for m := 0; m < 120; m++ {
		results = append(results, models.CheckResult{ServiceID: svc.ID, AgentID: uuid.New(), IsUp: m < 60, CheckedAt: day.Add(time.Duration(m) * time.Minute)})
	}
	if err := db.CreateInBatches(results, 500).Error; err != nil {
		t.Fatal(err)
	}
	s := NewAggregatorService(db, 90, 7)
	if err := s.aggregateService(svc, "daily", day, day.AddDate(0, 0, 1)); err != nil {
		t.Fatal(err)
	}
	var agg models.UptimeAggregation
	if err := db.First(&agg, "service_id = ?", svc.ID).Error; err != nil {
		t.Fatal(err)
	}
	if agg.UptimePct < 49 || agg.UptimePct > 51 || agg.TotalChecks != 120 || agg.Successful != 60 {
		t.Errorf("got %+v, want about 50%% from 120 checks", agg)
	}
}
