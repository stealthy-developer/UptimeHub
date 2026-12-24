package visitors

import (
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/stealthy-developer/UptimeHub/master/internal/models"
	"github.com/stealthy-developer/UptimeHub/master/internal/services"
)

// incidentNews is what happened to an incident since the last email
type incidentNews struct {
	incident models.Incident
	updates  []models.IncidentUpdate // oldest first
}

// blip is an outage that came and went before anybody was told, unless
// somebody has written more about it
func (n incidentNews) blip() bool {
	return !n.incident.IsManual && n.incident.Status == "resolved" && len(n.updates) <= 2 &&
		n.updates[0].CreatedAt.Sub(n.incident.StartedAt).Abs() < time.Minute
}

// collect writes an email with everything new, when it is time for one
func (s *Service) collect(now time.Time) error {
	var updates []models.IncidentUpdate
	if err := s.db.Where("mailed_at IS NULL").Order("created_at").Limit(1000).Find(&updates).Error; err != nil {
		return err
	}
	var windows []models.MaintenanceWindow
	if err := s.db.Where("mailed_at IS NULL").Order("scheduled_start").Limit(100).Find(&windows).Error; err != nil {
		return err
	}
	if len(updates) == 0 && len(windows) == 0 {
		return nil
	}

	news, manual, err := s.incidentNews(updates, now)
	if err != nil {
		return err
	}
	planned, err := s.publicWindows(windows, now)
	if err != nil {
		return err
	}
	if len(news) > 0 || len(planned) > 0 {
		if due, err := s.due(news, planned, manual, now); err != nil || !due {
			return err
		}
	}
	told := news[:0:0]
	for _, n := range news {
		if !n.blip() {
			told = append(told, n)
		}
	}

	var readers int64
	if len(told) > 0 || len(planned) > 0 {
		if err := s.db.Model(&models.Subscriber{}).Where("confirmed_at IS NOT NULL").Count(&readers).Error; err != nil {
			return err
		}
	}
	name := s.siteName() // not in the transaction: a data file has one connection
	return s.db.Transaction(func(tx *gorm.DB) error {
		if readers > 0 {
			// Databases keep microseconds, and this is compared later
			m := models.VisitorMail{CreatedAt: now.UTC().Truncate(time.Microsecond)}
			m.Subject, m.Body = compose(name, told, planned)
			if err := tx.Create(&m).Error; err != nil {
				return err
			}
		}
		ids := make([]uuid.UUID, 0, len(updates))
		for _, u := range updates {
			ids = append(ids, u.ID)
		}
		if len(ids) > 0 {
			if err := tx.Model(&models.IncidentUpdate{}).Where("id IN ?", ids).Update("mailed_at", now).Error; err != nil {
				return err
			}
		}
		ids = ids[:0]
		for _, w := range windows {
			ids = append(ids, w.ID)
		}
		if len(ids) == 0 {
			return nil
		}
		return tx.Model(&models.MaintenanceWindow{}).Where("id IN ?", ids).Update("mailed_at", now).Error
	})
}

// incidentNews groups updates by their incident and leaves out what visitors
// don't see on the status page, and what is too old. manual is true when a
// person wrote some of it.
func (s *Service) incidentNews(updates []models.IncidentUpdate, now time.Time) (news []incidentNews, manual bool, err error) {
	var ids []uuid.UUID
	at := map[uuid.UUID]int{}
	for _, u := range updates {
		if now.Sub(u.CreatedAt) > stale {
			continue
		}
		if _, ok := at[u.IncidentID]; !ok {
			at[u.IncidentID] = len(ids)
			ids = append(ids, u.IncidentID)
		}
	}
	if len(ids) == 0 {
		return nil, false, nil
	}
	var incidents []models.Incident
	if err := s.db.Preload("Service").Where("id IN ?", ids).Find(&incidents).Error; err != nil {
		return nil, false, err
	}
	all := make([]incidentNews, len(ids))
	for _, i := range incidents {
		// A deleted service isn't loaded, so its incidents are left out too
		if i.ServiceID == nil || (i.Service != nil && i.Service.IsPublic) {
			all[at[i.ID]].incident = i
		}
	}
	for _, u := range updates {
		if n, ok := at[u.IncidentID]; ok && now.Sub(u.CreatedAt) <= stale {
			all[n].updates = append(all[n].updates, u)
		}
	}
	for _, n := range all {
		if n.incident.ID != uuid.Nil {
			news = append(news, n)
			manual = manual || n.incident.IsManual
		}
	}
	return news, manual, nil
}

// publicWindows leaves out maintenance that is over, and that of private
// services
func (s *Service) publicWindows(windows []models.MaintenanceWindow, now time.Time) ([]models.MaintenanceWindow, error) {
	var out []models.MaintenanceWindow
	for _, w := range windows {
		if !w.ScheduledEnd.After(now) {
			continue
		}
		if len(w.ServiceIDs) > 0 {
			var public int64
			if err := s.db.Model(&models.Service{}).Where("id IN ? AND is_public = true", []uuid.UUID(w.ServiceIDs)).Count(&public).Error; err != nil {
				return nil, err
			}
			if public == 0 {
				continue
			}
		}
		out = append(out, w)
	}
	return out, nil
}

// due reports whether the news is old enough and the last email long enough
// ago
func (s *Service) due(news []incidentNews, planned []models.MaintenanceWindow, manual bool, now time.Time) (bool, error) {
	oldest := now
	for _, n := range news {
		if at := n.updates[0].CreatedAt; at.Before(oldest) {
			oldest = at
		}
	}
	for _, w := range planned {
		// A window that was moved keeps its first time, and goes out at once
		if w.CreatedAt.Before(oldest) {
			oldest = w.CreatedAt
		}
	}
	if now.Sub(oldest) < settle {
		return false, nil
	}
	var sent []models.VisitorMail
	if err := s.db.Select("created_at").Where("created_at > ?", now.Add(-24*time.Hour)).Order("created_at DESC").Find(&sent).Error; err != nil {
		return false, err
	}
	if len(sent) == 0 {
		return true, nil
	}
	wait := gap
	if len(sent) >= busyMails && !manual && len(planned) == 0 {
		wait = busyGap
	}
	return now.Sub(sent[0].CreatedAt) >= wait, nil
}

// compose writes the email about these incidents and planned maintenance
func compose(site string, news []incidentNews, planned []models.MaintenanceWindow) (subject, body string) {
	open, resolved := 0, 0
	var parts []string
	for _, n := range news {
		if n.incident.Status == "resolved" {
			resolved++
		} else {
			open++
		}
		parts = append(parts, incidentText(n))
	}
	for _, w := range planned {
		text := fmt.Sprintf("Planned maintenance: %s\nFrom %s to %s", w.Title, clock(w.ScheduledStart), clock(w.ScheduledEnd))
		if again := map[string]string{services.Daily: "every day", services.Weekly: "every week", services.Monthly: "every month"}[w.Repeats]; again != "" {
			text += ", and from then on " + again + " at the same time. You won't get an email about each of them."
		}
		if d := strings.TrimSpace(w.Description); d != "" {
			text += "\n\n" + d
		}
		parts = append(parts, text)
	}

	switch {
	case len(news) == 1 && len(planned) == 0:
		subject = title(news[0].incident)
	case len(news) == 0 && len(planned) == 1:
		subject = "Planned maintenance: " + planned[0].Title
	case len(news) == 0:
		subject = fmt.Sprintf("%d times of planned maintenance", len(planned))
	case resolved == 0:
		subject = count(open, "open incident")
	case open == 0:
		subject = fmt.Sprintf("%d incidents are resolved", resolved)
	default:
		subject = fmt.Sprintf("%s, %d resolved", count(open, "open incident"), resolved)
	}
	if len(news) == 1 && len(planned) > 0 {
		subject = title(news[0].incident) + ", and planned maintenance"
	}
	return "[" + site + "] " + subject, strings.Join(parts, "\n\n────────\n\n")
}

func count(n int, what string) string {
	if n != 1 {
		what += "s"
	}
	return fmt.Sprintf("%d %s", n, what)
}

func title(i models.Incident) string {
	if i.Status == "resolved" {
		return "Resolved: " + i.Title
	}
	return i.Title
}

func incidentText(n incidentNews) string {
	lines := []string{title(n.incident), "Began " + clock(n.incident.StartedAt)}
	if n.incident.ResolvedAt != nil {
		lines = append(lines, "Resolved "+clock(*n.incident.ResolvedAt))
	}
	lines = append(lines, "")
	for _, u := range n.updates {
		lines = append(lines, fmt.Sprintf("%s, %s: %s", u.CreatedAt.UTC().Format("15:04 UTC"), u.Status, strings.TrimSpace(u.Message)))
	}
	return strings.Join(lines, "\n")
}

func clock(t time.Time) string { return t.UTC().Format("2 Jan 2006 15:04 UTC") }
