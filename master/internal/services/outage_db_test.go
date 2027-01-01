package services

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/stealthy-developer/UptimeHub/checks/checker"
	"github.com/stealthy-developer/UptimeHub/master/internal/database/dbtest"
	"github.com/stealthy-developer/UptimeHub/master/internal/models"
	"github.com/stealthy-developer/UptimeHub/master/internal/notifier"
)

// sent keeps alerts instead of sending them
type sent struct {
	channel  models.NotificationChannel // hears about everything unless it is limited
	next     *sent                      // another channel
	alerts   []models.Incident
	about    []int
	programs int // incidents that programs were told about
}

func (s *sent) channels() []models.NotificationChannel {
	if s.next == nil {
		return []models.NotificationChannel{s.channel}
	}
	return append(s.next.channels(), s.channel)
}

func (s *sent) Notify(svcs []models.Service, write func([]models.Service) (*models.Incident, []*models.Incident)) {
	all := s.channels()
	for to := s; to != nil; to = to.next {
		if heard, ok := notifier.Heard(to.channel, all, svcs); ok {
			to.keep(write(heard))
		}
	}
}

func (s *sent) keep(alert *models.Incident, about []*models.Incident) {
	s.programs += len(about)
	if alert == nil {
		return
	}
	s.alerts, s.about = append(s.alerts, *alert), append(s.about, len(about))
}

func (s *sent) NotifyAbout(svcs []models.Service, write func([]models.Service) *models.Incident) {
	s.Notify(svcs, func(svcs []models.Service) (*models.Incident, []*models.Incident) { return write(svcs), nil })
}

// titles returns the titles of the alerts since the last call
func (s *sent) titles() string {
	var out []string
	for _, a := range s.alerts {
		out = append(out, a.Title+" ["+a.Status+"]")
	}
	s.alerts, s.about = nil, nil
	return strings.Join(out, " / ")
}

type outageTest struct {
	*testing.T
	db      *gorm.DB
	sent    *sent
	alerts  *OutageAlerts
	monitor *MonitorService
}

func newOutageTest(t *testing.T, name string, group bool) *outageTest {
	db := dbtest.New(t, name)
	out := &sent{}
	alerts := NewOutageAlerts(db, out, group)
	return &outageTest{T: t, db: db, sent: out, alerts: alerts, monitor: NewMonitorService(db, alerts)}
}

func (o *outageTest) agent(name string) models.Agent {
	o.Helper()
	agent := models.Agent{Name: name, Token: name, Status: AgentStatusActive}
	if err := o.db.Create(&agent).Error; err != nil {
		o.Fatal(err)
	}
	return agent
}

func (o *outageTest) services(agent models.Agent, names ...string) []models.Service {
	o.Helper()
	var out []models.Service
	for _, name := range names {
		svc := models.Service{Name: name, Type: "http", URL: "http://" + name, AgentID: &agent.ID, Status: "up", FailureThreshold: 1}
		if err := o.db.Create(&svc).Error; err != nil {
			o.Fatal(err)
		}
		out = append(out, svc)
	}
	return out
}

// check reports a check of every service with the same outcome
func (o *outageTest) check(up bool, svcs ...models.Service) {
	o.Helper()
	for _, svc := range svcs {
		reason := ""
		if !up {
			reason = "TCP connection failed: dial tcp: connection refused"
		}
		if err := o.db.Create(&models.CheckResult{ServiceID: svc.ID, AgentID: *svc.AgentID, IsUp: up, ErrorMessage: reason, CheckedAt: time.Now()}).Error; err != nil {
			o.Fatal(err)
		}
		o.monitor.updateServiceStatus(svc.ID)
	}
}

// after does what is due when this much time has passed and returns the
// alerts that went out
func (o *outageTest) after(d time.Duration) string {
	o.Helper()
	if _, err := o.alerts.process(context.Background(), time.Now().Add(d)); err != nil {
		o.Fatal(err)
	}
	return o.sent.titles()
}

func (o *outageTest) want(got, want string) {
	o.Helper()
	if got != want {
		o.Errorf("alerts: %q, want %q", got, want)
	}
}

func TestOneServiceDown(t *testing.T) {
	o := newOutageTest(t, "uptimehub_services_outage_one", true)
	agent := o.agent("eu")
	svcs := o.services(agent, "shop", "blog")

	o.check(false, svcs[0])
	// Nothing else is failing, so the alert doesn't wait
	o.want(o.after(0), "shop is experiencing issues [investigating]")
	o.want(o.after(time.Second), "")

	// The alert that it is back stays behind the first one
	o.check(true, svcs[0])
	o.want(o.after(time.Second), "")
	o.want(o.after(10*time.Second), "shop is experiencing issues [resolved]")
	o.want(o.after(time.Hour), "")
}

// The alert says what was really found, and the one that it is over no longer
// says that something is wrong. The incident keeps what it was.
func TestAlertSaysWhatIsWrong(t *testing.T) {
	o := newOutageTest(t, "uptimehub_services_outage_words", true)
	shop := o.services(o.agent("eu"), "shop")[0]
	if err := o.db.Create(&models.CheckResult{ServiceID: shop.ID, AgentID: *shop.AgentID, StatusCode: 200,
		ErrorMessage: checker.TextMissing + `: "Welcome"`, CheckedAt: time.Now()}).Error; err != nil {
		t.Fatal(err)
	}
	o.monitor.updateServiceStatus(shop.ID)
	tell := func(d time.Duration) models.Incident {
		t.Helper()
		if _, err := o.alerts.process(context.Background(), time.Now().Add(d)); err != nil || len(o.sent.alerts) != 1 {
			t.Fatalf("%d alerts, %v", len(o.sent.alerts), err)
		}
		alert := o.sent.alerts[0]
		o.sent.titles() // forgets it
		return alert
	}
	const wrong = "Automated incident: shop is responding, but does not show the expected content"
	if alert := tell(0); alert.Description != wrong || alert.Cause != "The expected text is not on the page" {
		t.Errorf("down: %q, %q", alert.Description, alert.Cause)
	}
	o.check(true, shop)
	if alert := tell(10 * time.Second); alert.Description != "Service shop has recovered and is operational." || alert.Status != "resolved" {
		t.Errorf("back: %q, %s", alert.Description, alert.Status)
	}
	var kept models.Incident
	if err := o.db.First(&kept, "service_id = ?", shop.ID).Error; err != nil || kept.Description != wrong {
		t.Errorf("the incident says %q, %v", kept.Description, err)
	}
}

func TestServicesFailTogether(t *testing.T) {
	o := newOutageTest(t, "uptimehub_services_outage_group", true)
	eu, us := o.agent("eu"), o.agent("us")
	svcs := o.services(eu, "shop", "blog", "mail", "wiki", "docs")
	other := o.services(us, "elsewhere")[0]

	// mail is about to fail too, so the alert waits for it
	o.db.Model(&svcs[2]).Update("status", "degraded")
	o.check(false, svcs[0], svcs[1])
	o.want(o.after(time.Second), "")
	o.check(false, svcs[2])
	if _, err := o.alerts.process(context.Background(), time.Now().Add(2*time.Second)); err != nil {
		t.Fatal(err)
	}
	if len(o.sent.alerts) != 1 || o.sent.about[0] != 3 {
		t.Fatalf("sent %+v about %v, want one alert about 3", o.sent.alerts, o.sent.about)
	}
	if a := o.sent.alerts[0]; a.Link != "/admin/incidents" || !strings.Contains(a.Description, "Down: shop, blog, mail") || a.Cause == "" {
		t.Errorf("alert = %+v", a)
	}
	o.want(o.sent.titles(), "3 services are down [investigating]")

	// Another agent's service is an outage of its own
	o.check(false, other)
	o.want(o.after(3*time.Second), "elsewhere is experiencing issues [investigating]")

	// A late one belongs to the same outage
	o.check(false, svcs[3])
	o.want(o.after(4*time.Second), "1 more service is down, 4 in all [investigating]")
	if n := countOutages(o); n != 2 {
		t.Errorf("%d outages, want 2", n)
	}

	// Some are back: wait for the rest, but not forever
	o.check(true, svcs[0], svcs[1])
	o.want(o.after(time.Minute), "")
	if _, err := o.alerts.process(context.Background(), time.Now().Add(3*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if len(o.sent.alerts) != 1 || !strings.Contains(o.sent.alerts[0].Description, "Still down: mail, wiki") {
		t.Errorf("sent %+v", o.sent.alerts)
	}
	o.want(o.sent.titles(), "2 of 4 services are back [resolved]")
	o.check(true, svcs[2], svcs[3])
	o.want(o.after(4*time.Minute), "All 4 services are back [resolved]")
	o.want(o.after(time.Hour), "")
}

// One service goes back and forth while the others stay down
func TestAFlappingServiceInAnOutage(t *testing.T) {
	o := newOutageTest(t, "uptimehub_services_outage_flapping", true)
	svcs := o.services(o.agent("eu"), "shop", "blog", "mail")
	o.check(false, svcs...)
	o.want(o.after(0), "3 services are down [investigating]")
	o.check(true, svcs[0])
	o.want(o.after(10*time.Second), "")
	o.check(false, svcs[0])
	// People were not told that it was back, so there is no news for them
	o.want(o.after(20*time.Second), "")
	o.want(o.after(5*time.Minute), "")
	o.check(true, svcs...)
	o.want(o.after(10*time.Minute), "All 3 services are back [resolved]")
	// Down and back, for 3 services and once more for shop
	if o.sent.programs != 8 {
		t.Errorf("programs got %d messages, want 8", o.sent.programs)
	}
}

func countOutages(o *outageTest) int64 {
	var n int64
	o.db.Model(&models.Incident{}).Distinct("outage_id").Count(&n)
	return n
}

func TestEverythingDownPointsAtTheAgent(t *testing.T) {
	o := newOutageTest(t, "uptimehub_services_outage_all", true)
	o.check(false, o.services(o.agent("eu"), "shop", "blog", "mail")...)
	if _, err := o.alerts.process(context.Background(), time.Now()); err != nil {
		t.Fatal(err)
	}
	if len(o.sent.alerts) != 1 || !strings.Contains(o.sent.alerts[0].Description, "everything agent eu checks") {
		t.Errorf("sent %+v", o.sent.alerts)
	}
}

func TestAlertsWaitNoLongerThanNeeded(t *testing.T) {
	o := newOutageTest(t, "uptimehub_services_outage_wait", true)
	svcs := o.services(o.agent("eu"), "shop", "flaky")
	o.db.Model(&svcs[1]).Update("status", "degraded")
	o.check(false, svcs[0])
	o.want(o.after(alertWait-5*time.Second), "")
	o.want(o.after(alertWait+time.Second), "shop is experiencing issues [investigating]")
}

func TestGroupingOff(t *testing.T) {
	o := newOutageTest(t, "uptimehub_services_outage_off", false)
	svcs := o.services(o.agent("eu"), "shop", "blog")
	o.check(false, svcs...)
	o.want(o.after(0), "shop is experiencing issues [investigating] / blog is experiencing issues [investigating]")
	o.check(true, svcs...)
	o.want(o.after(time.Minute), "shop is experiencing issues [resolved] / blog is experiencing issues [resolved]")
}

// What wasn't told before a restart is told after it, and nothing twice
func TestAlertsSurviveARestart(t *testing.T) {
	o := newOutageTest(t, "uptimehub_services_outage_restart", true)
	svcs := o.services(o.agent("eu"), "shop", "blog")
	o.check(false, svcs...)
	o.alerts = NewOutageAlerts(o.db, o.sent, true)
	o.want(o.after(0), "2 services are down [investigating]")
	o.check(true, svcs...)
	o.alerts = NewOutageAlerts(o.db, o.sent, true)
	o.want(o.after(time.Minute), "Both services are back [resolved]")
	o.want(o.after(2*time.Minute), "")
}

// A service that is deleted ends its incident without an alert
func TestRemovedServicesAreNotToldAbout(t *testing.T) {
	o := newOutageTest(t, "uptimehub_services_outage_removed", true)
	svcs := o.services(o.agent("eu"), "shop")
	o.check(false, svcs[0])
	o.after(0)
	if err := RemoveServices(o.db, []uuid.UUID{svcs[0].ID}); err != nil {
		t.Fatal(err)
	}
	o.want(o.after(time.Hour), "")
}

func TestChangesBeforeAnOutage(t *testing.T) {
	o := newOutageTest(t, "uptimehub_services_changes", true)
	svc := o.services(o.agent("eu"), "shop")[0]
	now := time.Now()

	track := func(r Release, at time.Time) {
		t.Helper()
		o.db.First(&svc, "id = ?", svc.ID)
		if err := TrackRelease(o.db, svc, r, at); err != nil {
			t.Fatal(err)
		}
	}
	summaries := func() string {
		var changes []models.Change
		o.db.Where("service_id = ?", svc.ID).Order("happened_at, created_at").Find(&changes)
		var out []string
		for _, c := range changes {
			out = append(out, c.Kind+": "+c.Text())
		}
		return strings.Join(out, " / ")
	}

	first := Release{Version: "shop:1.4", Content: "a", Setup: "1", Started: "x"}
	track(first, now.Add(-3*time.Hour)) // the first look is no change
	track(first, now.Add(-2*time.Hour))
	if got := summaries(); got != "" {
		t.Errorf("changes without a change: %s", got)
	}
	track(Release{Version: "shop:1.4", Content: "a", Setup: "1", Started: "y"}, now.Add(-100*time.Minute))
	track(Release{Version: "shop:1.4", Content: "a", Setup: "2", Started: "y"}, now.Add(-90*time.Minute))
	track(Release{Version: "shop:1.4", Content: "b", Setup: "2", Started: "y"}, now.Add(-80*time.Minute))
	track(Release{}, now.Add(-70*time.Minute)) // nobody can tell for a moment
	track(Release{Version: "shop:1.5", Content: "c", Setup: "2", Started: "z", At: now.Add(-4 * time.Minute)}, now.Add(-3*time.Minute))
	// It keeps restarting
	for n, started := range []string{"r1", "r2", "r3"} {
		track(Release{Version: "shop:1.5", Content: "c", Setup: "2", Started: started}, now.Add(time.Duration(n-3)*time.Minute/2))
	}
	want := "restart: Restarted / restart: Started again with new settings / version: New build of shop:1.4 / version: New version: shop:1.4 → shop:1.5 / restart: Restarted (3 times)"
	if got := summaries(); got != want {
		t.Errorf("changes:\n%s\nwant:\n%s", got, want)
	}

	looked := false
	o.alerts.LookFirst(func(context.Context) error {
		looked = true
		return RecordChange(o.db, svc.ID, ChangeSettings, "Checked at another address", time.Now())
	})
	o.check(false, svc)
	if _, err := o.alerts.process(context.Background(), time.Now()); err != nil {
		t.Fatal(err)
	}
	if len(o.sent.alerts) != 1 || !looked {
		t.Fatalf("sent %+v (looked for changes: %v)", o.sent.alerts, looked)
	}
	var told []string
	for _, c := range o.sent.alerts[0].Changes {
		told = append(told, c.Text())
	}
	if got := strings.Join(told, " / "); got != "Checked at another address / Restarted (3 times) / New version: shop:1.4 → shop:1.5" {
		t.Errorf("the alert names %q", got)
	}
}

func TestCertificates(t *testing.T) {
	o := newOutageTest(t, "uptimehub_services_certificates", true)
	svcs := o.services(o.agent("eu"), "shop", "blog", "plain")
	for _, svc := range svcs[:2] {
		o.db.Model(&svc).Update("url", "https://"+svc.Name)
	}
	now := time.Now().UTC().Truncate(time.Second)
	day := 24 * time.Hour
	report := func(svc models.Service, left time.Duration) {
		expires := now.Add(left)
		o.monitor.trackCertificates([]models.CheckResult{{ServiceID: svc.ID, CertExpiresAt: &expires}})
	}
	warnings := NewCertificateWarnings(o.db, o.sent, 14)
	warn := func(after time.Duration) string {
		t.Helper()
		if err := warnings.warn(now.Add(after)); err != nil {
			t.Fatal(err)
		}
		return o.sent.titles()
	}

	report(svcs[0], 20*day+time.Hour)
	report(svcs[1], 60*day)
	o.want(warn(0), "")
	o.want(warn(6*day+2*time.Hour), "The TLS certificate of shop runs out in 13 days [investigating]")
	o.want(warn(7*day), "") // once is enough for a while
	o.want(warn(14*day), "The TLS certificate of shop runs out in 6 days [investigating]")
	o.want(warn(20*day), "The TLS certificate of shop runs out in less than a day [investigating]")
	o.want(warn(21*day), "") // it is down now, which has an alert of its own

	// A new certificate starts over
	report(svcs[0], 90*day)
	var changes []models.Change
	o.db.Find(&changes)
	if len(changes) != 1 || changes[0].Kind != ChangeCertificate || changes[0].ServiceID != svcs[0].ID {
		t.Errorf("changes = %+v, want the new certificate", changes)
	}
	// One of several servers behind the address still has the old one
	report(svcs[0], 20*day+time.Hour)
	var shop models.Service
	o.db.First(&shop, "id = ?", svcs[0].ID)
	if shop.CertExpiresAt == nil || !shop.CertExpiresAt.Equal(now.Add(90*day)) {
		t.Errorf("certificate until %v, want %v", shop.CertExpiresAt, now.Add(90*day))
	}

	// Two at once are one warning
	report(svcs[1], 88*day)
	o.want(warn(80*day), "2 TLS certificates run out soon, the first one in 8 days [investigating]")

	none := NewCertificateWarnings(o.db, o.sent, 0)
	none.Start(context.Background()) // off: returns without looking
}

func TestNoticedAfter(t *testing.T) {
	for _, tt := range []struct {
		interval, threshold int
		from, to            time.Duration
	}{
		{30, 3, 20 * time.Second, 50 * time.Second},
		{60, 1, 0, time.Minute},
		{5, 3, 10 * time.Second, 15 * time.Second},
	} {
		from, to := NoticedAfter(models.Service{CheckInterval: tt.interval, FailureThreshold: tt.threshold})
		if from != tt.from || to != tt.to {
			t.Errorf("every %ds, %d failures: %s to %s, want %s to %s", tt.interval, tt.threshold, from, to, tt.from, tt.to)
		}
	}
}

// Until 0.8 a service could be stored as down without its incident when the
// database was away between the two, and nobody was told.
func TestStatusAndIncidentAreStoredTogether(t *testing.T) {
	o := newOutageTest(t, "uptimehub_services_outage_atomic", true)
	shop := o.services(o.agent("eu"), "shop")[0]

	if err := o.db.Migrator().RenameTable("incident_updates", "away"); err != nil {
		t.Fatal(err)
	}
	o.check(false, shop)
	var stored models.Service
	o.db.First(&stored, "id = ?", shop.ID)
	if stored.Status != "up" {
		t.Errorf("status = %q without an incident, want no change", stored.Status)
	}
	if err := o.db.Migrator().RenameTable("away", "incident_updates"); err != nil {
		t.Fatal(err)
	}
	o.check(false, shop)
	o.want(o.after(0), "shop is experiencing issues [investigating]")
	o.check(true, shop)
	o.want(o.after(time.Minute), "shop is experiencing issues [resolved]")
}
