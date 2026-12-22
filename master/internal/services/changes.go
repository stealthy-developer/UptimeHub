package services

import (
	"fmt"
	"log"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

// Kinds of changes
const (
	ChangeVersion     = "version"
	ChangeRestart     = "restart"
	ChangeCertificate = "certificate"
	ChangeSettings    = "settings"
)

const (
	// changeReach is how long before an outage a change is still mentioned
	changeReach = 30 * time.Minute
	// changeLag is how late a change may be noticed: an outage can be seen
	// before the new version that caused it
	changeLag = 2 * time.Minute
	// restartPause is how long a service has to stay up for its next restart
	// to be a change of its own. A container that keeps restarting would
	// fill the list otherwise.
	restartPause = time.Hour
)

// Release is what runs behind a service. The parts besides Version are only
// compared, never shown.
type Release struct {
	Version string // for people, such as the image: shop/api:1.4
	Content string // changes when Version means something else now
	Setup   string // changes with the settings it runs with
	Started string // changes with every restart
	// At is when the newest of it began; zero when that isn't known
	At time.Time
}

func (r Release) state() string { return strings.Join([]string{r.Content, r.Setup, r.Started}, "|") }

// change says what is different from the release a service had before.
// Nothing is, as far as anybody knows, when there was none.
func (r Release) change(svc models.Service) (kind, summary string) {
	if svc.Version == "" || (svc.Version == r.Version && svc.ReleaseState == r.state()) {
		return "", ""
	}
	if svc.Version != r.Version {
		return ChangeVersion, "New version: " + svc.Version + " → " + r.Version
	}
	old := strings.SplitN(svc.ReleaseState+"||", "|", 4)
	switch {
	case old[0] != r.Content:
		return ChangeVersion, "New build of " + r.Version
	case old[1] != r.Setup:
		return ChangeRestart, "Started again with new settings"
	default:
		return ChangeRestart, "Restarted"
	}
}

// TrackRelease compares what runs behind a service with what ran there
// before, and records the difference
func TrackRelease(db *gorm.DB, svc models.Service, r Release, now time.Time) error {
	if r.Version == "" || (svc.Version == r.Version && svc.ReleaseState == r.state()) {
		return nil
	}
	if kind, summary := r.change(svc); kind != "" {
		at := r.At
		if at.IsZero() || at.After(now) {
			at = now
		}
		if err := RecordChange(db, svc.ID, kind, summary, at); err != nil {
			return err
		}
		log.Printf("🔁 %q: %q", svc.Name, summary) // quoted: agents choose these words
	}
	return db.Model(&models.Service{}).Where("id = ?", svc.ID).
		UpdateColumns(map[string]interface{}{"version": r.Version, "release_state": r.state()}).Error
}

// RecordChange stores a change. The same one again within an hour only
// raises its count.
func RecordChange(db *gorm.DB, serviceID uuid.UUID, kind, summary string, at time.Time) error {
	var last models.Change
	if err := db.Where("service_id = ? AND kind = ? AND summary = ? AND happened_at > ?", serviceID, kind, summary, at.Add(-restartPause)).
		Order("happened_at DESC").Limit(1).Find(&last).Error; err != nil {
		return err
	}
	if last.ID != uuid.Nil {
		if !at.After(last.HappenedAt) {
			return nil
		}
		return db.Model(&last).Updates(map[string]interface{}{"times": last.Times + 1, "happened_at": at}).Error
	}
	return db.Create(&models.Change{ServiceID: serviceID, Kind: kind, Summary: summary, Times: 1, HappenedAt: at}).Error
}

// AttachChanges fills in what happened to the services of incidents just
// before
func AttachChanges(db *gorm.DB, incidents []models.Incident) error {
	ids := map[uuid.UUID]bool{}
	var from, to time.Time
	for _, i := range incidents {
		if i.ServiceID == nil {
			continue
		}
		ids[*i.ServiceID] = true
		if from.IsZero() || i.StartedAt.Before(from) {
			from = i.StartedAt
		}
		if i.StartedAt.After(to) {
			to = i.StartedAt
		}
	}
	if len(ids) == 0 {
		return nil
	}
	var changes []models.Change
	if err := db.Where("happened_at >= ? AND happened_at <= ?", from.Add(-changeReach), to.Add(changeLag)).
		Order("happened_at DESC").Find(&changes).Error; err != nil {
		return err
	}
	byService := map[uuid.UUID][]models.Change{}
	for _, c := range changes {
		if ids[c.ServiceID] {
			byService[c.ServiceID] = append(byService[c.ServiceID], c)
		}
	}
	for n := range incidents {
		i := &incidents[n]
		if i.ServiceID == nil {
			continue
		}
		for _, c := range byService[*i.ServiceID] {
			if !c.HappenedAt.Before(i.StartedAt.Add(-changeReach)) && !c.HappenedAt.After(i.StartedAt.Add(changeLag)) {
				i.Changes = append(i.Changes, c)
			}
		}
	}
	return nil
}

// newCertificateSince reports whether a service got a new certificate
func (s *MonitorService) newCertificateSince(id uuid.UUID, since time.Time) bool {
	var count int64
	err := s.db.Model(&models.Change{}).Where("service_id = ? AND kind = ? AND happened_at > ?", id, ChangeCertificate, since).Count(&count).Error
	return err == nil && count > 0
}

// trackCertificates keeps until when the certificates seen in checks are
// valid, and records new ones
func (s *MonitorService) trackCertificates(results []models.CheckResult) {
	seen := map[uuid.UUID]time.Time{}
	for _, r := range results {
		if r.CertExpiresAt != nil {
			seen[r.ServiceID] = r.CertExpiresAt.UTC().Truncate(time.Second)
		}
	}
	if len(seen) == 0 {
		return
	}
	ids := make([]uuid.UUID, 0, len(seen))
	for id := range seen {
		ids = append(ids, id)
	}
	var svcs []models.Service
	if err := s.db.Where("id IN ?", ids).Find(&svcs).Error; err != nil {
		log.Printf("⚠️  Loading services for their certificates failed: %v", err)
		return
	}
	for _, svc := range svcs {
		expires := seen[svc.ID]
		if svc.CertExpiresAt != nil && svc.CertExpiresAt.Equal(expires) {
			continue
		}
		if svc.CertExpiresAt != nil {
			if expires.Before(*svc.CertExpiresAt) && s.newCertificateSince(svc.ID, time.Now().Add(-24*time.Hour)) {
				// Several servers behind one address, of which not all have
				// the new certificate: don't go back and forth
				continue
			}
			summary := fmt.Sprintf("New TLS certificate, valid until %s", expires.Format("Jan 2, 2006"))
			if err := RecordChange(s.db, svc.ID, ChangeCertificate, summary, time.Now()); err != nil {
				log.Printf("⚠️  Recording a change of %s failed: %v", svc.Name, err)
			}
		}
		if err := s.db.Model(&models.Service{}).Where("id = ?", svc.ID).
			UpdateColumns(map[string]interface{}{"cert_expires_at": expires, "cert_warned": 0}).Error; err != nil {
			log.Printf("⚠️  Storing the certificate of %s failed: %v", svc.Name, err)
		}
	}
}
