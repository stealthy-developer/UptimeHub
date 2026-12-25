package services

import (
	"context"
	"errors"
	"fmt"
	"log"
	"maps"
	"net"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/stealthy-developer/UptimeHub/checks/checker"
	"github.com/stealthy-developer/UptimeHub/master/internal/domains"
	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

// domainSteps are the days before a domain runs out at which people are warned
// again, after the first warning. Fewer than for certificates, because many
// domains renew themselves shortly before.
var domainSteps = []int{7, 1}

const (
	// When a registry is asked again: after an answer, after it said that it
	// doesn't tell, and after it could not be asked
	domainLook    = 24 * time.Hour
	domainNotTold = 7 * 24 * time.Hour
	domainRetry   = 3 * time.Hour

	// domainRanOut is models.Domain.Warned once people know that it ran out
	domainRanOut = -1
)

// DomainWarnings tells people about domain names that run out soon. The
// website, the email and everything else under a name stop when it isn't
// renewed, and somebody else can take it.
type DomainWarnings struct {
	db     *gorm.DB
	alerts alertSender
	days   int
	expiry func(ctx context.Context, domain string) (time.Time, error)
	pause  time.Duration // between two questions
}

// NewDomainWarnings warns from the given number of days before a domain runs
// out; 0 never warns, and then no registry is asked
func NewDomainWarnings(db *gorm.DB, alerts alertSender, days int) *DomainWarnings {
	return &DomainWarnings{db: db, alerts: alerts, days: days, expiry: domains.NewRegistries().Expiry, pause: 2 * time.Second}
}

// Start looks every 10 minutes for domains that are due until ctx is
// cancelled. Each one is asked for once a day.
func (w *DomainWarnings) Start(ctx context.Context) {
	if w.days <= 0 {
		return
	}
	go func() {
		wait := time.Minute
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
			if err := w.look(ctx, time.Now()); err != nil && ctx.Err() == nil {
				log.Printf("⚠️  Looking at domain names failed: %v", err)
			}
			wait = 10 * time.Minute
		}
	}()
}

// DomainOf returns the registered domain that a service is reached at, or ""
func DomainOf(svc models.Service) string {
	host := ""
	switch svc.Type {
	case "tcp":
		host, _, _ = net.SplitHostPort(svc.URL)
	case checker.DNS, checker.Ping:
		host = svc.URL
	case "http", "":
		if u, err := url.Parse(svc.URL); err == nil {
			host = u.Hostname()
		}
	}
	return domains.Registered(host)
}

type dueDomain struct {
	models.Domain
	usedBy []models.Service
}

func (w *DomainWarnings) look(ctx context.Context, now time.Time) error {
	var svcs []models.Service
	if err := w.db.Select("id", "name", "group_name", "type", "url").Where("agent_id IS NOT NULL").Order("name").Find(&svcs).Error; err != nil {
		return err
	}
	usedBy := map[string][]models.Service{}
	for _, svc := range svcs {
		if name := DomainOf(svc); name != "" {
			usedBy[name] = append(usedBy[name], svc)
		}
	}

	var rows []models.Domain
	if err := w.db.Find(&rows).Error; err != nil {
		return err
	}
	known := map[string]models.Domain{}
	for _, row := range rows {
		if usedBy[row.Name] == nil {
			if err := w.db.Delete(&models.Domain{}, "name = ?", row.Name).Error; err != nil {
				return err
			}
			continue
		}
		known[row.Name] = row
	}

	var due []dueDomain
	asked := false
	for _, name := range slices.Sorted(maps.Keys(usedBy)) {
		row, ok := known[name]
		if ok && row.NextLook.After(now) {
			continue
		}
		if asked {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(w.pause):
			}
		}
		asked = true
		row.Name = name
		expires, err := w.expiry(ctx, name)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if errors.Is(err, domains.ErrNoList) {
			// Most likely there is no internet, now or ever: the others can wait
			log.Printf("⚠️  Asking when domain names run out failed, trying again later: %v", err)
			break
		}
		warn := w.learn(&row, expires, err, now)
		// Noted first: better one warning lost than one every day
		if err := w.db.Clauses(clause.OnConflict{UpdateAll: true}).Create(&row).Error; err != nil {
			return err
		}
		if warn {
			due = append(due, dueDomain{row, usedBy[name]})
		}
	}
	if len(due) > 0 {
		log.Printf("🌐 %d domain names run out soon", len(due))
		var all []models.Service
		for _, d := range due {
			all = append(all, d.usedBy...)
		}
		w.alerts.NotifyAbout(all, func(svcs []models.Service) *models.Incident { return domainAlert(domainsOf(svcs, due), now) })
	}
	return nil
}

// domainsOf returns the domains that these services use, without the others
// that use them too
func domainsOf(svcs []models.Service, due []dueDomain) []dueDomain {
	var out []dueDomain
	for _, d := range due {
		var users []models.Service
		for _, user := range d.usedBy {
			if slices.ContainsFunc(svcs, func(svc models.Service) bool { return svc.ID == user.ID }) {
				users = append(users, user)
			}
		}
		if len(users) > 0 {
			out = append(out, dueDomain{d.Domain, users})
		}
	}
	return out
}

// learn puts what the registry said into a row, and reports whether people
// have to be warned now
func (w *DomainWarnings) learn(row *models.Domain, expires time.Time, err error, now time.Time) bool {
	row.LookedAt = &now
	switch {
	case errors.Is(err, domains.ErrNotTold):
		row.ExpiresAt, row.Problem, row.NextLook, row.Warned = nil, err.Error(), now.Add(domainNotTold), 0
		return false
	case err != nil:
		// What it said before still counts, but nobody is warned about it: the
		// domain may have been renewed since
		row.Problem, row.NextLook = err.Error(), now.Add(domainRetry)
		return false
	}
	if row.ExpiresAt == nil || expires.Sub(*row.ExpiresAt) > 24*time.Hour {
		row.Warned = 0
	}
	row.ExpiresAt, row.Problem, row.NextLook = &expires, "", now.Add(domainLook)

	left := expires.Sub(now)
	step := domainRanOut
	if left > 0 {
		if step = warningStep(w.days, domainSteps, left); step == 0 {
			return false
		}
	}
	if row.Warned != 0 && row.Warned <= step {
		return false
	}
	row.Warned = step
	return true
}

// domainAlert is one alert for all domains that are due
func domainAlert(due []dueDomain, now time.Time) *models.Incident {
	slices.SortStableFunc(due, func(a, b dueDomain) int { return a.ExpiresAt.Compare(*b.ExpiresAt) })
	first := due[0]
	alert := &models.Incident{
		ID:        uuid.New(),
		Title:     "The domain " + first.Name + " " + runsOut(*first.ExpiresAt, now),
		Status:    "investigating",
		Severity:  "minor",
		StartedAt: now,
		Link:      "/admin/services",
	}
	if first.ExpiresAt.Sub(now) <= 7*24*time.Hour {
		alert.Severity = "major"
	}
	lines := []string{"Without it, the website and the email under this name stop. If it renews by itself, there is nothing to do. Otherwise renew it where it is registered."}
	if len(due) > 1 {
		alert.Title = fmt.Sprintf("%d domains run out soon, the first one is %s", len(due), first.Name)
		lines[0] = strings.Replace(lines[0], "Without it, the website and the email under this name stop. If it renews by itself", "Without them, the websites and the email under these names stop. If they renew by themselves", 1)
		lines[0] = strings.Replace(lines[0], "renew it where it is registered", "renew them where they are registered", 1)
		for i, d := range due {
			if i == maxListed {
				lines = append(lines, fmt.Sprintf("and %d more", len(due)-i))
				break
			}
			lines = append(lines, "• "+d.Name+" "+runsOut(*d.ExpiresAt, now))
		}
	} else {
		lines = append(lines, "Registered until: "+first.ExpiresAt.UTC().Format("Jan 2, 2006"), "Used by: "+listed(first.usedBy))
	}
	alert.Description = strings.Join(lines, "\n")
	return alert
}

func runsOut(expires, now time.Time) string {
	if !expires.After(now) {
		return "ran out on " + expires.UTC().Format("Jan 2, 2006")
	}
	return "runs out " + daysLeft(expires, now)
}

func listed(svcs []models.Service) string {
	names := make([]string, 0, len(svcs))
	for _, svc := range svcs {
		names = append(names, svc.Name)
	}
	if len(names) > maxListed {
		return strings.Join(names[:maxListed], ", ") + fmt.Sprintf(" and %d more", len(names)-maxListed)
	}
	return strings.Join(names, ", ")
}
