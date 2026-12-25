package services

import (
	"context"
	"fmt"
	"log"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

// certSteps are the days before a certificate runs out at which people are
// warned again, after the first warning
var certSteps = []int{7, 3, 1}

// CertificateWarnings tells people about TLS certificates that run out soon.
// Certificates usually renew themselves, so one that is still old this late
// means the renewal is broken.
type CertificateWarnings struct {
	db     *gorm.DB
	alerts alertSender
	days   int
}

// NewCertificateWarnings warns from the given number of days before a
// certificate runs out; 0 never warns
func NewCertificateWarnings(db *gorm.DB, alerts alertSender, days int) *CertificateWarnings {
	return &CertificateWarnings{db: db, alerts: alerts, days: days}
}

// Start looks at the certificates every hour until ctx is cancelled
func (w *CertificateWarnings) Start(ctx context.Context) {
	if w.days <= 0 {
		return
	}
	go func() {
		wait := time.Minute // until the first checks are in
		for {
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
			if err := w.warn(time.Now()); err != nil {
				log.Printf("⚠️  Looking at certificates failed: %v", err)
			}
			wait = time.Hour
		}
	}()
}

// step returns the warning that is due with this much time left
func (w *CertificateWarnings) step(left time.Duration) int {
	return warningStep(w.days, certSteps, left)
}

// warningStep returns the warning that is due with this much time left: the
// number of days it belongs to, or 0 when it is too early
func warningStep(first int, again []int, left time.Duration) int {
	due := 0
	for _, days := range append([]int{first}, again...) {
		if days <= first && left <= time.Duration(days)*24*time.Hour && (due == 0 || days < due) {
			due = days
		}
	}
	return due
}

func (w *CertificateWarnings) warn(now time.Time) error {
	var svcs []models.Service
	if err := w.db.Where("cert_expires_at > ? AND cert_expires_at <= ? AND url LIKE 'https://%' AND agent_id IS NOT NULL",
		now, now.AddDate(0, 0, w.days)).Order("cert_expires_at").Find(&svcs).Error; err != nil {
		return err
	}
	var due []models.Service
	for _, svc := range svcs {
		step := w.step(svc.CertExpiresAt.Sub(now))
		if step == 0 || (svc.CertWarned != 0 && svc.CertWarned <= step) {
			continue
		}
		// Noted first: better one warning lost than one every hour
		if err := w.db.Model(&models.Service{}).Where("id = ?", svc.ID).UpdateColumn("cert_warned", step).Error; err != nil {
			return err
		}
		due = append(due, svc)
	}
	if len(due) > 0 {
		log.Printf("🔐 %d TLS certificates run out soon", len(due))
		w.alerts.NotifyAbout(due, func(svcs []models.Service) *models.Incident { return certificateAlert(svcs, now) })
	}
	return nil
}

// certificateAlert is one alert for all certificates that are due
func certificateAlert(svcs []models.Service, now time.Time) *models.Incident {
	sort.SliceStable(svcs, func(i, j int) bool { return svcs[i].CertExpiresAt.Before(*svcs[j].CertExpiresAt) })
	first := svcs[0]
	alert := &models.Incident{
		ID:        uuid.New(),
		Title:     fmt.Sprintf("The TLS certificate of %s runs out %s", first.Name, daysLeft(*first.CertExpiresAt, now)),
		Status:    "investigating",
		Severity:  "minor",
		StartedAt: now,
		Link:      "/admin/services/detail?id=" + first.ID.String(),
	}
	if first.CertExpiresAt.Sub(now) <= 3*24*time.Hour {
		alert.Severity = "major"
	}
	lines := []string{"Browsers and apps refuse the service after that. If the certificate should renew itself, that isn't working."}
	if len(svcs) > 1 {
		alert.Title = fmt.Sprintf("%d TLS certificates run out soon, the first one %s", len(svcs), daysLeft(*first.CertExpiresAt, now))
		alert.Link = "/admin/services"
		for i, svc := range svcs {
			if i == maxListed {
				lines = append(lines, fmt.Sprintf("and %d more", len(svcs)-i))
				break
			}
			lines = append(lines, "• "+svc.Name+": "+daysLeft(*svc.CertExpiresAt, now))
		}
	} else {
		lines = append(lines, "Valid until: "+first.CertExpiresAt.UTC().Format("Jan 2, 2006, 15:04 MST"))
	}
	alert.Description = strings.Join(lines, "\n")
	return alert
}

func daysLeft(expires, now time.Time) string {
	switch days := int(expires.Sub(now).Hours() / 24); days {
	case 0:
		return "in less than a day"
	case 1:
		return "in 1 day"
	default:
		return fmt.Sprintf("in %d days", days)
	}
}
