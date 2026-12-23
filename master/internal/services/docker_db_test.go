package services

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/stealthy-developer/UptimeHub/checks/checker"
	"github.com/stealthy-developer/UptimeHub/master/internal/database/dbtest"
	"github.com/stealthy-developer/UptimeHub/master/internal/docker"
	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

// fakeDocker is a Docker server with the containers put in it
type fakeDocker struct {
	mu         sync.Mutex
	containers []docker.Container
	started    map[string]time.Time // by name
}

func (f *fakeDocker) start(name string, at time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.started == nil {
		f.started = map[string]time.Time{}
	}
	f.started[name] = at
}

func (f *fakeDocker) set(containers ...docker.Container) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.containers = containers
}

func (f *fakeDocker) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if r.URL.Path == "/containers/json" {
		rows := []map[string]interface{}{}
		for _, c := range f.containers {
			rows = append(rows, map[string]interface{}{"Id": c.ID, "Names": []string{"/" + c.Name}, "Image": c.Image, "ImageID": c.ImageID, "State": c.State, "Status": c.Status, "Labels": c.Labels})
		}
		json.NewEncoder(w).Encode(rows)
		return
	}
	for _, c := range f.containers {
		if r.URL.Path == "/containers/"+c.Name+"/json" {
			json.NewEncoder(w).Encode(map[string]interface{}{"State": map[string]interface{}{"Status": c.State, "Running": c.State == "running", "ExitCode": 1, "StartedAt": f.started[c.Name]}})
			return
		}
	}
	w.WriteHeader(http.StatusNotFound)
}

func newFakeDocker(t *testing.T) (*fakeDocker, string) {
	t.Helper()
	f := &fakeDocker{}
	srv := httptest.NewServer(f)
	t.Cleanup(srv.Close)
	return f, strings.Replace(srv.URL, "http://", "tcp://", 1)
}

func running(name string, labels map[string]string) docker.Container {
	return docker.Container{ID: name + "0123456789", Name: name, Image: "image", State: "running", Status: "Up 2 hours", Labels: labels}
}

func TestContainersBecomeServices(t *testing.T) {
	db := dbtest.New(t, "uptimehub_services_docker")
	fake, host := newFakeDocker(t)
	d, err := NewDocker(db, host)
	if err != nil {
		t.Fatal(err)
	}
	agent, err := NewBuiltinChecks(db, nil, nil, d).ensureAgent()
	if err != nil {
		t.Fatal(err)
	}
	// Somebody watches one container already, at its address
	manual := models.Service{Name: "Wiki", Type: "http", URL: "http://wiki:3000/", AgentID: &agent.ID}
	if err := db.Create(&manual).Error; err != nil {
		t.Fatal(err)
	}

	shop := func(service string) map[string]string {
		return map[string]string{composeName: service, composeGroup: "shop"}
	}
	labelled := shop("web")
	labelled["uptimehub.enable"] = "true"
	hidden := map[string]string{"uptimehub.enable": "false"}
	stopped := running("stopped", nil)
	stopped.State = "exited"
	self := running("uptimehub", nil)
	d.self = self.ID[:12]
	fake.set(running("shop-web-1", labelled), running("shop-db-1", shop("db")), running("wiki", nil), running("secret", hidden), stopped, self)

	ctx, now := context.Background(), time.Now()
	discover := func(after time.Duration) []models.Service {
		t.Helper()
		if err := d.discover(ctx, agent.ID, now.Add(after)); err != nil {
			t.Fatal(err)
		}
		var found []models.Service
		if err := db.Where("source = 'discovered'").Find(&found).Error; err != nil {
			t.Fatal(err)
		}
		return found
	}

	found := discover(0)
	if len(found) != 1 || found[0].Name != "web" || found[0].GroupName != "shop" || found[0].Type != ContainerCheck || found[0].URL != "shop-web-1" || found[0].IsPublic {
		t.Fatalf("found %+v", found)
	}
	web := found[0]
	unwatched, err := d.Unwatched(ctx)
	if err != nil || len(unwatched) != 1 || unwatched[0].Name != "shop-db-1" || unwatched[0].Title != "db" || unwatched[0].Group != "shop" {
		t.Errorf("unwatched: %+v, %v", unwatched, err)
	}

	// A new check by label; the name given in the admin UI stays
	if err := db.Model(&web).Update("name", "Shop").Error; err != nil {
		t.Fatal(err)
	}
	labelled["uptimehub.port"], labelled["uptimehub.path"] = "8080", "/health"
	fake.set(running("shop-web-1", labelled))
	if found = discover(time.Minute); len(found) != 1 || found[0].ID != web.ID || found[0].Name != "Shop" || found[0].URL != "http://shop-web-1:8080/health" || found[0].Type != "http" {
		t.Errorf("after the new label: %+v", found)
	}

	// An update takes the container away for a moment; then it is gone for good
	if err := db.Create(&models.Incident{ServiceID: &web.ID, Title: "down"}).Error; err != nil {
		t.Fatal(err)
	}
	fake.set()
	if found = discover(2 * time.Minute); len(found) != 1 {
		t.Error("a container missing for a moment lost its service")
	}
	fake.set(running("shop-web-1", labelled))
	discover(3 * time.Minute)
	fake.set()
	discover(4 * time.Minute)
	if found = discover(13 * time.Minute); len(found) != 1 {
		t.Error("removed before 10 minutes were over")
	}
	if found = discover(14 * time.Minute); len(found) != 0 {
		t.Errorf("still there after 10 minutes: %+v", found)
	}
	if n := count(t, db, &models.Incident{}, "resolved_at IS NULL"); n != 0 {
		t.Errorf("%d incidents of the removed service are still open", n)
	}

	// Without its label it is let go at once
	fake.set(running("shop-web-1", labelled))
	discover(20 * time.Minute)
	fake.set(running("shop-web-1", shop("web")))
	if found = discover(21 * time.Minute); len(found) != 0 {
		t.Errorf("still there without its label: %+v", found)
	}
	if n := count(t, db, &models.Service{}, "source = 'manual'"); n != 1 {
		t.Error("the manual service is gone")
	}
}

func TestContainerVersions(t *testing.T) {
	db := dbtest.New(t, "uptimehub_services_docker_versions")
	fake, host := newFakeDocker(t)
	d, err := NewDocker(db, host)
	if err != nil {
		t.Fatal(err)
	}
	agent, err := NewBuiltinChecks(db, nil, nil, d).ensureAgent()
	if err != nil {
		t.Fatal(err)
	}
	add := func(name, kind, url string) models.Service {
		svc := models.Service{Name: name, Type: kind, URL: url, AgentID: &agent.ID}
		if err := db.Create(&svc).Error; err != nil {
			t.Fatal(err)
		}
		return svc
	}
	shop := add("Shop", "http", "http://web:8080/health") // the Compose name of two containers
	wiki := add("Wiki", ContainerCheck, "wiki")
	add("Elsewhere", "http", "https://example.com")

	container := func(name, service, image, id string) docker.Container {
		c := running(name, map[string]string{composeName: service})
		c.Image, c.ImageID, c.ID = image, id, name+id
		return c
	}
	oneoff := container("shop-web-run-1", "web", "shop:9", "z")
	oneoff.Labels[composeOneoff] = "True"
	now := time.Now().UTC().Truncate(time.Second)
	look := func() string {
		t.Helper()
		if err := d.LookForChanges(context.Background()); err != nil {
			t.Fatal(err)
		}
		var changes []models.Change
		db.Order("created_at").Find(&changes)
		var out []string
		for _, c := range changes {
			name := map[bool]string{true: "shop", false: "wiki"}[c.ServiceID == shop.ID]
			out = append(out, name+": "+c.Text())
		}
		return strings.Join(out, " / ")
	}

	for _, name := range []string{"shop-web-1", "shop-web-2", "wiki"} {
		fake.start(name, now.Add(-time.Hour))
	}
	fake.set(container("shop-web-1", "web", "shop:1.4", "a"), container("shop-web-2", "web", "shop:1.4", "a"), container("wiki", "", "wiki:latest", "w"), oneoff)
	for range 2 {
		if got := look(); got != "" {
			t.Fatalf("changes without a change: %s", got)
		}
	}
	db.First(&shop, "id = ?", shop.ID)
	if shop.Version != "shop:1.4" {
		t.Errorf("version = %q", shop.Version)
	}

	// The new version stops right away: that is when it matters most
	broken := container("shop-web-1", "web", "shop:1.5", "b")
	broken.State = "restarting"
	fake.start("shop-web-1", now.Add(-time.Minute))
	fake.start("wiki", now.Add(-2*time.Minute))
	fake.set(broken, container("shop-web-2", "web", "shop:1.5", "b"), container("wiki", "", "wiki:latest", "w"), oneoff)
	got := look()
	for _, want := range []string{"shop: New version: shop:1.4 → shop:1.5", "wiki: Restarted"} {
		if !strings.Contains(got, want) {
			t.Errorf("changes = %q, want %q", got, want)
		}
	}
	var change models.Change
	db.First(&change, "service_id = ?", wiki.ID)
	if !change.HappenedAt.Equal(now.Add(-2 * time.Minute)) {
		t.Errorf("restarted at %v, want %v", change.HappenedAt, now.Add(-2*time.Minute))
	}

	// Another build with the same name, and a moment without any container
	fake.set()
	look()
	fake.set(container("shop-web-1", "web", "shop:1.5", "b"), container("shop-web-2", "web", "shop:1.5", "b"), container("wiki", "", "wiki:latest", "w2"))
	if got := look(); !strings.HasSuffix(got, "wiki: New build of wiki:latest") || strings.Count(got, "/") != 2 {
		t.Errorf("changes = %q, want one more: a new build", got)
	}
}

func TestContainerChecks(t *testing.T) {
	db := dbtest.New(t, "uptimehub_services_docker_checks")
	fake, host := newFakeDocker(t)
	d, err := NewDocker(db, host)
	if err != nil {
		t.Fatal(err)
	}
	stopped := running("db", nil)
	stopped.State = "exited"
	fake.set(running("web", nil), stopped)

	next := func(_ context.Context, t checker.Target) checker.CheckResult {
		return checker.CheckResult{ErrorMessage: "checked over the network: " + t.URL}
	}
	var off *Docker
	for _, tt := range []struct {
		docker     *Docker
		kind, name string
		want       string
	}{
		{d, ContainerCheck, "web", ""},
		{d, ContainerCheck, "db", "Container stopped (exit code 1)"},
		{d, ContainerCheck, "gone", "Container not found"},
		{off, ContainerCheck, "web", "Docker is not connected: set DOCKER_HOST"},
		{d, "http", "web", "checked over the network: web"},
		{off, "tcp", "web", "checked over the network: web"},
	} {
		got := tt.docker.Check(next)(context.Background(), checker.Target{ServiceID: "1", Type: tt.kind, URL: tt.name})
		if got.ErrorMessage != tt.want || got.IsUp != (tt.want == "") {
			t.Errorf("%s %s: up %v, %q; want %q", tt.kind, tt.name, got.IsUp, got.ErrorMessage, tt.want)
		}
	}
}

func TestContainerLabels(t *testing.T) {
	for _, tt := range []struct {
		labels    map[string]string
		kind, url string
	}{
		{nil, ContainerCheck, "c"},
		{map[string]string{"port": "80"}, "http", "http://c:80/"},
		{map[string]string{"port": "80", "path": "/healthz"}, "http", "http://c:80/healthz"},
		{map[string]string{"port": "5432", "type": "tcp"}, "tcp", "c:5432"},
		{map[string]string{"url": "https://shop.example.com"}, "http", "https://shop.example.com"},
		{map[string]string{"url": "db.lan:5432", "type": "tcp"}, "tcp", "db.lan:5432"},
	} {
		labels := map[string]string{"uptimehub.name": "Name", "uptimehub.group": "Group", "uptimehub.public": "true", "uptimehub.interval": "60"}
		for k, v := range tt.labels {
			labels["uptimehub."+k] = v
		}
		got := containerService(docker.Container{Name: "c", Labels: labels})
		if got.Type != tt.kind || got.URL != tt.url || got.Name != "Name" || got.GroupName != "Group" || !got.IsPublic || got.CheckInterval != 60 {
			t.Errorf("%v: %+v", tt.labels, got)
		}
	}
}
