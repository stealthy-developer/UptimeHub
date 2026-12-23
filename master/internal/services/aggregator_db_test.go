package services

import (
	"context"
	"reflect"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/stealthy-developer/UptimeHub/master/internal/database/dbtest"
	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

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
	db := dbtest.New(t, "uptimehub_services_uptime")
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
	db := dbtest.New(t, "uptimehub_services_gap")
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

func TestUptimeLeavesOutMaintenance(t *testing.T) {
	db := dbtest.New(t, "uptimehub_services_planned")
	day := time.Now().UTC().Truncate(24*time.Hour).AddDate(0, 0, -3)
	svc := models.Service{Name: "svc", Type: "http", URL: "http://x", CheckInterval: 60}
	other := models.Service{Name: "other", Type: "http", URL: "http://y", CheckInterval: 60}
	for _, s := range []*models.Service{&svc, &other} {
		if err := db.Create(s).Error; err != nil {
			t.Fatal(err)
		}
		// Down from 10:00 to 12:00
		if err := db.CreateInBatches(dayOfChecks(s.ID, day, time.Minute, 10*time.Hour, 2*time.Hour), 500).Error; err != nil {
			t.Fatal(err)
		}
	}
	// 90 minutes of that were planned, in two windows that overlap
	for _, w := range []models.MaintenanceWindow{
		{Title: "disks", ServiceIDs: models.UUIDArray{svc.ID}, ScheduledStart: day.Add(10 * time.Hour), ScheduledEnd: day.Add(11 * time.Hour)},
		{Title: "network", ServiceIDs: models.UUIDArray{svc.ID}, ScheduledStart: day.Add(10*time.Hour + 30*time.Minute), ScheduledEnd: day.Add(11*time.Hour + 30*time.Minute)},
	} {
		if err := db.Create(&w).Error; err != nil {
			t.Fatal(err)
		}
	}
	for _, want := range []struct {
		svc models.Service
		pct float64
	}{
		{svc, 97.78},   // down for 30 minutes of 22.5 hours
		{other, 91.67}, // down for 2 hours of 24
	} {
		stats, err := loadPeriodStats(db, want.svc, day, day.AddDate(0, 0, 1))
		if err != nil {
			t.Fatal(err)
		}
		if got := stats.uptimePct(); got < want.pct-0.05 || got > want.pct+0.05 {
			t.Errorf("%s: uptime %.2f%%, want about %.2f%%", want.svc.Name, got, want.pct)
		}
	}
}

func TestOutside(t *testing.T) {
	at := func(hour int) time.Time { return time.Date(2026, 12, 1, hour, 0, 0, 0, time.UTC) }
	window := func(from, to int) models.MaintenanceWindow {
		return models.MaintenanceWindow{ScheduledStart: at(from), ScheduledEnd: at(to)}
	}
	for _, tc := range []struct {
		name    string
		windows []models.MaintenanceWindow
		want    []span
	}{
		{"none", nil, []span{{at(8), at(20)}}},
		{"in the middle", []models.MaintenanceWindow{window(10, 11)}, []span{{at(8), at(10)}, {at(11), at(20)}}},
		{"at both ends", []models.MaintenanceWindow{window(7, 9), window(19, 22)}, []span{{at(9), at(19)}}},
		{"one inside another", []models.MaintenanceWindow{window(9, 15), window(10, 11)}, []span{{at(8), at(9)}, {at(15), at(20)}}},
		{"all of it", []models.MaintenanceWindow{window(8, 20)}, nil},
	} {
		if got := outside(tc.windows, at(8), at(20)); !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}
