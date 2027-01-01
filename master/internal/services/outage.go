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
	"github.com/stealthy-developer/UptimeHub/master/internal/notifier"
)

const (
	// outageReach is how long after the last service of an outage failed
	// another one still belongs to it
	outageReach = 10 * time.Minute
	// alertWait is the longest an alert waits for services that have begun
	// to fail too. With none of those it goes out at once.
	alertWait = 45 * time.Second
	// recoveryWait is how long the first services that are back wait for the
	// rest of their outage
	recoveryWait = 2 * time.Minute
	// alertGap keeps the alert that a service is back behind the one that it
	// was down
	alertGap = 5 * time.Second
	// alertPoll is how often a waiting alert looks whether it can go out
	alertPoll = 3 * time.Second
	// maxListed is how many services one alert names
	maxListed = 15
)

// alertSender is a notifier.Service. What is sent is written for each channel,
// about those of the services that it hears about.
type alertSender interface {
	// Notify with a nil alert only tells programs, which get every incident
	Notify(svcs []models.Service, write func([]models.Service) (alert *models.Incident, about []*models.Incident))
	NotifyAbout(svcs []models.Service, write func([]models.Service) *models.Incident)
}

// OutageAlerts tells people about outages. Services of one agent that fail
// together are one outage and get one alert, and one more when they are back.
//
// What still has to be told is read from the incidents, so it isn't lost when
// the master restarts.
type OutageAlerts struct {
	db    *gorm.DB
	send  alertSender
	group bool
	wake  chan struct{}
	// look notices changes that happened a moment ago; it may be nil
	look func(context.Context) error
}

// NewOutageAlerts creates an OutageAlerts. Without group every service gets
// alerts of its own.
func NewOutageAlerts(db *gorm.DB, send alertSender, group bool) *OutageAlerts {
	return &OutageAlerts{db: db, send: send, group: group, wake: make(chan struct{}, 1)}
}

// LookFirst sets what notices changes that happened a moment ago, so that an
// alert can name them. Call it before Start.
func (o *OutageAlerts) LookFirst(look func(context.Context) error) { o.look = look }

// Start sends alerts until ctx is cancelled
func (o *OutageAlerts) Start(ctx context.Context) {
	go func() {
		for {
			wait, err := o.process(ctx, time.Now())
			if err != nil && ctx.Err() == nil {
				log.Printf("⚠️  Sending alerts failed, trying again: %v", err)
				wait = alertPoll
			}
			var timer <-chan time.Time
			if wait > 0 {
				timer = time.After(wait)
			}
			select {
			case <-ctx.Done():
				return
			case <-o.wake:
			case <-timer:
			}
		}
	}()
}

// Wake makes it look for something to tell. It never blocks.
func (o *OutageAlerts) Wake() {
	select {
	case o.wake <- struct{}{}:
	default:
	}
}

// outageFor returns the outage that a service which just failed belongs to:
// the one its agent sees already, or a new one
func (o *OutageAlerts) outageFor(tx *gorm.DB, service *models.Service, now time.Time) (uuid.UUID, error) {
	if !o.group || service.AgentID == nil {
		return uuid.New(), nil
	}
	var current []models.Incident
	if err := tx.Joins("JOIN services ON services.id = incidents.service_id").
		Where("services.agent_id = ? AND incidents.is_manual = false AND incidents.outage_id IS NOT NULL", *service.AgentID).
		Where("incidents.resolved_at IS NULL AND incidents.started_at > ?", now.Add(-outageReach)).
		Order("incidents.started_at DESC").Limit(1).Find(&current).Error; err != nil {
		return uuid.Nil, err
	}
	if len(current) > 0 {
		return *current[0].OutageID, nil
	}
	return uuid.New(), nil
}

// process sends what is due and returns when to look again, 0 for not before
// something happens
func (o *OutageAlerts) process(ctx context.Context, now time.Time) (time.Duration, error) {
	next := time.Duration(0)
	lookAgain := func(d time.Duration) {
		if next == 0 || d < next {
			next = d
		}
	}

	down, err := o.waiting("alerted_at IS NULL")
	if err == nil && len(down) > 0 && o.look != nil {
		if err := o.look(ctx); err != nil {
			log.Printf("⚠️  Looking for what changed failed: %v", err)
		}
		down, err = o.waiting("alerted_at IS NULL")
	}
	if err != nil {
		return 0, err
	}
	for _, incidents := range down {
		hold, err := o.othersFailing(incidents, now)
		if err != nil {
			return 0, err
		}
		if hold {
			lookAgain(alertPoll)
			continue
		}
		if err := o.tellDown(incidents, now); err != nil {
			return 0, err
		}
	}

	back, err := o.waiting("alerted_at IS NOT NULL AND resolved_at IS NOT NULL AND recovery_alerted_at IS NULL")
	if err != nil {
		return 0, err
	}
	for _, incidents := range back {
		all, err := o.outage(*incidents[0].OutageID)
		if err != nil {
			return 0, err
		}
		all = newest(all)
		still := unresolved(all)
		since, told := *incidents[0].ResolvedAt, *incidents[0].AlertedAt
		for _, i := range incidents {
			if i.ResolvedAt.Before(since) {
				since = *i.ResolvedAt
			}
			if i.AlertedAt.After(told) {
				told = *i.AlertedAt
			}
		}
		if left := alertGap - now.Sub(told); left > 0 {
			lookAgain(left)
			continue
		}
		if left := recoveryWait - now.Sub(since); len(still) > 0 && left > 0 {
			lookAgain(left)
			continue
		}
		if err := o.tellBack(incidents, all, still, now); err != nil {
			return 0, err
		}
	}
	return next, nil
}

// waiting returns the incidents that match where, by outage, oldest first
func (o *OutageAlerts) waiting(where string) ([][]*models.Incident, error) {
	rows, err := o.incidents(o.db.Where(where))
	if err != nil {
		return nil, err
	}
	var out [][]*models.Incident
	position := map[uuid.UUID]int{}
	for _, i := range rows {
		at, ok := position[*i.OutageID]
		if !ok {
			at = len(out)
			position[*i.OutageID] = at
			out = append(out, nil)
		}
		out[at] = append(out[at], i)
	}
	return out, nil
}

func (o *OutageAlerts) outage(id uuid.UUID) ([]*models.Incident, error) {
	return o.incidents(o.db.Where("outage_id = ?", id))
}

func (o *OutageAlerts) incidents(query *gorm.DB) ([]*models.Incident, error) {
	var rows []models.Incident
	if err := query.Where("is_manual = false AND outage_id IS NOT NULL AND service_id IS NOT NULL").
		Preload("Service", func(db *gorm.DB) *gorm.DB { return db.Unscoped() }).
		Order("started_at").Find(&rows).Error; err != nil {
		return nil, err
	}
	if err := AttachChanges(o.db, rows); err != nil {
		return nil, err
	}
	out := make([]*models.Incident, 0, len(rows))
	for n := range rows {
		if rows[n].Service != nil {
			out = append(out, &rows[n])
		}
	}
	return out, nil
}

// newest leaves out incidents of services that failed again later in the same
// outage
func newest(incidents []*models.Incident) []*models.Incident {
	last := map[uuid.UUID]uuid.UUID{}
	for _, i := range incidents { // oldest first
		last[*i.ServiceID] = i.ID
	}
	var out []*models.Incident
	for _, i := range incidents {
		if last[*i.ServiceID] == i.ID {
			out = append(out, i)
		}
	}
	return out
}

func unresolved(incidents []*models.Incident) []*models.Incident {
	var out []*models.Incident
	for _, i := range incidents {
		if i.ResolvedAt == nil {
			out = append(out, i)
		}
	}
	return out
}

// othersFailing reports whether an alert should wait a moment: other services
// of the same agent have begun to fail and may be part of the same outage
func (o *OutageAlerts) othersFailing(incidents []*models.Incident, now time.Time) (bool, error) {
	agent := incidents[0].Service.AgentID
	if !o.group || agent == nil || now.Sub(incidents[0].StartedAt) >= alertWait {
		return false, nil
	}
	var failing int64
	// Slow ones are degraded too, but they aren't about to go down
	err := o.db.Model(&models.Service{}).Where("agent_id = ? AND status = 'degraded' AND slow_since IS NULL", *agent).Count(&failing).Error
	return failing > 0, err
}

func (o *OutageAlerts) tellDown(incidents []*models.Incident, now time.Time) error {
	all, err := o.outage(*incidents[0].OutageID)
	if err != nil {
		return err
	}
	network, err := o.wholeAgent(incidents[0].Service.AgentID, newest(all))
	if err != nil {
		return err
	}
	if err := o.mark(incidents, "alerted_at", now); err != nil {
		return err
	}
	o.send.Notify(servicesOf(all), func(svcs []models.Service) (*models.Incident, []*models.Incident) {
		return downNews(about(incidents, svcs), about(all, svcs), network)
	})
	return nil
}

// downNews writes what there is to tell about these incidents, in an outage
// with all of them. network is what to say when the agent's own network may be
// the problem.
func downNews(incidents, all []*models.Incident, network string) (*models.Incident, []*models.Incident) {
	// People still think that a service is down when it was back for a moment
	// and nobody told them
	thinkDown := map[uuid.UUID]bool{}
	for _, i := range all {
		if i.AlertedAt != nil && i.RecoveryAlertedAt == nil {
			thinkDown[*i.ServiceID] = true
		}
	}
	var news []*models.Incident
	for _, i := range newest(incidents) {
		if !thinkDown[*i.ServiceID] {
			news = append(news, i)
		}
	}
	all = newest(all)
	if len(news) == 0 {
		return nil, incidents
	}
	if len(all) == 1 {
		alert := *news[0]
		alert.Status, alert.ResolvedAt = "investigating", nil
		return &alert, []*models.Incident{&alert}
	}
	alert := downAlert(news, all)
	if network != "" {
		alert.Description += "\n" + network
	}
	for _, i := range all {
		if i.TakenBy != "" && i.ResolvedAt == nil {
			alert.Description += "\n" + i.TakenBy + " is on it."
			break
		}
	}
	return alert, incidents
}

// servicesOf returns the services that failed in an outage
func servicesOf(incidents []*models.Incident) []models.Service {
	var out []models.Service
	for _, i := range newest(incidents) {
		out = append(out, *i.Service)
	}
	return out
}

// about returns the incidents of these services
func about(incidents []*models.Incident, svcs []models.Service) []*models.Incident {
	var out []*models.Incident
	for _, i := range incidents {
		if slices.ContainsFunc(svcs, func(svc models.Service) bool { return svc.ID == *i.ServiceID }) {
			out = append(out, i)
		}
	}
	return out
}

func (o *OutageAlerts) tellBack(incidents, all, still []*models.Incident, now time.Time) error {
	if err := o.mark(incidents, "recovery_alerted_at", now); err != nil {
		return err
	}
	o.send.Notify(servicesOf(all), func(svcs []models.Service) (*models.Incident, []*models.Incident) {
		return backNews(about(incidents, svcs), about(all, svcs), about(still, svcs))
	})
	return nil
}

// backNews writes what there is to tell when these incidents are over, in an
// outage with all of them and some that are still open
func backNews(incidents, all, still []*models.Incident) (*models.Incident, []*models.Incident) {
	// Those that failed again are not back
	latest := map[uuid.UUID]bool{}
	for _, i := range all {
		latest[i.ID] = true
	}
	var news []*models.Incident
	for _, i := range incidents {
		if latest[i.ID] {
			news = append(news, i)
		}
	}
	switch {
	case len(news) == 0:
		return nil, incidents
	case len(all) == 1:
		// The incident goes on saying what was wrong, and people read that it
		// is over
		alert := *news[0]
		alert.Description = autoIncidentUpdate(alert.Service, "resolved")
		return &alert, incidents
	default:
		return backAlert(news, all, still), incidents
	}
}

func (o *OutageAlerts) mark(incidents []*models.Incident, column string, now time.Time) error {
	ids := make([]uuid.UUID, 0, len(incidents))
	for _, i := range incidents {
		ids = append(ids, i.ID)
	}
	return o.db.Model(&models.Incident{}).Where("id IN ?", ids).UpdateColumn(column, now).Error
}

// wholeAgent points out when nothing that an agent checks works any more:
// then its own network is the first place to look
func (o *OutageAlerts) wholeAgent(agentID *uuid.UUID, all []*models.Incident) (string, error) {
	if agentID == nil || len(unresolved(all)) < 3 {
		return "", nil
	}
	var up int64
	// What can't be reached from other places either has another problem
	if err := o.db.Model(&models.Service{}).Where("agent_id = ? AND (status <> 'down' OR also_from <> '{}')", *agentID).Count(&up).Error; err != nil || up > 0 {
		return "", err
	}
	var agent models.Agent
	if err := o.db.Limit(1).Find(&agent, "id = ?", *agentID).Error; err != nil {
		return "", err
	}
	if agent.BuiltIn {
		return "That is everything this server checks, so its own network may be the problem.", nil
	}
	return "That is everything agent " + agent.Name + " checks, so its own network may be the problem.", nil
}

// downAlert is the alert for the services that failed, in an outage with all
// these incidents
func downAlert(failed, all []*models.Incident) *models.Incident {
	title := fmt.Sprintf("%d services are down", len(failed))
	if more := len(all) - len(failed); more > 0 {
		title = fmt.Sprintf("%d more services are down, %d in all", len(failed), len(all))
		if len(failed) == 1 {
			title = fmt.Sprintf("1 more service is down, %d in all", len(all))
		}
	}
	alert := groupAlert(failed[0], title)
	alert.Status = "investigating"

	var lines []string
	if reason := commonReason(failed); reason != "" {
		alert.Cause = reason // the alert says it once for all of them
		lines = append(lines, "Down: "+names(failed))
	} else {
		for n, i := range failed {
			if n == maxListed {
				lines = append(lines, fmt.Sprintf("and %d more", len(failed)-n))
				break
			}
			line := "• " + i.Service.Name
			if i.Cause != "" {
				line += ": " + i.Cause
			}
			lines = append(lines, line)
		}
	}
	lines = append(lines, changeLines(failed)...)
	alert.Description = strings.Join(lines, "\n")
	return alert
}

// backAlert is the alert for the services that are back, of an outage with
// all these incidents and some that are still down
func backAlert(back, all, still []*models.Incident) *models.Incident {
	title := fmt.Sprintf("All %d services are back", len(all))
	if len(all) == 2 {
		title = "Both services are back"
	}
	lines := []string{"Back: " + names(back)}
	if len(still) > 0 {
		title = fmt.Sprintf("%d of %d services are back", len(all)-len(still), len(all))
		lines = append(lines, "Still down: "+names(still))
	}
	alert := groupAlert(all[0], title)
	alert.Status = "resolved"
	end := *back[0].ResolvedAt
	for _, i := range back {
		if i.ResolvedAt.After(end) {
			end = *i.ResolvedAt
		}
	}
	alert.ResolvedAt = &end
	if len(still) == 0 {
		began := all[0].Began()
		for _, i := range all {
			if i.Began().Before(began) {
				began = i.Began()
			}
		}
		lines = append(lines, "The outage took: "+notifier.HumanDuration(end.Sub(began)))
	}
	alert.Description = strings.Join(lines, "\n")
	return alert
}

func groupAlert(first *models.Incident, title string) *models.Incident {
	return &models.Incident{
		ID:        *first.OutageID,
		OutageID:  first.OutageID,
		Title:     title,
		Severity:  "major",
		StartedAt: first.StartedAt,
		Link:      "/admin/incidents",
	}
}

// commonReason returns the cause that all incidents share, or ""
func commonReason(incidents []*models.Incident) string {
	for _, i := range incidents {
		if i.Cause != incidents[0].Cause {
			return ""
		}
	}
	return incidents[0].Cause
}

func names(incidents []*models.Incident) string {
	var out []string
	for n, i := range incidents {
		if n == maxListed {
			out = append(out, fmt.Sprintf("and %d more", len(incidents)-n))
			break
		}
		out = append(out, i.Service.Name)
	}
	return strings.Join(out, ", ")
}

// changeLines lists what happened to the services just before. The same
// change to several of them, such as a new version, is one line.
func changeLines(incidents []*models.Incident) []string {
	const most = 3
	var order []string
	affected := map[string][]string{}
	for _, i := range incidents {
		for _, c := range i.Changes {
			line := notifier.ChangeLine(c, incidents[0].StartedAt)
			if len(affected[line]) == 0 {
				order = append(order, line)
			}
			affected[line] = append(affected[line], i.Service.Name)
		}
	}
	var out []string
	for n, line := range order {
		if n == most {
			break
		}
		who := strings.Join(affected[line], ", ")
		if len(affected[line]) > most {
			who = fmt.Sprintf("%d services", len(affected[line]))
		}
		out = append(out, line+" ("+who+")")
	}
	return out
}
