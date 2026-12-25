package setup

import (
	"errors"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gorm.io/gorm"

	"github.com/stealthy-developer/UptimeHub/master/internal/database/dbtest"
	"github.com/stealthy-developer/UptimeHub/master/internal/models"
	"github.com/stealthy-developer/UptimeHub/master/internal/services"
)

type fileTest struct {
	*testing.T
	db     *gorm.DB
	path   string
	loader *Loader
	now    time.Time
}

func newFileTest(t *testing.T, name string) *fileTest {
	db, path := dbtest.New(t, name), filepath.Join(t.TempDir(), "uptimehub.yaml")
	return &fileTest{T: t, db: db, path: path, loader: NewLoader(db, path, true), now: time.Now()}
}

func (f *fileTest) agent(name string, builtin bool) models.Agent {
	f.Helper()
	agent := models.Agent{Name: name, Token: name, BuiltIn: builtin, Status: services.AgentStatusActive}
	if err := f.db.Create(&agent).Error; err != nil {
		f.Fatal(err)
	}
	return agent
}

// write changes the file and applies it
func (f *fileTest) write(text string) {
	f.Helper()
	if err := os.WriteFile(f.path, []byte(text), 0o600); err != nil {
		f.Fatal(err)
	}
	if err := f.loader.Look(f.now); err != nil {
		f.Fatal(err)
	}
}

func (f *fileTest) service(name string) models.Service {
	f.Helper()
	var svc models.Service
	if err := f.db.Limit(1).Find(&svc, "name = ?", name).Error; err != nil {
		f.Fatal(err)
	}
	return svc
}

func TestFileInUse(t *testing.T) {
	f := newFileTest(t, "uptimehub_setup_file")
	if err := os.WriteFile(f.path, []byte("services:\n  - {name: Shop, tcp: \"shop:80\"}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := f.loader.Look(f.now); !errors.Is(err, errNoAgentYet) {
		t.Errorf("before the first start is over: %v", err)
	}
	self := f.agent("Built-in", true)

	// One that was added by hand keeps its ID, and so its history
	byHand := models.Service{Name: "Shop", Type: "http", URL: "https://old.example.com", Status: "up", AgentID: &self.ID, CheckInterval: 30, Timeout: 10, Retries: 3, FailureThreshold: 3}
	other := models.Service{Name: "Blog", Type: "http", URL: "https://blog.example.com"}
	for _, svc := range []*models.Service{&byHand, &other} {
		if err := f.db.Create(svc).Error; err != nil {
			t.Fatal(err)
		}
	}
	f.write(`
services:
  - {name: Shop, url: "https://shop.example.com", public: true}
  - {name: Database, tcp: "db:5432", agent: prod}
  - {name: Backup, every: 24h}
alerts:
  - {name: Ops, type: discord, config: {webhook_url: "https://discord.example/1"}}
`)
	shop := f.service("Shop")
	if shop.ID != byHand.ID || shop.URL != "https://shop.example.com" || !shop.IsPublic || shop.Source != models.SourceFile {
		t.Errorf("shop: %+v", shop)
	}
	if blog := f.service("Blog"); blog.Source != models.SourceManual {
		t.Errorf("a service that isn't in the file: %+v", blog)
	}
	var changes int64
	if f.db.Model(&models.Change{}).Where("service_id = ?", shop.ID).Count(&changes); changes != 1 {
		t.Errorf("%d changes of the address are recorded, want 1", changes)
	}
	state := f.loader.State()
	if state.Services != 3 || state.Alerts != 1 || state.StatusPage || state.AppliedAt == nil || len(state.Problems) != 0 ||
		len(state.Warnings) != 1 || !strings.Contains(state.Warnings[0], `no agent "prod"`) {
		t.Errorf("state: %+v", state)
	}
	backup := f.service("Backup")
	if services.ValidPingKey(backup.PingKey) != nil || backup.AgentID == nil || *backup.AgentID != self.ID {
		t.Errorf("backup: %+v", backup)
	}

	// An agent that comes later gets its services without a change to the file
	prod := f.agent("prod", false)
	f.now = f.now.Add(2 * time.Minute)
	if err := f.loader.Look(f.now); err != nil {
		t.Fatal(err)
	}
	if database := f.service("Database"); database.AgentID == nil || *database.AgentID != prod.ID || len(f.loader.State().Warnings) != 0 {
		t.Errorf("database: %+v, state %+v", database, f.loader.State())
	}

	// A mistake changes nothing, and neither does a file that is gone
	f.write("services:\n  - {name: Shop}\n")
	if state := f.loader.State(); len(state.Problems) != 1 || state.Services != 3 {
		t.Errorf("state with a mistake: %+v", state)
	}
	if err := os.Remove(f.path); err != nil {
		t.Fatal(err)
	}
	if err := f.loader.Look(f.now); err != nil {
		t.Fatal(err)
	}
	if state := f.loader.State(); len(state.Problems) != 1 || !strings.Contains(state.Problems[0], "can't be read") {
		t.Errorf("state without the file: %+v", state)
	}
	if database := f.service("Database"); database.ID != f.service("Database").ID || database.Name == "" {
		t.Error("services went away with the file")
	}

	// What is taken out goes away, and a job keeps its address
	f.write("services:\n  - {id: shop, name: Shop, url: \"https://shop.example.com\"}\n  - {name: Backup, every: 7d}\n")
	if f.service("Database").Name != "" {
		t.Error("the database is still watched")
	}
	if now := f.service("Backup"); now.PingKey != backup.PingKey || now.JobEvery != 7*86400 || now.ID != backup.ID {
		t.Errorf("backup: %+v", now)
	}
	var channels []models.NotificationChannel
	f.db.Find(&channels)
	if len(channels) != 1 || channels[0].Source != models.SourceManual {
		t.Errorf("without its section, a channel goes back to the admin: %+v", channels)
	}

	// The ID recognizes a service with a new name
	id := f.service("Shop").ID
	if id != byHand.ID {
		t.Error("the shop lost its history when it got an id")
	}
	f.write("services:\n  - {id: shop, name: Web shop, url: \"https://shop.example.com\"}\n")
	if now := f.service("Web shop"); now.ID != id {
		t.Errorf("renamed: %+v", now)
	}

	if err := Release(f.db); err != nil {
		t.Fatal(err)
	}
	if now := f.service("Web shop"); now.Source != models.SourceManual || now.DiscoveryKey != "" {
		t.Errorf("without a file: %+v", now)
	}
}

// Applying what was exported changes nothing
func TestExport(t *testing.T) {
	f := newFileTest(t, "uptimehub_setup_export")
	self, prod := f.agent("Built-in", true), f.agent("prod", false)
	job := models.Service{Name: "Backup: daily", AgentID: &self.ID}
	if err := services.SetUpJob(&job, 86400, 0); err != nil {
		t.Fatal(err)
	}
	for _, row := range []interface{}{
		&models.Site{ID: models.SiteID, Title: "Acme ${x}", Color: "#2563eb", ResponseTimes: true, Language: "de"},
		&models.Service{Name: "Shop", Type: "http", URL: "https://shop.example.com/?a=1#b", GroupName: "Storefront", IsPublic: true, AgentID: &self.ID, CheckInterval: 60, Timeout: 10, Retries: 3, FailureThreshold: 3,
			ExpectText: "Pay ${now}", StatusCodes: "200, 401", SlowMs: 1500, Headers: models.StringMap{"X-Shop-Key": "shop-s3cret"}},
		&models.Service{Name: "Database", Type: "tcp", URL: "db:5432", AgentID: &prod.ID, CheckInterval: 30, Timeout: 5, Retries: 1, FailureThreshold: 3},
		&models.Service{Name: "Mail", Type: "dns", URL: "example.com", DNSRecord: "MX", ExpectText: "mail.example.com", AgentID: &self.ID, CheckInterval: 300, Timeout: 10, Retries: 3, FailureThreshold: 3},
		&models.Service{Name: "Twin", Type: "tcp", URL: "a:1", AgentID: &self.ID, CheckInterval: 30, Timeout: 10, Retries: 3, FailureThreshold: 3},
		&models.Service{Name: "Twin", Type: "tcp", URL: "b:1", AgentID: &self.ID, CheckInterval: 30, Timeout: 10, Retries: 3, FailureThreshold: 3},
		&models.Service{Name: "Found", Type: "tcp", URL: "c:1", AgentID: &prod.ID, Source: models.SourceDiscovered, DiscoveryKey: "svc/a/b"},
		&job,
		&models.NotificationChannel{Name: "Ops team", Type: "slack", Enabled: true, Config: models.JSON{"webhook_url": "https://hooks.example.com/secret", "channel": ""}},
		&models.NotificationChannel{Name: "Hook", Type: "webhook", Config: models.JSON{"url": "https://hook.example.com/s3cret", "headers": map[string]interface{}{"X-Key": "hidden"}}},
	} {
		if err := f.db.Create(row).Error; err != nil {
			t.Fatal(err)
		}
	}
	data, err := Export(f.db)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	t.Log(text)
	for _, secret := range []string{"hooks.example.com", "s3cret", "hidden", job.PingKey, "Found"} {
		if strings.Contains(text, secret) {
			t.Errorf("the file has %q in it", secret)
		}
	}

	var before []models.Service
	f.db.Order("id").Find(&before)
	t.Setenv("ALERT_OPS_TEAM_WEBHOOK_URL", "https://hooks.example.com/secret")
	t.Setenv("ALERT_HOOK_URL", "https://hook.example.com/s3cret")
	t.Setenv("ALERT_HOOK_HEADERS_X_KEY", "hidden")
	t.Setenv("HEADER_SHOP_X_SHOP_KEY", "shop-s3cret")
	f.write(text)
	if state := f.loader.State(); len(state.Problems) > 0 || len(state.Warnings) > 0 {
		t.Fatalf("state: %+v", state)
	}
	var after []models.Service
	f.db.Order("id").Find(&after)
	if len(after) != len(before) {
		t.Fatalf("%d services, want %d", len(after), len(before))
	}
	for i, svc := range after {
		was := before[i]
		if svc.ID != was.ID || svc.Name != was.Name || svc.URL != was.URL || svc.Type != was.Type || svc.CheckInterval != was.CheckInterval ||
			svc.Timeout != was.Timeout || svc.Retries != was.Retries || svc.PingKey != was.PingKey || svc.JobEvery != was.JobEvery || svc.JobGrace != was.JobGrace ||
			svc.ExpectText != was.ExpectText || svc.StatusCodes != was.StatusCodes || svc.SlowMs != was.SlowMs || svc.DNSRecord != was.DNSRecord || !maps.Equal(svc.Headers, was.Headers) {
			t.Errorf("%s changed: %+v, was %+v", was.Name, svc, was)
		}
	}
	var site models.Site
	f.db.First(&site)
	if site.Title != "Acme ${x}" || !site.ResponseTimes || site.Language != "de" {
		t.Errorf("site: %+v", site)
	}
	var channels []models.NotificationChannel
	f.db.Order("name").Find(&channels)
	if len(channels) != 2 || channels[0].Enabled || channels[1].Config["webhook_url"] != "https://hooks.example.com/secret" || channels[0].Source != models.SourceFile {
		t.Errorf("channels: %+v", channels)
	}
}

func TestFileWithSeveralPlaces(t *testing.T) {
	f := newFileTest(t, "uptimehub_setup_places")
	self := f.agent(services.BuiltinAgentName, true)
	f.write(`
services:
  - {name: Shop, url: "https://shop.example.com", also_from: [eu, us]}
  - {name: Router, ping: 192.0.2.1, agent: eu}
`)
	eu := f.agent("eu", false)
	f.db.Model(&eu).Update("metadata", models.JSON{"ping": true})
	f.now = f.now.Add(2 * time.Minute)
	if err := f.loader.Look(f.now); err != nil {
		t.Fatal(err)
	}
	if shop := f.service("Shop"); *shop.AgentID != self.ID || len(shop.AlsoFrom) != 1 || shop.AlsoFrom[0] != eu.ID {
		t.Errorf("shop: %+v", shop)
	}
	if router := f.service("Router"); router.Type != "ping" || *router.AgentID != eu.ID {
		t.Errorf("router: %+v", router)
	}
	if warnings := f.loader.State().Warnings; len(warnings) != 1 || !strings.Contains(warnings[0], `service "Shop", also_from: there is no agent "us" yet`) {
		t.Errorf("warnings %q", warnings)
	}

	// The export says the same thing
	data, err := Export(f.db)
	if err != nil {
		t.Fatal(err)
	}
	plan, problems := Read(data, true)
	if len(problems) > 0 || len(plan.Services) != 2 {
		t.Fatalf("%q in\n%s", problems, data)
	}
	for _, svc := range plan.Services {
		if svc.Name == "Shop" && (len(svc.alsoFrom) != 1 || svc.alsoFrom[0] != "eu") || svc.Name == "Router" && svc.URL != "192.0.2.1" {
			t.Errorf("%s in the export: %+v", svc.Name, svc)
		}
	}

	f.write("services:\n  - {name: Shop, url: \"https://shop.example.com\"}\n")
	if shop := f.service("Shop"); len(shop.AlsoFrom) != 0 {
		t.Errorf("taken out of the file: %+v", shop)
	}
	f.write("services:\n  - {name: Backup, every: 24h, also_from: [eu]}\n")
	if problems := f.loader.State().Problems; len(problems) != 1 || !strings.Contains(problems[0], "leave out also_from") {
		t.Errorf("problems %q", problems)
	}
}

// Channels that only hear about some services
func TestFileWithTeams(t *testing.T) {
	f := newFileTest(t, "uptimehub_setup_teams")
	f.agent(services.BuiltinAgentName, true)
	channel := func(name string) models.NotificationChannel {
		t.Helper()
		var channel models.NotificationChannel
		if err := f.db.First(&channel, "name = ?", name).Error; err != nil {
			t.Fatal(err)
		}
		return channel
	}
	const services = `
services:
  - {name: Shop, tcp: "shop:80", group: Store}
  - {id: db, name: Database, tcp: "db:5432"}
alerts:
  - {name: Everything, type: discord, config: {webhook_url: "https://discord.example"}}
`
	f.write(services + `  - {name: Store, type: discord, config: {webhook_url: "https://discord.example"}, only_groups: [Store], only_services: [db]}
  - {name: Later, type: discord, config: {webhook_url: "https://discord.example"}, only_services: [Wiki]}
`)
	shop, database := f.service("Shop"), f.service("Database")
	if got := channel("Everything"); !got.HearsEverything() {
		t.Errorf("not limited: %+v", got)
	}
	if got := channel("Store"); !got.Hears(shop) || !got.Hears(database) || got.Hears(models.Service{Name: "Wiki"}) {
		t.Errorf("limited: %+v", got)
	}
	// Not everything because the one it is for isn't there
	if got := channel("Later"); got.HearsEverything() || got.Hears(shop) || got.Hears(database) {
		t.Errorf("limited to a service that isn't there: %+v", got)
	}
	if warnings := f.loader.State().Warnings; len(warnings) != 1 || !strings.Contains(warnings[0], `alert "Later", only_services: there is no service "Wiki"`) {
		t.Errorf("warnings %q", warnings)
	}

	// It hears about the service as soon as an agent has found it
	wiki := models.Service{Name: "Wiki", Type: "tcp", URL: "wiki:80", Source: models.SourceDiscovered, DiscoveryKey: "svc/a/wiki"}
	if err := f.db.Create(&wiki).Error; err != nil {
		t.Fatal(err)
	}
	f.now = f.now.Add(2 * time.Minute)
	if err := f.loader.Look(f.now); err != nil {
		t.Fatal(err)
	}
	if got := channel("Later"); !got.Hears(wiki) || got.Hears(shop) || len(f.loader.State().Warnings) != 0 {
		t.Errorf("found later: %+v, %q", got, f.loader.State().Warnings)
	}

	data, err := Export(f.db)
	if err != nil {
		t.Fatal(err)
	}
	plan, problems := Read(data, false)
	if len(problems) > 0 || len(plan.Channels) != 3 {
		t.Fatalf("%q in\n%s", problems, data)
	}
	for _, c := range plan.Channels {
		want := map[string]string{"Everything": "/", "Store": "Store/Database", "Later": "/Wiki"}[c.Name]
		if got := strings.Join(c.OnlyGroups, ",") + "/" + strings.Join(c.services, ","); got != want {
			t.Errorf("%s in the export: %q, want %q", c.Name, got, want)
		}
	}

	f.write(services)
	f.write(services + "  - {name: Store, type: discord, config: {webhook_url: \"https://discord.example\"}}\n")
	if got := channel("Store"); !got.HearsEverything() {
		t.Errorf("no longer limited: %+v", got)
	}
	f.write(services + "  - {name: Store, type: discord, config: {webhook_url: \"https://discord.example\"}, only_groups: [\"\"], only_services: [\" \"]}\n")
	if problems := f.loader.State().Problems; len(problems) != 2 || !strings.Contains(problems[0], "only_groups") || !strings.Contains(problems[1], "only_services") {
		t.Errorf("problems %q", problems)
	}
}
