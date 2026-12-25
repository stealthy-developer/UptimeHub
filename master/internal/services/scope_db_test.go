package services

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/stealthy-developer/UptimeHub/master/internal/models"
	"github.com/stealthy-developer/UptimeHub/master/internal/notifier"
)

// Two teams on one server: each hears about its own services, also when they
// fail in one outage
func TestAlertsForTeams(t *testing.T) {
	o := newOutageTest(t, "uptimehub_services_teams", true)
	agent := o.agent("eu")
	svcs := o.services(agent, "shop", "cart", "wiki", "mail")
	for i, group := range []string{"Shop", "Shop", "Office", ""} {
		o.db.Model(&svcs[i]).Update("group_name", group)
	}
	shop := o.sent
	shop.channel = models.NotificationChannel{Name: "shop team", OnlyGroups: models.StringList{"Shop"}}
	office := &sent{channel: models.NotificationChannel{Name: "office", OnlyGroups: models.StringList{"Office"}, OnlyServices: models.UUIDArray{svcs[3].ID}}}
	all := &sent{}
	shop.next, office.next = office, all
	want := func(step, forShop, forOffice, forAll string) {
		t.Helper()
		for _, team := range []struct {
			name, want string
			sent       *sent
		}{{"shop", forShop, shop}, {"office", forOffice, office}, {"all", forAll, all}} {
			if got := team.sent.titles(); got != team.want {
				t.Errorf("%s: %s heard %q, want %q", step, team.name, got, team.want)
			}
		}
	}
	due := func(after time.Duration) {
		t.Helper()
		if _, err := o.alerts.process(t.Context(), time.Now().Add(after)); err != nil {
			t.Fatal(err)
		}
	}

	o.check(false, svcs[0], svcs[1], svcs[2])
	due(0)
	if len(office.alerts) != 1 || office.alerts[0].Service == nil || office.alerts[0].Service.Name != "wiki" {
		t.Errorf("the office reads about others: %+v", office.alerts)
	}
	if len(shop.alerts) != 1 || strings.Contains(shop.alerts[0].Description, "wiki") {
		t.Errorf("the shop reads about others: %+v", shop.alerts)
	}
	if shop.programs != 2 || office.programs != 1 || all.programs != 3 {
		t.Errorf("webhooks: %d, %d and %d incidents", shop.programs, office.programs, all.programs)
	}
	want("down", "2 services are down [investigating]", "wiki is experiencing issues [investigating]", "3 services are down [investigating]")

	// Whoever looks after an outage does so for all of it
	var incident models.Incident
	if err := o.db.First(&incident, "service_id = ?", svcs[0].ID).Error; err != nil {
		t.Fatal(err)
	}
	reminders := NewReminders(o.db, shop, 30*time.Minute)
	if err := reminders.look(time.Now().Add(time.Hour)); err != nil {
		t.Fatal(err)
	}
	want("nobody is on it", "Nobody is on it yet: 2 services are down [investigating]", "Nobody is on it yet: wiki is down [investigating]", "Nobody is on it yet: 3 services are down [investigating]")
	news, err := TakeIncident(o.db, incident.ID, "Sam", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	shop.NotifyTeam(news.Services, news.Write)
	want("taken", "Sam is on it: 2 services are down [identified]", "Sam is on it: wiki is down [identified]", "Sam is on it: 3 services are down [identified]")

	// One more of the office's: for the shop nothing is new
	o.check(false, svcs[3])
	due(time.Minute)
	want("one more", "", "1 more service is down, 2 in all [investigating]", "1 more service is down, 4 in all [investigating]")

	o.check(true, svcs...)
	due(2 * time.Minute)
	want("back", "Both services are back [resolved]", "Both services are back [resolved]", "All 4 services are back [resolved]")

	// Warnings are split the same way
	due30 := time.Now().Add(20 * 24 * time.Hour)
	o.db.Model(&models.Service{}).Where("name IN ?", []string{"shop", "wiki"}).Updates(map[string]interface{}{"cert_expires_at": due30, "url": "https://example.com"})
	if err := NewCertificateWarnings(o.db, shop, 21).warn(time.Now()); err != nil {
		t.Fatal(err)
	}
	want("certificates", "The TLS certificate of shop runs out in 19 days [investigating]", "The TLS certificate of wiki runs out in 19 days [investigating]",
		"2 TLS certificates run out soon, the first one in 19 days [investigating]")
}

func TestDomainsOfTeams(t *testing.T) {
	shop, blog, wiki := models.Service{ID: uuid.New(), Name: "Shop"}, models.Service{ID: uuid.New(), Name: "Blog"}, models.Service{ID: uuid.New(), Name: "Wiki"}
	due := []dueDomain{{models.Domain{Name: "example.com"}, []models.Service{shop, blog}}, {models.Domain{Name: "example.org"}, []models.Service{wiki}}}
	got := domainsOf([]models.Service{shop}, due)
	if len(got) != 1 || got[0].Name != "example.com" || listed(got[0].usedBy) != "Shop" {
		t.Errorf("got %+v", got)
	}
	if got := domainsOf([]models.Service{shop, blog, wiki}, due); len(got) != 2 || listed(got[0].usedBy) != "Shop, Blog" {
		t.Errorf("all: %+v", got)
	}
}

func TestChannelScope(t *testing.T) {
	o := newOutageTest(t, "uptimehub_services_scope", true)
	shop := o.services(o.agent("eu"), "shop")[0]
	groups, err := CheckGroups([]string{" Shop ", "Shop", "Ops"})
	if err != nil || strings.Join(groups, "|") != "Shop|Ops" {
		t.Errorf("groups: %q, %v", groups, err)
	}
	for _, bad := range []string{"", " ", strings.Repeat("x", 256)} {
		if _, err := CheckGroups([]string{"Shop", bad}); err == nil {
			t.Errorf("a group called %q is taken", bad)
		}
	}
	gone := uuid.New()
	var wrong ErrScope
	if _, err := CheckOnlyServices(o.db, []uuid.UUID{shop.ID, gone}, nil); !errors.As(err, &wrong) {
		t.Errorf("a service that isn't there: %v", err)
	}
	// One that was deleted later stays, or the channel would hear about everything
	if ids, err := CheckOnlyServices(o.db, []uuid.UUID{gone, shop.ID, gone}, []uuid.UUID{gone}); err != nil || len(ids) != 2 {
		t.Errorf("one that was there: %v, %v", ids, err)
	}
	if ids, err := CheckOnlyServices(o.db, nil, []uuid.UUID{gone}); err != nil || ids == nil || len(ids) != 0 {
		t.Errorf("none: %v, %v", ids, err)
	}
}

// An agent that goes silent is news for the teams that have a service there,
// and each one reads about its own
func TestSilentAgentOfTeams(t *testing.T) {
	o := newOutageTest(t, "uptimehub_services_silent", true)
	agent, other := o.agent("eu"), o.agent("us")
	svcs := append(o.services(agent, "shop", "cart", "wiki"), o.services(other, "mail")...)

	var mu sync.Mutex
	got := map[string]string{}
	inbox := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		mu.Lock()
		defer mu.Unlock()
		got[r.URL.Path] += string(body)
	}))
	defer inbox.Close()
	for name, only := range map[string]models.UUIDArray{"all": {}, "shop": {svcs[0].ID, svcs[1].ID}, "mail": {svcs[3].ID}} {
		channel := models.NotificationChannel{Name: name, Type: "webhook", Enabled: true, Config: models.JSON{"url": inbox.URL + "/" + name}, OnlyServices: only}
		if err := o.db.Create(&channel).Error; err != nil {
			t.Fatal(err)
		}
	}
	heard := func(alerts int64, all, shop string) {
		t.Helper()
		eventually(t, "the alerts", func() bool {
			var sent int64
			o.db.Model(&models.AlertLog{}).Where("status = ?", "sent").Count(&sent)
			return sent == alerts
		})
		mu.Lock()
		defer mu.Unlock()
		if !strings.Contains(got["/all"], all) || !strings.Contains(got["/shop"], shop) || got["/mail"] != "" {
			t.Errorf("heard: %v", got)
		}
	}

	health := NewAgentHealthService(o.db, notifier.NewService(o.db), 3*time.Minute)
	later := time.Now().Add(10 * time.Minute)
	o.db.Model(&models.Agent{}).Where("id = ?", other.ID).Update("last_heartbeat", later)
	health.markSilentAgentsOffline(later)
	heard(2, "Its 3 services are shown as unknown", "Its 2 services are shown as unknown")
	health.AgentBackOnline(&agent)
	heard(4, "Its 3 services will show", "Its 2 services will show")
}
