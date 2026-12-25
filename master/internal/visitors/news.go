package visitors

import (
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/stealthy-developer/UptimeHub/master/internal/languages"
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
	// Not in the transaction: a data file has one connection
	name := s.siteName()
	needed, err := s.languagesNeeded()
	if err != nil {
		return err
	}
	return s.db.Transaction(func(tx *gorm.DB) error {
		if readers > 0 {
			// Databases keep microseconds, and this is compared later
			m := models.VisitorMail{CreatedAt: now.UTC().Truncate(time.Microsecond)}
			m.Subject, m.Body = compose(speak(languages.English), name, told, planned)
			m.Subjects, m.Bodies = models.StringMap{}, models.StringMap{}
			for _, code := range needed {
				m.Subjects[code], m.Bodies[code] = compose(speak(code), name, told, planned)
			}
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

// languagesNeeded returns those besides English that somebody gets the emails in
func (s *Service) languagesNeeded() ([]string, error) {
	fixed := s.site().Language
	if fixed != "" {
		return others([]string{fixed}), nil
	}
	var codes []string
	err := s.db.Model(&models.Subscriber{}).Where("confirmed_at IS NOT NULL").Distinct().Pluck("language", &codes).Error
	return others(codes), err
}

func others(codes []string) []string {
	return slices.DeleteFunc(codes, func(code string) bool { return code == languages.English || !languages.Known(code) })
}

// speech writes an email in one language
type speech struct {
	languages.Texts
	code string
}

func speak(code string) speech { return speech{languages.For(code), code} }

// say fills in a text of the email. In Arabic and Urdu, names and times are
// kept apart from the text around them, or mail programs mix up their order.
func (s speech) say(key string, values ...string) string {
	if languages.RightToLeft(s.code) {
		values = slices.Clone(values)
		for i := 1; i < len(values); i += 2 {
			values[i] = "\u2068" + values[i] + "\u2069"
		}
	}
	return s.Fill(key, values...)
}

// own is a text about an incident: what UptimeHub wrote by itself is in the
// reader's language, and what people wrote stays as it is
func (s speech) own(text string) string {
	if key, service, ok := languages.Auto(text); ok {
		return s.say(key, "name", service)
	}
	return text
}

// clock writes a time. The month has a name in English only.
func (s speech) clock(t time.Time) string {
	if s.code == languages.English {
		return t.UTC().Format("2 Jan 2006 15:04 UTC")
	}
	return t.UTC().Format("2006-01-02 15:04 UTC")
}

// compose writes the email about these incidents and planned maintenance
func compose(s speech, site string, news []incidentNews, planned []models.MaintenanceWindow) (subject, body string) {
	open, over := 0, 0
	var parts []string
	for _, n := range news {
		if n.incident.Status == "resolved" {
			over++
		} else {
			open++
		}
		parts = append(parts, s.incident(n))
	}
	for _, w := range planned {
		text := s.say("mailPlanned", "title", w.Title) + "\n" + s.say("mailFromTo", "from", s.clock(w.ScheduledStart), "to", s.clock(w.ScheduledEnd))
		if every := map[string]string{services.Daily: "daily", services.Weekly: "weekly", services.Monthly: "monthly"}[w.Repeats]; every != "" {
			text += "\n" + s.Fill("mailRepeats", "every", s.Texts[every])
		}
		if d := strings.TrimSpace(w.Description); d != "" {
			text += "\n\n" + d
		}
		parts = append(parts, text)
	}

	switch {
	case len(news) == 0 && len(planned) == 1:
		subject = s.Fill("mailPlanned", "title", planned[0].Title)
	case len(news) == 0:
		subject = s.Fill("mailPlanned", "title", strconv.Itoa(len(planned)))
	case len(news) == 1:
		subject = s.subject(news[0].incident)
		if len(planned) > 0 {
			subject = s.Fill("mailAndPlanned", "title", subject)
		}
	case over == 0:
		subject = s.Fill("mailOpen", "count", strconv.Itoa(open))
	case open == 0:
		subject = s.Fill("mailOver", "count", strconv.Itoa(over))
	default:
		subject = s.Fill("mailBoth", "open", strconv.Itoa(open), "over", strconv.Itoa(over))
	}
	return "[" + site + "] " + subject, strings.Join(parts, "\n\n────────\n\n")
}

// subject is the title of an incident without the signs that keep names apart,
// which some mail programs show in a subject
func (s speech) subject(i models.Incident) string {
	return strings.NewReplacer("\u2068", "", "\u2069", "").Replace(s.title(i))
}

func (s speech) title(i models.Incident) string {
	if i.Status == "resolved" {
		return s.say("mailResolved", "title", s.own(i.Title))
	}
	return s.own(i.Title)
}

func (s speech) incident(n incidentNews) string {
	lines := []string{s.title(n.incident), s.say("mailBegan", "time", s.clock(n.incident.StartedAt))}
	if n.incident.ResolvedAt != nil {
		lines = append(lines, s.say("mailEnded", "time", s.clock(*n.incident.ResolvedAt)))
	}
	lines = append(lines, "")
	for _, u := range n.updates {
		status := u.Status
		if key, ok := map[string]string{"investigating": "statusInvestigating", "identified": "statusIdentified", "monitoring": "statusMonitoring", "resolved": "statusResolved"}[u.Status]; ok {
			status = s.Texts[key]
		}
		lines = append(lines, s.say("mailUpdate", "time", u.CreatedAt.UTC().Format("15:04 UTC"), "status", status, "message", s.own(strings.TrimSpace(u.Message))))
	}
	return strings.Join(lines, "\n")
}
