package services

import (
	"errors"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/stealthy-developer/UptimeHub/checks/checker"
	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

// placesTest has services that are checked from several places
type placesTest struct {
	*outageTest
	self, eu, us models.Agent
}

func newPlacesTest(t *testing.T, name string) *placesTest {
	p := &placesTest{outageTest: newOutageTest(t, name, true)}
	p.self = models.Agent{Name: BuiltinAgentName, Token: "self", BuiltIn: true, Status: AgentStatusActive}
	if err := p.db.Create(&p.self).Error; err != nil {
		t.Fatal(err)
	}
	p.eu, p.us = p.agent("eu"), p.agent("us")
	return p
}

// everywhere adds services that eu checks, and us and this server too
func (p *placesTest) everywhere(names ...string) []models.Service {
	p.Helper()
	svcs := p.services(p.eu, names...)
	for i := range svcs {
		svcs[i].AlsoFrom = models.UUIDArray{p.us.ID, p.self.ID}
		if err := p.db.Model(&models.Service{}).Where("id = ?", svcs[i].ID).Update("also_from", svcs[i].AlsoFrom).Error; err != nil {
			p.Fatal(err)
		}
	}
	return svcs
}

func (p *placesTest) saved(id uuid.UUID) models.Service {
	p.Helper()
	var svc models.Service
	if err := p.db.First(&svc, "id = ?", id).Error; err != nil {
		p.Fatal(err)
	}
	return svc
}

// report stores a check of an agent, and returns how many counted
func (p *placesTest) report(agent models.Agent, up bool, svcs ...models.Service) int {
	p.Helper()
	shared, checks := map[uuid.UUID]models.Service{}, []models.CheckResult{}
	for _, svc := range svcs {
		shared[svc.ID] = p.saved(svc.ID)
		check := models.CheckResult{ServiceID: svc.ID, AgentID: agent.ID, IsUp: up, ResponseTime: 20, CheckedAt: time.Now()}
		if !up {
			check.ErrorMessage = "TCP connection failed: dial tcp: connection refused"
		}
		checks = append(checks, check)
	}
	counted, err := p.monitor.store(shared, agent.ID, checks)
	if err != nil {
		p.Fatal(err)
	}
	for _, id := range uniqueServiceIDs(counted) {
		p.monitor.updateServiceStatus(id)
	}
	return len(counted)
}

func TestSeveralPlaces(t *testing.T) {
	p := newPlacesTest(t, "uptimehub_places")
	shop := p.everywhere("shop")[0]
	step := func(name string, agent models.Agent, up bool, wantCounted int, wantStatus string) {
		t.Helper()
		if got := p.report(agent, up, shop); got != wantCounted {
			t.Errorf("%s: %d checks count, want %d", name, got, wantCounted)
		}
		if got := p.saved(shop.ID).Status; got != wantStatus {
			t.Errorf("%s: %s, want %s", name, got, wantStatus)
		}
	}
	step("its own agent speaks", p.eu, true, 1, "up")
	step("the others only watch", p.us, true, 0, "up")
	step("the others only watch", p.self, true, 0, "up")

	step("one of three can't reach it", p.eu, false, 0, "up")
	step("the next one speaks", p.us, true, 1, "up")
	step("two of three can't", p.self, false, 0, "up")
	step("the last one still can", p.us, true, 0, "up")
	step("and its own agent says so", p.eu, false, 1, "down")
	step("one still can", p.us, true, 0, "down")
	var incident models.Incident
	if p.db.First(&incident); incident.Cause != "Connection refused, from 2 of 3 places. It works from us" {
		t.Errorf("cause %q", incident.Cause)
	}
	p.want(p.after(0), "shop is experiencing issues [investigating]")

	step("back at its own agent", p.eu, true, 1, "up")
	p.want(p.after(time.Minute), "shop is experiencing issues [resolved]")

	// Those that are offline have no say
	p.db.Model(&models.Agent{}).Where("id IN ?", []uuid.UUID{p.eu.ID, p.us.ID}).Update("status", AgentStatusOffline)
	step("the only one left can't reach it", p.self, false, 1, "down")
	incident = models.Incident{}
	p.db.First(&incident, "resolved_at IS NULL")
	if incident.Cause != "Connection refused, from this server, the only place that reports" {
		t.Errorf("cause %q", incident.Cause)
	}
	// An agent that was offline has a say again with its first report
	step("one more", p.us, true, 1, "up")

	// The checks are as many as from one place
	var stored int64
	if p.db.Model(&models.CheckResult{}).Count(&stored); stored != 6 {
		t.Errorf("%d checks are stored, want 6", stored)
	}

	list := []models.Service{p.saved(shop.ID)}
	if err := AttachPlaces(p.db, list, time.Now()); err != nil || !slices.Equal(list[0].FailingFrom, []string{"this server"}) {
		t.Errorf("fails from %v, %v", list[0].FailingFrom, err)
	}
	all, err := PlacesOf(p.db, list[0], time.Now())
	if err != nil || len(all) != 3 || all[0].Agent.Name != "eu" || all[0].Check != nil || all[2].Check == nil || all[2].FailingSince == nil {
		t.Errorf("places: %+v, %v", all, err)
	}
	// Old news say nothing
	if all, err = PlacesOf(p.db, list[0], time.Now().Add(time.Hour)); err != nil || all[1].Check != nil || all[2].Check != nil {
		t.Errorf("after an hour: %+v, %v", all, err)
	}
}

// A place that hasn't looked since the outage began isn't said to reach it
func TestCauseBeforeAllPlacesLooked(t *testing.T) {
	p := newPlacesTest(t, "uptimehub_places_cause")
	shop := p.everywhere("shop")[0]
	for _, agent := range []models.Agent{p.eu, p.us, p.self} {
		p.report(agent, true, shop)
	}
	p.report(p.us, false, shop)
	p.report(p.eu, false, shop)
	var incident models.Incident
	if p.db.First(&incident); incident.Cause != "Connection refused, from 2 of 3 places" {
		t.Errorf("cause %q", incident.Cause)
	}
}

// Results come in through ProcessCheckResults, which has to know who checks what
func TestResultsFromFurtherPlaces(t *testing.T) {
	p := newPlacesTest(t, "uptimehub_places_results")
	shop := p.everywhere("shop")[0]
	alone := p.services(p.eu, "blog")[0]
	expires := time.Now().UTC().Truncate(time.Second).AddDate(0, 1, 0)
	check := func(svc models.Service) models.CheckResult {
		return models.CheckResult{ServiceID: svc.ID, IsUp: true, CheckedAt: time.Now(), CertExpiresAt: &expires}
	}
	if got, refused, err := p.monitor.ProcessCheckResults(p.us.ID, []models.CheckResult{check(shop), check(alone)}); err != nil || got != 1 || refused != 1 {
		t.Errorf("from us: %d taken, %d refused, %v", got, refused, err)
	}
	if got, _, err := p.monitor.ProcessCheckResults(p.eu.ID, []models.CheckResult{check(shop), check(alone)}); err != nil || got != 2 {
		t.Errorf("from eu: %d taken, %v", got, err)
	}
	// The certificate is the one that its own agent sees
	eventually(t, "the certificate", func() bool { return p.saved(shop.ID).CertExpiresAt != nil })

	for agent, want := range map[uuid.UUID]int{p.eu.ID: 2, p.us.ID: 1, p.self.ID: 1} {
		if svcs, err := ServicesOf(p.db, agent); err != nil || len(svcs) != want {
			t.Errorf("an agent checks %d services, want %d: %v", len(svcs), want, err)
		}
	}
}

func TestPlaceGoesOffline(t *testing.T) {
	p := newPlacesTest(t, "uptimehub_places_offline")
	shop, blog := p.everywhere("shop")[0], p.services(p.eu, "blog")[0]
	now := time.Now()
	seen := func(at time.Time, agents ...models.Agent) {
		for _, agent := range agents {
			p.db.Model(&models.Agent{}).Where("id = ?", agent.ID).Update("last_heartbeat", at)
		}
	}
	health := NewAgentHealthService(p.db, nil, 3*time.Minute)
	seen(now, p.eu, p.us)
	seen(now.Add(10*time.Minute), p.self)
	health.markSilentAgentsOffline(now.Add(5 * time.Minute))
	if got := p.saved(shop.ID).Status + " " + p.saved(blog.ID).Status; got != "up unknown" {
		t.Errorf("one place left: %s, want up unknown", got)
	}

	// This server has no internet, so it doesn't know either
	if err := p.monitor.Unclear(p.self.ID, []uuid.UUID{shop.ID}); err != nil {
		t.Fatal(err)
	}
	if got := p.saved(shop.ID).Status; got != "unknown" {
		t.Errorf("nobody left: %s", got)
	}
	p.db.Model(&models.Agent{}).Where("id = ?", p.us.ID).Update("status", AgentStatusActive)
	p.report(p.us, true, shop)
	if err := p.monitor.Unclear(p.self.ID, []uuid.UUID{shop.ID}); err != nil {
		t.Fatal(err)
	}
	if got := p.saved(shop.ID).Status; got != "up" {
		t.Errorf("us still sees it: %s", got)
	}
	health.markSilentAgentsOffline(now.Add(time.Hour))
	if got := p.saved(shop.ID).Status; got != "unknown" {
		t.Errorf("all offline: %s", got)
	}
}

func TestPlaceWarnings(t *testing.T) {
	p := newPlacesTest(t, "uptimehub_places_warn")
	svcs := p.everywhere("shop", "blog", "mail")
	warnings := NewPlaceWarnings(p.db, p.sent)
	look := func(after time.Duration) string {
		t.Helper()
		if err := warnings.look(time.Now().Add(after)); err != nil {
			t.Fatal(err)
		}
		return p.sent.titles()
	}
	p.report(p.us, true, svcs...)
	p.report(p.eu, false, svcs[0])
	p.want(look(time.Minute), "") // not for a moment
	if err := warnings.look(time.Now().Add(5*time.Minute + time.Second)); err != nil {
		t.Fatal(err)
	}
	// 3 intervals, the timeout and 2 minutes are less than the 5 minutes of
	// this test, so its news are too old by then
	p.want(p.sent.titles(), "")
	past := func() {
		p.db.Model(&models.ServicePlace{}).Where("is_up = false").UpdateColumn("failing_since", time.Now().Add(-6*time.Minute))
	}
	past()
	if err := warnings.look(time.Now()); err != nil {
		t.Fatal(err)
	}
	if len(p.sent.alerts) != 1 || !strings.Contains(p.sent.alerts[0].Description, "Reason: Connection refused\nIt works from other places") {
		t.Errorf("alerts: %+v", p.sent.alerts)
	}
	p.want(p.sent.titles(), "shop can't be reached from eu [investigating]")
	p.want(look(0), "") // once
	p.report(p.eu, false, svcs[0])
	p.want(look(0), "") // a later check doesn't start it over
	p.report(p.eu, true, svcs[0])
	p.want(look(0), "shop can be reached from eu again [resolved]")
	p.want(look(0), "")

	// All of them: that is about the place
	p.report(p.eu, false, svcs...)
	past()
	if err := warnings.look(time.Now()); err != nil {
		t.Fatal(err)
	}
	if len(p.sent.alerts) != 1 || !strings.Contains(p.sent.alerts[0].Description, "• mail: Connection refused") || !strings.Contains(p.sent.alerts[0].Description, "its own network may be the problem") {
		t.Errorf("alerts: %+v", p.sent.alerts)
	}
	p.want(p.sent.titles(), "3 services can't be reached from eu [investigating]")
	p.report(p.eu, true, svcs...)
	p.want(look(0), "3 services can be reached from eu again [resolved]")

	// An outage has its own alert, and maintenance none
	p.report(p.eu, false, svcs[0], svcs[1])
	past()
	p.db.Model(&svcs[0]).Update("status", "down")
	window := models.MaintenanceWindow{Title: "Move", ServiceIDs: models.UUIDArray{svcs[1].ID}, ScheduledStart: time.Now().Add(-time.Minute), ScheduledEnd: time.Now().Add(time.Hour)}
	if err := p.db.Create(&window).Error; err != nil {
		t.Fatal(err)
	}
	p.want(look(0), "")
}

func TestCheckPlaces(t *testing.T) {
	p := newPlacesTest(t, "uptimehub_places_choice")
	p.db.Model(&models.Agent{}).Where("id = ?", p.us.ID).Update("metadata", models.JSON{"ping": true})
	p.db.Model(&models.Agent{}).Where("id = ?", p.self.ID).Update("name", "Built-in")
	for _, tt := range []struct {
		name  string
		kind  string
		agent *uuid.UUID
		want  []uuid.UUID
		got   int
		err   string
	}{
		{"none", "http", &p.eu.ID, nil, 0, ""},
		{"twice, and its own one", "http", &p.eu.ID, []uuid.UUID{p.us.ID, p.eu.ID, p.us.ID, p.self.ID}, 2, ""},
		{"a job", Heartbeat, &p.self.ID, []uuid.UUID{p.us.ID}, 0, "only addresses"},
		{"no agent", "tcp", nil, []uuid.UUID{p.us.ID}, 0, "first"},
		{"an agent that is gone", "http", &p.eu.ID, []uuid.UUID{uuid.New()}, 0, "gone"},
		{"pings", checker.Ping, &p.us.ID, nil, 0, ""},
		{"pings from an old agent", checker.Ping, &p.us.ID, []uuid.UUID{p.eu.ID}, 0, "agent eu needs version 1.1"},
	} {
		got, err := CheckPlaces(p.db, tt.kind, tt.agent, tt.want)
		if len(got) != tt.got || (err == nil) != (tt.err == "") || (err != nil && !strings.Contains(err.Error(), tt.err)) {
			t.Errorf("%s: %v, %v", tt.name, got, err)
		}
	}
	if _, err := CheckPlaces(p.db, checker.Ping, &p.self.ID, nil); (err == nil) != checker.CanPing() {
		t.Errorf("pings from this server: %v", err)
	}
	p.db.Model(&models.Agent{}).Where("id = ?", p.us.ID).Update("metadata", models.JSON{"ping": false})
	if _, err := CheckPlaces(p.db, checker.Ping, &p.us.ID, nil); err == nil || !strings.Contains(err.Error(), "may not send pings") {
		t.Errorf("an agent that can't: %v", err)
	}
}

// The next place takes over from an agent that is deleted
func TestReleasePlaces(t *testing.T) {
	p := newPlacesTest(t, "uptimehub_places_release")
	shop, blog := p.everywhere("shop")[0], p.services(p.eu, "blog")[0]
	found := p.everywhere("found")[0]
	p.db.Model(&found).Update("source", models.SourceDiscovered)
	p.report(p.eu, true, shop)
	release := func(agents ...models.Agent) {
		t.Helper()
		for _, agent := range agents {
			if err := p.db.Transaction(func(tx *gorm.DB) error { return ReleaseAgentServices(tx, []uuid.UUID{agent.ID}) }); err != nil {
				t.Fatal(err)
			}
		}
	}
	release(p.self)
	if got := p.saved(shop.ID); *got.AgentID != p.eu.ID || len(got.AlsoFrom) != 1 || got.Status != "up" {
		t.Errorf("without a further place: %+v", got)
	}
	release(p.eu)
	if got := p.saved(shop.ID); *got.AgentID != p.us.ID || len(got.AlsoFrom) != 0 || got.Status != "up" {
		t.Errorf("without its own agent: %+v", got)
	}
	if got := p.saved(blog.ID); got.AgentID != nil || got.Status != "unknown" {
		t.Errorf("a service with one place: %+v", got)
	}
	if n := count(t, p.db, &models.Service{}, "id = ?", found.ID); n != 0 {
		t.Error("what an agent found stays without it")
	}
	if n := count(t, p.db, &models.ServicePlace{}, "1 = 1"); n != 0 {
		t.Errorf("%d checks of deleted agents are left", n)
	}
	release(p.us)
	if got := p.saved(shop.ID); got.AgentID != nil || got.Status != "unknown" {
		t.Errorf("without any: %+v", got)
	}
}

func TestTakeIncident(t *testing.T) {
	p := newPlacesTest(t, "uptimehub_taken")
	svcs := p.services(p.eu, "shop", "blog", "mail")
	p.check(false, svcs[0], svcs[1])
	p.after(time.Minute)
	incident := func(svc models.Service) models.Incident {
		t.Helper()
		var i models.Incident
		if err := p.db.Order("started_at DESC").First(&i, "service_id = ?", svc.ID).Error; err != nil {
			t.Fatal(err)
		}
		return i
	}
	take := func(name string) string {
		t.Helper()
		news, err := TakeIncident(p.db, incident(svcs[0]).ID, name, time.Now())
		if err != nil {
			t.Fatal(err)
		}
		if news == nil {
			return ""
		}
		alert := news.Write(news.Services)
		return alert.Title + " [" + alert.Status + "]"
	}
	p.want(take("Ali"), "Ali is on it: 2 services are down [identified]")
	p.want(take("Ali"), "")
	if i := incident(svcs[1]); i.TakenBy != "Ali" || i.TakenAt == nil {
		t.Errorf("the rest of the outage: %+v", i)
	}

	// What fails later in the same outage is theirs too
	p.check(false, svcs[2])
	if _, err := p.alerts.process(t.Context(), time.Now().Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if len(p.sent.alerts) != 1 || !strings.HasSuffix(p.sent.alerts[0].Description, "\nAli is on it.") {
		t.Errorf("alerts: %+v", p.sent.alerts)
	}
	if i := incident(svcs[2]); i.TakenBy != "Ali" {
		t.Errorf("a service that failed later: %+v", i)
	}

	p.want(take("Sara"), "Sara is on it: 3 services are down [identified]")
	p.want(take(""), "Sara is not on it any more: 3 services are down [investigating]")
	if i := incident(svcs[2]); i.TakenBy != "" || i.TakenAt != nil {
		t.Errorf("given back: %+v", i)
	}

	p.check(true, svcs...)
	if _, err := TakeIncident(p.db, incident(svcs[0]).ID, "Ali", time.Now()); !errors.Is(err, ErrIncidentOver) {
		t.Errorf("one that is over: %v", err)
	}
}
