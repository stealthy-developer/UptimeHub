package visitors

import (
	"context"
	"regexp"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/stealthy-developer/UptimeHub/master/internal/database/dbtest"
	"github.com/stealthy-developer/UptimeHub/master/internal/mail"
	"github.com/stealthy-developer/UptimeHub/master/internal/mail/mailtest"
	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

type visitorTest struct {
	*testing.T
	db      *gorm.DB
	inbox   *mailtest.Server
	service *Service
	now     time.Time
}

func newVisitorTest(t *testing.T, name string) *visitorTest {
	db, inbox := dbtest.New(t, name), mailtest.New(t)
	service := New(db, mail.Account{Server: mail.Server{Host: inbox.Host, Port: inbox.Port}, From: "status@example.com"}, "https://status.example.com/")
	v := &visitorTest{T: t, db: db, inbox: inbox, service: service, now: time.Now().Truncate(time.Second)}
	v.create(&models.Site{ID: models.SiteID, Title: "Acme"})
	return v
}

func (v *visitorTest) create(row interface{}) {
	v.Helper()
	if err := v.db.Create(row).Error; err != nil {
		v.Fatal(err)
	}
}

func (v *visitorTest) reader(email string) models.Subscriber {
	v.Helper()
	confirmed := v.now.Add(-time.Hour)
	person := models.Subscriber{Email: email, Token: strings.Repeat("0", 64-len(email)) + strings.ReplaceAll(email, "@", "-"), AskedAt: confirmed, ConfirmedAt: &confirmed}
	v.create(&person)
	return person
}

func (v *visitorTest) incident(svc *models.Service, title string, at time.Time) models.Incident {
	v.Helper()
	i := models.Incident{Title: title, Status: "investigating", StartedAt: at, IsManual: svc == nil}
	if svc != nil {
		i.ServiceID = &svc.ID
	}
	v.create(&i)
	v.create(&models.IncidentUpdate{IncidentID: i.ID, Status: "investigating", Message: title + ".", CreatedAt: at})
	return i
}

func (v *visitorTest) resolve(i models.Incident, at time.Time) {
	v.Helper()
	v.db.Model(&models.Incident{}).Where("id = ?", i.ID).Updates(map[string]interface{}{"status": "resolved", "resolved_at": at})
	v.create(&models.IncidentUpdate{IncidentID: i.ID, Status: "resolved", Message: "It works again.", CreatedAt: at})
}

// at does what is due then and returns what arrived
func (v *visitorTest) at(d time.Duration) []mailtest.Mail {
	v.Helper()
	if err := v.service.process(context.Background(), v.now.Add(d)); err != nil {
		v.Fatal(err)
	}
	return v.inbox.Mails()
}

var linkIn = regexp.MustCompile(`https://status\.example\.com/subscribe\?(\w+)=([0-9a-f]{64})`)

func TestSignUp(t *testing.T) {
	v := newVisitorTest(t, "uptimehub_visitors_signup")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	v.service.Start(ctx)

	if err := v.service.Subscribe("ana@example.org", "", v.now); err != nil {
		t.Fatal(err)
	}
	first := v.inbox.Wait(t)
	link := linkIn.FindStringSubmatch(first.Text)
	if first.To != "ana@example.org" || first.Subject != "Confirm that you want news about Acme" || link == nil || link[1] != "confirm" {
		t.Fatalf("got %+v", first)
	}
	if from, err := first.Header.AddressList("From"); err != nil || from[0].Name != "Acme" || from[0].Address != "status@example.com" {
		t.Errorf("from %v", from)
	}
	state, err := v.service.State()
	if err != nil || state.Confirmed != 0 || state.Waiting != 1 {
		t.Errorf("before confirming: %+v, %v", state, err)
	}

	// Asking again soon sends nothing, so nobody's inbox can be filled
	if err := v.service.Subscribe("ana@example.org", "", v.now.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if ok, err := v.service.Confirm(strings.Repeat("0", 64), v.now); ok || err != nil {
		t.Errorf("an unknown link: %v, %v", ok, err)
	}
	if ok, err := v.service.Confirm(link[2], v.now.Add(49*time.Hour)); ok || err != nil {
		t.Errorf("an old link: %v, %v", ok, err)
	}
	for i := 0; i < 2; i++ { // pressing twice is fine
		if ok, err := v.service.Confirm(link[2], v.now.Add(time.Hour)); !ok || err != nil {
			t.Errorf("confirm: %v, %v", ok, err)
		}
	}

	// Somebody who has it already is told so, in their inbox and only there
	if err := v.service.Subscribe("ana@example.org", "", v.now.Add(3*time.Hour)); err != nil {
		t.Fatal(err)
	}
	second := v.inbox.Wait(t)
	leave := linkIn.FindStringSubmatch(second.Text)
	if second.Subject != "You already get news about Acme" || leave == nil || leave[1] != "leave" {
		t.Fatalf("got %+v", second)
	}
	for i := 0; i < 2; i++ {
		if err := v.service.Unsubscribe(leave[2]); err != nil {
			t.Error(err)
		}
	}
	var left int64
	if v.db.Model(&models.Subscriber{}).Count(&left); left != 0 {
		t.Error("the address is still there after unsubscribing")
	}
}

func TestNews(t *testing.T) {
	v := newVisitorTest(t, "uptimehub_visitors_news")
	ana, _ := v.reader("ana@example.org"), v.reader("ben@example.org")
	v.create(&models.Subscriber{Email: "eve@example.org", Token: "not confirmed", AskedAt: v.now})
	shop := models.Service{Name: "Shop", URL: "http://shop.internal", IsPublic: true}
	payroll := models.Service{Name: "Payroll", URL: "http://payroll.internal"}
	v.create(&shop)
	v.create(&payroll)

	down := v.incident(&shop, "Shop is experiencing issues", v.now)
	v.incident(&payroll, "Payroll is experiencing issues", v.now)
	if got := v.at(time.Minute); len(got) != 0 {
		t.Fatalf("after a minute: %+v", got)
	}
	got := v.at(3 * time.Minute)
	if len(got) != 2 {
		t.Fatalf("%d mails, want 2", len(got))
	}
	m := got[0]
	if m.To != "ana@example.org" {
		m = got[1]
	}
	if m.Subject != "[Acme] Shop is experiencing issues" || strings.Contains(m.Text, "Payroll") || strings.Contains(m.Text, "internal") {
		t.Errorf("got %q\n%s", m.Subject, m.Text)
	}
	if !strings.Contains(m.Text, "https://status.example.com/subscribe?leave="+ana.Token) {
		t.Errorf("no link to unsubscribe:\n%s", m.Text)
	}
	if m.Header.Get("List-Unsubscribe") != "<https://status.example.com/api/subscribers/unsubscribe?token="+ana.Token+">" || m.Header.Get("List-Unsubscribe-Post") == "" {
		t.Errorf("headers: %v", m.Header)
	}
	if got := v.at(4 * time.Minute); len(got) != 0 {
		t.Errorf("sent again: %+v", got)
	}

	// The next one waits for five minutes after the last, and has all news
	v.resolve(down, v.now.Add(4*time.Minute))
	v.incident(nil, "Phones don't work", v.now.Add(5*time.Minute))
	if got := v.at(7*time.Minute + 30*time.Second); len(got) != 0 {
		t.Errorf("too early: %+v", got)
	}
	got = v.at(9 * time.Minute)
	if len(got) != 2 || got[0].Subject != "[Acme] Open incidents: 1, resolved: 1" ||
		!strings.Contains(got[0].Text, "Resolved: Shop is experiencing issues") || !strings.Contains(got[0].Text, "Phones don't work") {
		t.Errorf("all news together: %+v", got)
	}

	// Down for a moment is no news
	blip := v.incident(&shop, "Shop is experiencing issues", v.now.Add(20*time.Minute))
	v.resolve(blip, v.now.Add(21*time.Minute))
	if got := v.at(30 * time.Minute); len(got) != 0 {
		t.Errorf("a blip: %+v", got)
	}
	var waiting int64
	if v.db.Model(&models.IncidentUpdate{}).Where("mailed_at IS NULL").Count(&waiting); waiting != 0 {
		t.Errorf("%d updates are still waiting", waiting)
	}
}

func TestMaintenanceNews(t *testing.T) {
	v := newVisitorTest(t, "uptimehub_visitors_maintenance")
	v.reader("ana@example.org")
	payroll := models.Service{Name: "Payroll", URL: "http://payroll.internal"}
	v.create(&payroll)
	window := func(title string, services ...models.Service) models.MaintenanceWindow {
		w := models.MaintenanceWindow{Title: title, Description: "The shop is closed.", ScheduledStart: v.now.Add(24 * time.Hour), ScheduledEnd: v.now.Add(25 * time.Hour), CreatedAt: v.now}
		for _, s := range services {
			w.ServiceIDs = append(w.ServiceIDs, s.ID)
		}
		v.create(&w)
		return w
	}
	window("Payroll move", payroll)
	window("New database")
	got := v.at(3 * time.Minute)
	if len(got) != 1 || got[0].Subject != "[Acme] Planned maintenance: New database" || strings.Contains(got[0].Text, "Payroll") || !strings.Contains(got[0].Text, "The shop is closed.") {
		t.Errorf("got %+v", got)
	}
}

// A mail server that is away, addresses that are refused, and a restart
func TestDelivery(t *testing.T) {
	v := newVisitorTest(t, "uptimehub_visitors_delivery")
	v.reader("ana@example.org")
	v.reader("full@example.org")
	gone := v.reader("gone@example.org")
	v.db.Model(&gone).Update("failures", maxFailures-1)
	v.inbox.Refuse["full@example.org"] = "452 mailbox full"
	v.inbox.Refuse["gone@example.org"] = "550 no such user"

	port := v.service.account.Server.Port
	v.service.account.Server.Port = 1 // nothing listens there
	v.incident(nil, "Phones don't work", v.now)
	if err := v.service.process(context.Background(), v.now.Add(3*time.Minute)); err == nil {
		t.Error("no error without a mail server")
	}
	if state, _ := v.service.State(); state.Problem == "" || state.ProblemSince == nil {
		t.Errorf("the problem isn't shown: %+v", state)
	}

	// Another process carries on where this one stopped
	again := New(v.db, v.service.account, v.service.publicURL)
	again.account.Server.Port = port
	v.service = again
	if got := v.at(6 * time.Minute); len(got) != 1 || got[0].To != "ana@example.org" {
		t.Errorf("got %+v", got)
	}
	var people []models.Subscriber
	v.db.Find(&people)
	if len(people) != 2 {
		t.Errorf("%d people are left, want 2 without the address that is gone", len(people))
	}
	delete(v.inbox.Refuse, "full@example.org")
	if got := v.at(9 * time.Minute); len(got) != 1 || got[0].To != "full@example.org" {
		t.Errorf("the full inbox isn't tried again: %+v", got)
	}
	if got := v.at(20 * time.Minute); len(got) != 0 {
		t.Errorf("sent twice: %+v", got)
	}
	if state, _ := v.service.State(); state.Problem != "" || state.LastMailAt == nil {
		t.Errorf("state after it worked: %+v", state)
	}
}

// Nobody gets last month's incidents when the mail server is set up
func TestOldNews(t *testing.T) {
	v := newVisitorTest(t, "uptimehub_visitors_old")
	v.reader("ana@example.org")
	v.incident(nil, "Phones don't work", v.now.Add(-5*time.Hour))
	if got := v.at(0); len(got) != 0 {
		t.Errorf("got %+v", got)
	}
}

// Everybody reads the emails in the language of the page where they signed up
func TestLanguages(t *testing.T) {
	v := newVisitorTest(t, "uptimehub_visitors_languages")
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	signUp := New(v.db, v.service.account, v.service.publicURL)
	signUp.Start(ctx)
	subscribe := func(language string, after time.Duration) mailtest.Mail {
		t.Helper()
		if err := signUp.Subscribe("uli@example.org", language, v.now.Add(after)); err != nil {
			t.Fatal(err)
		}
		return v.inbox.Wait(t)
	}
	// The address may have been typed on another page first
	if m := subscribe("nonsense", -3*time.Hour); m.Subject != "Confirm that you want news about Acme" || m.Header.Get("Content-Language") != "en" {
		t.Errorf("a language that isn't there: %+v", m)
	}
	first := subscribe("de", -time.Hour-time.Minute)
	link := linkIn.FindStringSubmatch(first.Text)
	if first.Subject != "Bitte bestätigen: Neuigkeiten zu Acme" || first.Header.Get("Content-Language") != "de" || link == nil {
		t.Fatalf("got %+v", first)
	}
	if ok, err := signUp.Confirm(link[2], v.now.Add(-time.Hour)); !ok || err != nil {
		t.Fatalf("confirm: %v, %v", ok, err)
	}
	// Anybody can type an address, so this doesn't change the language of
	// somebody who gets the emails
	if m := subscribe("fr", time.Hour); m.Subject != "Sie bekommen schon Neuigkeiten zu Acme" {
		t.Errorf("somebody else typed the address: %q", m.Subject)
	}
	cancel()

	v.reader("ana@example.org") // signed up before 1.3
	ali := v.reader("ali@example.org")
	v.db.Model(&ali).Update("language", "ur")
	shop := models.Service{Name: "Shop", URL: "http://shop.internal", IsPublic: true}
	v.create(&shop)
	down := v.incident(&shop, "Shop is experiencing issues", v.now)
	v.create(&models.IncidentUpdate{IncidentID: down.ID, Status: "identified", Message: "The disk is full.", CreatedAt: v.now})
	mails := func(after time.Duration) map[string]mailtest.Mail {
		t.Helper()
		out := map[string]mailtest.Mail{}
		for _, m := range v.at(after) {
			out[m.To] = m
		}
		return out
	}
	got := mails(3 * time.Minute)
	for to, want := range map[string][]string{
		"ana@example.org": {"[Acme] Shop is experiencing issues", "Began ", "identified: The disk is full.", "You asked for this news"},
		"uli@example.org": {"[Acme] Shop ist gestört", "Beginn: ", "Ursache gefunden: The disk is full.", "Die Statusseite: https://status.example.com"},
		"ali@example.org": {"[Acme] Shop میں مسئلہ ہے", "\u2068Shop\u2069 میں مسئلہ ہے", "\u2068The disk is full.\u2069", "subscribe?leave=" + ali.Token},
	} {
		m := got[to]
		if m.Subject != want[0] {
			t.Errorf("%s: subject %q, want %q", to, m.Subject, want[0])
		}
		for _, text := range want[1:] {
			if !strings.Contains(m.Text, text) {
				t.Errorf("%s: no %q in\n%s", to, text, m.Text)
			}
		}
	}

	// One language for everybody
	v.db.Model(&models.Site{}).Where("id = ?", models.SiteID).Update("language", "es")
	v.create(&models.MaintenanceWindow{Title: "New disks", ScheduledStart: v.now.Add(24 * time.Hour), ScheduledEnd: v.now.Add(25 * time.Hour), CreatedAt: v.now.Add(4 * time.Minute), Repeats: "weekly", TimeZone: "UTC"})
	got = mails(10 * time.Minute)
	if len(got) != 3 {
		t.Errorf("%d mails, want 3", len(got))
	}
	for to, m := range got {
		if m.Subject != "[Acme] Mantenimiento programado: New disks" || !strings.Contains(m.Text, "Se repite cada semana a la misma hora.") || m.Header.Get("Content-Language") != "es" {
			t.Errorf("%s: %q\n%s", to, m.Subject, m.Text)
		}
	}
	var stored models.VisitorMail
	v.db.Order("created_at DESC").First(&stored)
	if stored.Subject != "[Acme] Planned maintenance: New disks" || len(stored.Subjects) != 1 {
		t.Errorf("stored: %q, %v", stored.Subject, stored.Subjects)
	}
}
