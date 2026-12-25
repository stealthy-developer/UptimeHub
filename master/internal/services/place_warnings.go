package services

import (
	"context"
	"fmt"
	"log"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

const (
	// placeWait is how long a place can't reach a service that works elsewhere
	// before people hear about it
	placeWait = 5 * time.Minute
	placeLook = 30 * time.Second
)

// PlaceWarnings tells people about services that can't be reached from one
// place and work from the others, and when that is over. It is not an outage:
// no incident, and no downtime.
type PlaceWarnings struct {
	db     *gorm.DB
	alerts alertSender
}

// NewPlaceWarnings creates the warnings; Start sends them
func NewPlaceWarnings(db *gorm.DB, alerts alertSender) *PlaceWarnings {
	return &PlaceWarnings{db: db, alerts: alerts}
}

// Start looks for such places until ctx is cancelled
func (w *PlaceWarnings) Start(ctx context.Context) {
	go func() {
		ticker := time.NewTicker(placeLook)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-ticker.C:
				if err := w.look(now); err != nil {
					log.Printf("⚠️  Looking at the places that services are checked from failed: %v", err)
				}
			}
		}
	}()
}

// placeNews is what there is to tell about one place
type placeNews struct {
	agent models.Agent
	svcs  []models.Service
	rows  []models.ServicePlace // of the services
}

func (w *PlaceWarnings) look(now time.Time) error {
	var rows []models.ServicePlace
	if err := w.db.Where("(is_up = false AND failing_since <= ? AND warned_at IS NULL) OR (is_up = true AND warned_at IS NOT NULL)", now.Add(-placeWait)).
		Find(&rows).Error; err != nil || len(rows) == 0 {
		return err
	}
	var serviceIDs, agentIDs []uuid.UUID
	for _, row := range rows {
		serviceIDs, agentIDs = append(serviceIDs, row.ServiceID), append(agentIDs, row.AgentID)
	}
	var svcs []models.Service
	if err := w.db.Where("id IN ? AND also_from <> '{}'", serviceIDs).Order("name").Find(&svcs).Error; err != nil {
		return err
	}
	agents, err := agentsByID(w.db, agentIDs)
	if err != nil {
		return err
	}

	failing, back := map[uuid.UUID]*placeNews{}, map[uuid.UUID]*placeNews{}
	for _, svc := range svcs {
		for _, row := range rows {
			agent, known := agents[row.AgentID]
			if row.ServiceID != svc.ID || !known || !slices.Contains(placesOf(svc), agent.ID) ||
				agent.Status != AgentStatusActive || now.Sub(row.SeenAt) > placePatience(svc) {
				continue
			}
			list := back
			if !row.IsUp {
				if row.Failures < max(svc.FailureThreshold, 1) || (svc.Status != "up" && svc.Status != "degraded") {
					continue // the outage has an alert of its own
				}
				if quiet, err := InMaintenance(w.db, svc.ID, now); err != nil {
					return err
				} else if quiet {
					continue
				}
				list = failing
			}
			if list[agent.ID] == nil {
				list[agent.ID] = &placeNews{agent: agent}
			}
			list[agent.ID].svcs, list[agent.ID].rows = append(list[agent.ID].svcs, svc), append(list[agent.ID].rows, row)
		}
	}
	for _, news := range byName(failing) {
		if err := w.mark(news, now); err != nil {
			return err
		}
		alert, err := w.failingAlert(news, now)
		if err != nil {
			return err
		}
		w.alerts.NotifyOnce(alert)
	}
	for _, news := range byName(back) {
		if err := w.mark(news, nil); err != nil {
			return err
		}
		w.alerts.NotifyOnce(backFromAlert(news, now))
	}
	return nil
}

func byName(news map[uuid.UUID]*placeNews) []*placeNews {
	out := make([]*placeNews, 0, len(news))
	for _, n := range news {
		out = append(out, n)
	}
	slices.SortFunc(out, func(a, b *placeNews) int { return strings.Compare(a.agent.Name, b.agent.Name) })
	return out
}

// mark notes that people were told, before they are, as SlowWarnings does
func (w *PlaceWarnings) mark(news *placeNews, at interface{}) error {
	ids := make([]uuid.UUID, 0, len(news.svcs))
	for _, svc := range news.svcs {
		ids = append(ids, svc.ID)
	}
	return w.db.Model(&models.ServicePlace{}).Where("agent_id = ? AND service_id IN ?", news.agent.ID, ids).
		UpdateColumn("warned_at", at).Error
}

func (w *PlaceWarnings) failingAlert(news *placeNews, now time.Time) (*models.Incident, error) {
	reason := func(i int) string {
		row := news.rows[i]
		return FailureReason(models.CheckResult{StatusCode: row.StatusCode, ErrorMessage: row.ErrorMessage})
	}
	alert := placeAlert(news, "can't be reached from "+placeName(news.agent), now)
	alert.Status = "investigating"
	if len(news.svcs) == 1 {
		alert.Description = "Reason: " + reason(0) + "\nIt works from other places, so this doesn't count as downtime."
		return alert, nil
	}
	var lines []string
	for i, svc := range news.svcs {
		if i == maxListed {
			lines = append(lines, fmt.Sprintf("and %d more", len(news.svcs)-i))
			break
		}
		lines = append(lines, "• "+svc.Name+": "+reason(i))
	}
	lines = append(lines, "They work from other places, so this doesn't count as downtime.")
	if len(news.svcs) >= 3 {
		var working int64
		if err := w.db.Model(&models.ServicePlace{}).Where("agent_id = ? AND is_up = true", news.agent.ID).Count(&working).Error; err != nil {
			return nil, err
		}
		if working == 0 {
			lines = append(lines, "Nothing that is checked from several places can be reached from there, so its own network may be the problem.")
		}
	}
	alert.Description = strings.Join(lines, "\n")
	return alert, nil
}

func backFromAlert(news *placeNews, now time.Time) *models.Incident {
	alert := placeAlert(news, "can be reached from "+placeName(news.agent)+" again", now)
	alert.Status, alert.ResolvedAt = "resolved", &now
	if len(news.svcs) > 1 {
		names := make([]string, 0, len(news.svcs))
		for i, svc := range news.svcs {
			if i == maxListed {
				names = append(names, fmt.Sprintf("and %d more", len(news.svcs)-i))
				break
			}
			names = append(names, svc.Name)
		}
		alert.Description = strings.Join(names, ", ")
	}
	return alert
}

// placeAlert is about one service or several
func placeAlert(news *placeNews, what string, now time.Time) *models.Incident {
	alert := &models.Incident{
		ID:        uuid.New(),
		Title:     news.svcs[0].Name + " " + what,
		Severity:  "minor",
		StartedAt: now,
		Link:      "/admin/services/detail?id=" + news.svcs[0].ID.String(),
	}
	if len(news.svcs) > 1 {
		alert.Title = fmt.Sprintf("%d services %s", len(news.svcs), what)
		alert.Link = "/admin/services"
	}
	return alert
}
