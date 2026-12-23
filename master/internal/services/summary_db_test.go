package services

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/stealthy-developer/UptimeHub/master/internal/database/dbtest"
	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

// totals adds up everything recorded about a service, summed up or not
type totals struct {
	Checks, Failures int
	TotalMs          int64
	MaxMs            int
}

func recorded(t *testing.T, db *gorm.DB, id uuid.UUID) totals {
	t.Helper()
	var out totals
	if err := db.Raw(`
		SELECT SUM(checks) AS checks, SUM(failures) AS failures, CAST(SUM(total_ms) AS bigint) AS total_ms, MAX(max_ms) AS max_ms FROM (
			SELECT 1 AS checks, CASE WHEN is_up THEN 0 ELSE 1 END AS failures, CASE WHEN is_up THEN response_time ELSE 0 END AS total_ms,
			       CASE WHEN is_up THEN response_time END AS max_ms
			FROM check_results WHERE service_id = @id
			UNION ALL
			SELECT checks, failures, total_ms, max_ms FROM check_summaries WHERE service_id = @id
		) every`, map[string]interface{}{"id": id}).Scan(&out).Error; err != nil {
		t.Fatal(err)
	}
	return out
}

func count(t *testing.T, db *gorm.DB, model interface{}, where string, args ...interface{}) int64 {
	t.Helper()
	var n int64
	if err := db.Model(model).Where(where, args...).Count(&n).Error; err != nil {
		t.Fatal(err)
	}
	return n
}

// An install upgraded from an earlier version has 90 days of single results
func TestOldChecksAreSummedUpWithoutLosingAny(t *testing.T) {
	db := dbtest.New(t, "uptimehub_services_summary")
	now := time.Now().UTC()
	today := startOfDay(now)
	oldDay := today.AddDate(0, 0, -20)
	cutoff := today.AddDate(0, 0, -7)

	svc := models.Service{Name: "svc", Type: "http", URL: "http://x", CheckInterval: 60}
	if err := db.Create(&svc).Error; err != nil {
		t.Fatal(err)
	}
	gone := models.Service{Name: "deleted", Type: "http", URL: "http://y", CheckInterval: 60}
	if err := db.Create(&gone).Error; err != nil {
		t.Fatal(err)
	}
	results := dayOfChecks(svc.ID, oldDay, time.Minute, 10*time.Hour, time.Hour)
	results = append(results, dayOfChecks(svc.ID, cutoff.AddDate(0, 0, -1), time.Minute, 0, 0)...)
	results = append(results, dayOfChecks(svc.ID, cutoff, time.Minute, 0, 0)...)
	results = append(results, dayOfChecks(gone.ID, oldDay, time.Minute, 0, 0)...)
	for i := range results {
		results[i].ResponseTime = i%50 + 1
	}
	if err := db.CreateInBatches(results, 500).Error; err != nil {
		t.Fatal(err)
	}
	if err := db.Delete(&gone).Error; err != nil {
		t.Fatal(err)
	}
	before, beforeGone := recorded(t, db, svc.ID), recorded(t, db, gone.ID)

	s := NewAggregatorService(db, 90, 7)
	s.rebuildHistory(context.Background(), now)
	s.summarizeOldChecks(context.Background(), now)

	if after := recorded(t, db, svc.ID); after != before {
		t.Errorf("totals changed: %+v, want %+v", after, before)
	}
	if after := recorded(t, db, gone.ID); after != beforeGone {
		t.Errorf("deleted service's totals changed: %+v, want %+v", after, beforeGone)
	}
	if n := count(t, db, &models.CheckResult{}, "checked_at < ?", cutoff); n != 0 {
		t.Errorf("%d results older than the last 7 days are left", n)
	}
	if n := count(t, db, &models.CheckResult{}, "checked_at >= ?", cutoff); n != 24*60 {
		t.Errorf("%d of the newer results are left, want all %d", n, 24*60)
	}
	if n := count(t, db, &models.CheckSummary{}, "service_id = ?", svc.ID); n != 2*96 {
		t.Errorf("%d summaries for two days, want %d", n, 2*96)
	}

	uptime := func() float64 {
		var agg models.UptimeAggregation
		if err := db.First(&agg, "service_id = ? AND period_start = ? AND period_type = 'daily'", svc.ID, oldDay).Error; err != nil {
			t.Fatal(err)
		}
		return agg.UptimePct
	}
	if pct := uptime(); pct < 95.7 || pct > 95.9 {
		t.Errorf("uptime of the summed-up day = %.2f%%, want about 95.83%%", pct)
	}

	// An agent that was cut off sends one more result for that day: it is
	// added to the summary, and the day's uptime isn't worked out from it
	late := models.CheckResult{ServiceID: svc.ID, AgentID: uuid.New(), IsUp: false, ResponseTime: 5, CheckedAt: oldDay.Add(3 * time.Hour)}
	if err := db.Create(&late).Error; err != nil {
		t.Fatal(err)
	}
	s.rebuildHistory(context.Background(), now)
	s.summarizeOldChecks(context.Background(), now)
	want := before
	want.Checks++
	want.Failures++
	if after := recorded(t, db, svc.ID); after != want {
		t.Errorf("after a late result: %+v, want %+v", after, want)
	}
	if n := count(t, db, &models.CheckSummary{}, "service_id = ?", svc.ID); n != 2*96 {
		t.Errorf("a late result made a new summary: %d", n)
	}
	if pct := uptime(); pct < 95.7 {
		t.Errorf("a late result changed the day's uptime to %.2f%%", pct)
	}
}

func TestSummingUpCanBeTurnedOff(t *testing.T) {
	db := dbtest.New(t, "uptimehub_services_summary_off")
	now := time.Now().UTC()
	svc := models.Service{Name: "svc", Type: "http", URL: "http://x", CheckInterval: 300}
	if err := db.Create(&svc).Error; err != nil {
		t.Fatal(err)
	}
	day := startOfDay(now).AddDate(0, 0, -30)
	if err := db.CreateInBatches(dayOfChecks(svc.ID, day, 5*time.Minute, 0, 0), 500).Error; err != nil {
		t.Fatal(err)
	}
	NewAggregatorService(db, 90, 90).summarizeOldChecks(context.Background(), now)
	if n := count(t, db, &models.CheckResult{}, "service_id = ?", svc.ID); n != 288 {
		t.Errorf("%d results left with RAW_CHECK_DAYS=90, want all 288", n)
	}
}

func TestOldSummariesArePruned(t *testing.T) {
	db := dbtest.New(t, "uptimehub_services_summary_prune")
	now := time.Now().UTC()
	for _, days := range []int{91, 89} {
		if err := db.Create(&models.CheckSummary{ServiceID: uuid.New(), PeriodStart: now.AddDate(0, 0, -days), Checks: 1}).Error; err != nil {
			t.Fatal(err)
		}
	}
	NewAggregatorService(db, 90, 7).pruneCheckResults()
	if n := count(t, db, &models.CheckSummary{}, "true"); n != 1 {
		t.Errorf("%d summaries left, want only the one inside 90 days", n)
	}
}
