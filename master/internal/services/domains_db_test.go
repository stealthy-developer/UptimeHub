package services

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/stealthy-developer/UptimeHub/master/internal/domains"
	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

func TestDomainWarnings(t *testing.T) {
	o := newOutageTest(t, "uptimehub_domains", true)
	agent := o.agent("self")
	for _, svc := range []models.Service{
		{Name: "Shop", Type: "http", URL: "https://shop.example.com/cart"},
		{Name: "Database", Type: "tcp", URL: "db.example.com:5432"},
		{Name: "Mail", Type: "dns", URL: "example.org", DNSRecord: "MX"},
		{Name: "At home", Type: "http", URL: "http://nas.local"},
		{Name: "Elsewhere", Type: "http", URL: "https://shop.github.io"},
		{Name: "Postgres", Type: "container", URL: "postgres"},
	} {
		svc.AgentID = &agent.ID
		if err := o.db.Create(&svc).Error; err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().UTC().Truncate(time.Second)
	in := func(days int) time.Time { return now.Add(time.Duration(days) * 24 * time.Hour) }
	registry := map[string]time.Time{"example.com": in(40), "example.org": in(300)}
	var broken error
	asked := []string{}
	w := NewDomainWarnings(o.db, o.sent, 30)
	w.pause = 0
	w.expiry = func(_ context.Context, name string) (time.Time, error) {
		asked = append(asked, name)
		if broken != nil {
			return time.Time{}, broken
		}
		if at, ok := registry[name]; ok {
			return at, nil
		}
		return time.Time{}, domains.ErrNotTold
	}
	look := func(step, wantAsked, wantTold string) {
		t.Helper()
		asked = nil
		if err := w.look(t.Context(), now); err != nil {
			t.Fatal(err)
		}
		if got := strings.Join(asked, " "); got != wantAsked {
			t.Errorf("%s: asked for %q, want %q", step, got, wantAsked)
		}
		if got := o.sent.titles(); got != wantTold {
			t.Errorf("%s: told %q, want %q", step, got, wantTold)
		}
	}
	look("the first time", "example.com example.org", "")
	now = now.Add(time.Hour)
	look("an hour later", "", "")
	now = now.Add(10*24*time.Hour - time.Hour)
	look("30 days before", "example.com example.org", "The domain example.com runs out in 30 days [investigating]")
	now = now.Add(24 * time.Hour)
	look("the day after", "example.com example.org", "")

	// It may have been renewed when nobody can be asked
	now, broken = now.Add(23*24*time.Hour), errors.New("the registry answered with status 503")
	look("nobody answers", "example.com example.org", "")
	var row models.Domain
	if o.db.First(&row, "name = ?", "example.com"); row.Problem == "" || row.ExpiresAt == nil {
		t.Errorf("stored %+v", row)
	}
	now, broken = now.Add(3*time.Hour), nil
	look("three hours later", "example.com example.org", "The domain example.com runs out in 5 days [investigating]")
	registry["example.com"] = registry["example.com"].AddDate(1, 0, 0)
	now = now.Add(24 * time.Hour)
	look("renewed", "example.com example.org", "")
	registry["example.com"] = now.Add(-24 * time.Hour)
	now = now.Add(24 * time.Hour)
	o.db.Model(&models.Domain{}).Where("name = ?", "example.com").UpdateColumn("warned", 1)
	ranOut := "The domain example.com ran out on " + registry["example.com"].Format("Jan 2, 2006") + " [investigating]"
	look("ran out", "example.com example.org", ranOut)
	now = now.Add(24 * time.Hour)
	look("still", "example.com example.org", "")

	// A registry that doesn't tell is asked again after a week, and a domain
	// that nothing uses any more is forgotten
	delete(registry, "example.org")
	now = now.Add(24 * time.Hour)
	look("not told", "example.com example.org", "")
	o.db.Where("name IN ?", []string{"Shop", "Database"}).Delete(&models.Service{})
	now = now.Add(24 * time.Hour)
	look("gone", "", "")
	var left []models.Domain
	if o.db.Find(&left); len(left) != 1 || left[0].Name != "example.org" || left[0].ExpiresAt != nil {
		t.Errorf("left: %+v", left)
	}

	// Without internet, nothing is noted and the others aren't tried
	now, broken = now.Add(30*24*time.Hour), domains.ErrNoList
	o.services(agent, "a.com", "b.com")
	look("no internet", "a.com", "")
	if o.db.Find(&left); len(left) != 1 {
		t.Errorf("noted: %+v", left)
	}
}

func TestDomainAlert(t *testing.T) {
	now := time.Date(2026, 12, 24, 12, 0, 0, 0, time.UTC)
	at := func(name string, days int, usedBy ...string) dueDomain {
		expires := now.AddDate(0, 0, days).Add(time.Hour)
		var users []models.Service
		for _, user := range usedBy {
			users = append(users, models.Service{ID: uuid.New(), Name: user})
		}
		return dueDomain{models.Domain{Name: name, ExpiresAt: &expires}, users}
	}
	one := domainAlert([]dueDomain{at("example.com", 30, "Blog", "Shop")}, now)
	if one.Severity != "minor" || !strings.Contains(one.Description, "Registered until: Jan 23, 2027\nUsed by: Blog, Shop") {
		t.Errorf("one: %+v", one)
	}
	two := domainAlert([]dueDomain{at("example.com", 30), at("example.org", 5)}, now)
	if two.Title != "2 domains run out soon, the first one is example.org" || two.Severity != "major" ||
		!strings.HasPrefix(two.Description, "Without them, the websites and the email under these names stop. If they renew by themselves, there is nothing to do. Otherwise renew them where they are registered.\n• example.org runs out in 5 days") {
		t.Errorf("two: %+v", two)
	}
}
