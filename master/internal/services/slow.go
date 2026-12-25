package services

import (
	"context"
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/stealthy-developer/UptimeHub/master/internal/models"
	"github.com/stealthy-developer/UptimeHub/master/internal/notifier"
)

const (
	// slowPatience is how long a service has to be slow before people hear
	// about it. A few slow minutes, as during a new version, are no news.
	slowPatience = 5 * time.Minute
	slowLook     = 30 * time.Second
)

// SlowWarnings tells people about services that answer, but slowly, and when
// they are fast again. It is not an outage: no incident, and no downtime.
type SlowWarnings struct {
	db     *gorm.DB
	alerts alertSender
}

// NewSlowWarnings creates the warnings; Start sends them
func NewSlowWarnings(db *gorm.DB, alerts alertSender) *SlowWarnings {
	return &SlowWarnings{db: db, alerts: alerts}
}

// Start looks for slow services until ctx is cancelled
func (w *SlowWarnings) Start(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(slowLook)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				if err := w.look(now); err != nil {
					log.Printf("⚠️  Looking for slow services failed: %v", err)
				}
			}
		}
	}()
}

func (w *SlowWarnings) look(now time.Time) error {
	var slow []models.Service
	if err := w.db.Where("slow_since <= ? AND slow_warned_at IS NULL AND status = 'degraded'", now.Add(-slowPatience)).
		Order("name").Find(&slow).Error; err != nil {
		return err
	}
	var news []models.Service
	for _, svc := range slow {
		quiet, err := InMaintenance(w.db, svc.ID, now)
		if err != nil {
			return err
		}
		if !quiet {
			news = append(news, svc)
		}
	}
	if err := w.mark(news, now); err != nil {
		return err
	}
	if len(news) > 0 {
		took, err := w.average(news, now)
		if err != nil {
			return err
		}
		w.alerts.NotifyAbout(news, func(svcs []models.Service) *models.Incident { return slowAlert(svcs, took, now) })
	}

	var fast []models.Service
	if err := w.db.Where("slow_since IS NULL AND slow_warned_at IS NOT NULL").Order("name").Find(&fast).Error; err != nil {
		return err
	}
	if err := w.mark(fast, nil); err != nil {
		return err
	}
	if len(fast) > 0 {
		w.alerts.NotifyAbout(fast, func(svcs []models.Service) *models.Incident { return fastAlert(svcs, now) })
	}
	return nil
}

// mark notes that people were told, before they are: better one warning lost
// than one every 30 seconds
func (w *SlowWarnings) mark(svcs []models.Service, at interface{}) error {
	if len(svcs) == 0 {
		return nil
	}
	ids := make([]uuid.UUID, 0, len(svcs))
	for _, svc := range svcs {
		ids = append(ids, svc.ID)
	}
	return w.db.Model(&models.Service{}).Where("id IN ?", ids).UpdateColumn("slow_warned_at", at).Error
}

// average returns how many milliseconds each service took to answer lately
func (w *SlowWarnings) average(svcs []models.Service, now time.Time) (map[uuid.UUID]int, error) {
	took := map[uuid.UUID]int{}
	for _, svc := range svcs {
		var ms float64
		if err := w.db.Model(&models.CheckResult{}).
			Where("service_id = ? AND is_up = true AND checked_at >= ?", svc.ID, now.Add(-slowPatience)).
			Select("CAST(COALESCE(AVG(response_time), 0) AS double precision)").Row().Scan(&ms); err != nil {
			return nil, err
		}
		took[svc.ID] = int(ms)
	}
	return took, nil
}

// slowAlert is one alert for all services that turned out to be slow
func slowAlert(svcs []models.Service, took map[uuid.UUID]int, now time.Time) *models.Incident {
	lines := make([]string, 0, len(svcs))
	for i, svc := range svcs {
		if i == maxListed {
			lines = append(lines, fmt.Sprintf("and %d more", len(svcs)-i))
			break
		}
		text := "took " + humanMs(took[svc.ID]) + " on average in the last 5 minutes, more than " + humanMs(svc.SlowMs)
		if len(svcs) == 1 {
			lines = append(lines, "Its answers "+text+".")
		} else {
			lines = append(lines, "• "+svc.Name+": "+text)
		}
	}
	alert := &models.Incident{
		ID:          uuid.New(),
		Title:       svcs[0].Name + " is slow",
		Description: strings.Join(append(lines, "It answers, so this doesn't count as downtime."), "\n"),
		Status:      "investigating",
		Severity:    "minor",
		StartedAt:   now,
		Link:        "/admin/services/detail?id=" + svcs[0].ID.String(),
	}
	if len(svcs) > 1 {
		alert.Title = fmt.Sprintf("%d services are slow", len(svcs))
		alert.Description = strings.Join(append(lines, "They answer, so this doesn't count as downtime."), "\n")
		alert.Link = "/admin/services"
	}
	return alert
}

func fastAlert(svcs []models.Service, now time.Time) *models.Incident {
	alert := &models.Incident{
		ID:         uuid.New(),
		Title:      svcs[0].Name + " is fast again",
		Status:     "resolved",
		Severity:   "minor",
		StartedAt:  now,
		ResolvedAt: &now,
		Link:       "/admin/services/detail?id=" + svcs[0].ID.String(),
	}
	if len(svcs) == 1 {
		slowFor := now.Sub(*svcs[0].SlowWarnedAt) + slowPatience
		alert.Description = "It was slow for about " + notifier.HumanDuration(slowFor) + "."
		return alert
	}
	names := make([]string, 0, len(svcs))
	for i, svc := range svcs {
		if i == maxListed {
			names = append(names, fmt.Sprintf("and %d more", len(svcs)-i))
			break
		}
		names = append(names, svc.Name)
	}
	alert.Title = fmt.Sprintf("%d services are fast again", len(svcs))
	alert.Description = strings.Join(names, ", ")
	alert.Link = "/admin/services"
	return alert
}

// humanMs writes a response time: 850 ms, 2.4 s
func humanMs(ms int) string {
	if ms < 1000 {
		return fmt.Sprintf("%d ms", ms)
	}
	return strings.TrimSuffix(fmt.Sprintf("%.1f", float64(ms)/1000), ".0") + " s"
}
