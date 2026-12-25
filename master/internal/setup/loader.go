package setup

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"maps"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/stealthy-developer/UptimeHub/master/internal/models"
	"github.com/stealthy-developer/UptimeHub/master/internal/services"
)

const (
	// look is how often the file is read. It is small, and comparing its
	// content also works where changes can't be watched, as with a file that
	// Kubernetes or Docker puts into the container.
	look = 10 * time.Second
	// again is how often a file that hasn't changed is applied all the same,
	// for an agent that wasn't there yet or a database that didn't answer
	again = time.Minute

	maxFileBytes = 4 << 20
)

// State tells what became of the file
type State struct {
	File string `json:"file"`
	// AppliedAt is when what is in the file now was applied; empty while it
	// never was
	AppliedAt *time.Time `json:"applied_at"`
	// Problems are mistakes in the file. The last good version stays in use.
	Problems []string `json:"problems"`
	// Warnings are about parts that wait for something, such as an agent
	Warnings   []string `json:"warnings"`
	Services   int      `json:"services"`
	Alerts     int      `json:"alerts"`
	StatusPage bool     `json:"status_page"`
}

// Loader keeps the database the way the file says
type Loader struct {
	db   *gorm.DB
	path string
	// builtin is false when the server doesn't check anything itself
	builtin bool

	mu    sync.Mutex
	state State

	plan    *Plan // the last good version
	hash    [sha256.Size]byte
	applied time.Time
}

// NewLoader creates a Loader for the file at path. builtin tells whether the
// server checks services itself.
func NewLoader(db *gorm.DB, path string, builtin bool) *Loader {
	return &Loader{db: db, path: path, builtin: builtin, state: State{File: filepath.Base(path), Problems: []string{}, Warnings: []string{}}}
}

// Start applies the file, now and whenever it changes, until ctx is cancelled
func (l *Loader) Start(ctx context.Context) {
	log.Printf("📄 Services, alerts and the status page's look come from %s, as far as they are in it", l.path)
	go func() {
		for {
			wait := look
			if err := l.Look(time.Now()); errors.Is(err, errNoAgentYet) {
				wait = time.Second
			} else if err != nil && ctx.Err() == nil {
				log.Printf("⚠️  Applying %s failed, trying again: %v", l.path, err)
			}
			select {
			case <-ctx.Done():
				return
			case <-time.After(wait):
			}
		}
	}()
}

// State returns what became of the file
func (l *Loader) State() State {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.state
}

func (l *Loader) change(f func(*State)) {
	l.mu.Lock()
	defer l.mu.Unlock()
	f(&l.state)
}

// Look reads the file and applies it when that is due
func (l *Loader) Look(now time.Time) error {
	data, err := readFile(l.path)
	hash := sha256.Sum256(data)
	switch {
	case err != nil:
		l.wrong([]string{"it can't be read: " + err.Error()})
		l.hash = [sha256.Size]byte{} // so that it counts as new when it is back
	case hash != l.hash:
		l.hash = hash
		plan, problems := Read(data, true)
		if len(problems) > 0 {
			l.wrong(problems)
			break
		}
		l.plan, l.applied = plan, time.Time{}
		l.change(func(s *State) {
			s.Problems = []string{}
			s.Services, s.Alerts, s.StatusPage = len(plan.Services), len(plan.Channels), plan.Site != nil
		})
	}
	if l.plan == nil || now.Sub(l.applied) < again {
		return nil
	}

	warnings, err := apply(l.db, l.plan, l.builtin, now)
	if err != nil {
		return err
	}
	if l.applied.IsZero() {
		log.Printf("📄 Applied %s: %d services, %d alert channels", l.path, len(l.plan.Services), len(l.plan.Channels))
		l.change(func(s *State) { s.AppliedAt = &now })
	}
	l.applied = now
	l.change(func(s *State) { s.Warnings = warnings })
	return nil
}

func readFile(path string) ([]byte, error) {
	f, err := os.Open(path) //nolint:gosec // G304: the path is a setting of whoever runs the server
	if err != nil {
		return nil, err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, maxFileBytes+1))
	if err == nil && len(data) > maxFileBytes {
		err = errors.New("it is bigger than 4 MB")
	}
	return data, err
}

// wrong keeps what is wrong with the file, and logs it once
func (l *Loader) wrong(problems []string) {
	if reflect.DeepEqual(l.State().Problems, problems) {
		return
	}
	l.change(func(s *State) { s.Problems = problems })
	log.Printf("❌ %s has mistakes, so it changes nothing:", l.path)
	for _, p := range problems {
		log.Printf("❌   %s", p)
	}
}

// errNoAgentYet is for the first moments of a new install
var errNoAgentYet = errors.New("the built-in agent isn't there yet")

// apply makes the database match the plan, all of it or nothing
func apply(db *gorm.DB, plan *Plan, builtin bool, now time.Time) (warnings []string, err error) {
	warnings = []string{}
	err = db.Transaction(func(tx *gorm.DB) error {
		if plan.Site != nil {
			if err := applySite(tx, *plan.Site); err != nil {
				return err
			}
		}
		if len(plan.Services) > 0 {
			var err error
			if warnings, err = applyServices(tx, plan.Services, builtin, now); err != nil {
				return err
			}
		} else if err := releaseServices(tx); err != nil {
			return err
		}
		if len(plan.Channels) > 0 {
			more, err := applyChannels(tx, plan.Channels)
			warnings = append(warnings, more...)
			return err
		}
		return releaseChannels(tx)
	})
	return warnings, err
}

func applySite(tx *gorm.DB, want models.Site) error {
	var have models.Site
	if err := tx.Limit(1).Find(&have, "id = ?", models.SiteID).Error; err != nil {
		return err
	}
	if have.ID == want.ID && have.Title == want.Title && have.Description == want.Description && have.Homepage == want.Homepage && have.Color == want.Color &&
		have.ResponseTimes == want.ResponseTimes && have.Language == want.Language {
		return nil
	}
	return tx.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "id"}},
		DoUpdates: clause.AssignmentColumns([]string{"title", "description", "homepage", "color", "response_times", "language", "updated_at"}),
	}).Create(&want).Error
}

func applyServices(tx *gorm.DB, planned []plannedService, builtin bool, now time.Time) ([]string, error) {
	agents, err := loadAgents(tx)
	if err != nil {
		return nil, err
	}
	var all []models.Service
	if err := tx.Where("source IN ?", []string{models.SourceFile, models.SourceManual}).Find(&all).Error; err != nil {
		return nil, err
	}
	byKey, byID, byName := map[string]models.Service{}, map[string]models.Service{}, map[string][]models.Service{}
	for _, svc := range all {
		if svc.Source == models.SourceFile {
			byKey[svc.DiscoveryKey] = svc
		} else {
			byID[keyPrefix+svc.ID.String()] = svc
			byName[svc.Name] = append(byName[svc.Name], svc)
		}
	}

	wanted := map[string]bool{}
	for _, p := range planned {
		wanted[p.DiscoveryKey] = true
	}
	for key, svc := range byKey {
		if !wanted[key] {
			// It may have got an id, or lost it
			byName[svc.Name] = append(byName[svc.Name], svc)
		}
	}

	warnings := []string{}
	keep := map[uuid.UUID]bool{}
	for _, p := range planned {
		want := p.Service
		id, warning := agents.find(p.agent)
		if p.agent == "" && !builtin {
			warning = "nobody checks it, because BUILTIN_CHECKS is false; name an agent"
		}
		if warning != "" {
			warnings = append(warnings, fmt.Sprintf("service %q: %s", want.Name, warning))
		} else if id == uuid.Nil {
			return nil, errNoAgentYet
		} else {
			want.AgentID = &id
		}
		places := []uuid.UUID{}
		for _, name := range p.alsoFrom {
			id, warning := agents.find(strings.TrimSpace(name))
			if warning != "" {
				warnings = append(warnings, fmt.Sprintf("service %q, also_from: %s", want.Name, strings.TrimSuffix(warning, ", so nobody checks it")))
				continue
			}
			places = append(places, id)
		}
		if want.AlsoFrom, err = services.CheckPlaces(tx, want.Type, want.AgentID, places); err != nil {
			// Such as an agent that can't send pings: it may be able to later
			warnings = append(warnings, fmt.Sprintf("service %q: %v", want.Name, err))
			want.AlsoFrom = models.UUIDArray{}
		}

		have, known := byKey[want.DiscoveryKey]
		if !known {
			// One that was there before keeps its history
			if have, known = byID[want.DiscoveryKey]; !known && len(byName[want.Name]) == 1 {
				have, known = byName[want.Name][0], true
			}
		}
		if known && have.Source == models.SourceManual {
			log.Printf("📄 %q is now set up in the file", have.Name)
		}
		delete(byName, want.Name)
		if !known {
			if want.Type == services.Heartbeat && want.PingKey == "" {
				if want.PingKey, err = services.NewPingKey(); err != nil {
					return nil, err
				}
			}
			if err := tx.Create(&want).Error; err != nil {
				return nil, err
			}
			keep[want.ID] = true
			continue
		}
		keep[have.ID] = true
		updates, err := differences(have, want)
		if err != nil {
			return nil, err
		}
		if len(updates) > 0 {
			if err := services.ChangeService(tx, have, updates, now); err != nil {
				return nil, err
			}
		}
	}

	var gone []uuid.UUID
	for _, svc := range byKey {
		if !keep[svc.ID] {
			gone = append(gone, svc.ID)
			log.Printf("📄 %q is not in the file any more, so it is removed", svc.Name)
		}
	}
	if len(gone) > 0 {
		return warnings, services.RemoveServices(tx, gone)
	}
	return warnings, nil
}

// differences returns the columns that the file changes
func differences(have, want models.Service) (map[string]interface{}, error) {
	updates := map[string]interface{}{}
	set := func(column string, differs bool, value interface{}) {
		if differs {
			updates[column] = value
		}
	}
	set("source", have.Source != want.Source, want.Source)
	set("discovery_key", have.DiscoveryKey != want.DiscoveryKey, want.DiscoveryKey)
	set("name", have.Name != want.Name, want.Name)
	set("group_name", have.GroupName != want.GroupName, want.GroupName)
	set("is_public", have.IsPublic != want.IsPublic, want.IsPublic)
	set("type", have.Type != want.Type, want.Type)
	set("url", have.URL != want.URL, want.URL)
	set("check_interval", have.CheckInterval != want.CheckInterval, want.CheckInterval)
	set("timeout", have.Timeout != want.Timeout, want.Timeout)
	set("retries", have.Retries != want.Retries, want.Retries)
	set("failure_threshold", have.FailureThreshold != want.FailureThreshold, want.FailureThreshold)
	set("expect_text", have.ExpectText != want.ExpectText, want.ExpectText)
	set("status_codes", have.StatusCodes != want.StatusCodes, want.StatusCodes)
	set("headers", !maps.Equal(have.Headers, want.Headers), want.Headers)
	set("dns_record", have.DNSRecord != want.DNSRecord, want.DNSRecord)
	set("slow_ms", have.SlowMs != want.SlowMs, want.SlowMs)
	set("also_from", !slices.Equal(have.AlsoFrom, want.AlsoFrom), want.AlsoFrom)
	set("job_every", have.JobEvery != want.JobEvery, want.JobEvery)
	set("job_grace", have.JobGrace != want.JobGrace, want.JobGrace)

	if want.Type == services.Heartbeat {
		key := want.PingKey
		if key == "" {
			key = have.PingKey
		}
		if key == "" {
			var err error
			if key, err = services.NewPingKey(); err != nil {
				return nil, err
			}
		}
		set("ping_key", have.PingKey != key, key)
	}

	switch {
	case want.AgentID == nil && have.AgentID == nil:
	case want.AgentID == nil:
		updates["agent_id"], updates["status"] = nil, "unknown"
	case have.AgentID == nil || *have.AgentID != *want.AgentID:
		updates["agent_id"], updates["status"] = *want.AgentID, "unknown"
	}
	return updates, nil
}

// agentList finds agents by what the file calls them
type agentList []models.Agent

func loadAgents(tx *gorm.DB) (agentList, error) {
	var agents agentList
	err := tx.Find(&agents).Error
	return agents, err
}

// find returns the ID of an agent: the built-in one without a name. It is
// uuid.Nil while there is no built-in one. The warning says why another one
// can't be found.
func (l agentList) find(name string) (id uuid.UUID, warning string) {
	for _, a := range l {
		if a.ID.String() == name || (name == "" && a.BuiltIn) {
			return a.ID, ""
		}
	}
	if name == "" {
		return uuid.Nil, ""
	}
	for _, a := range l {
		if a.Name != name {
			continue
		}
		if id != uuid.Nil {
			return uuid.Nil, fmt.Sprintf("several agents are called %q; use the ID of one, from GET /api/admin/agents", name)
		}
		id = a.ID
	}
	if id == uuid.Nil {
		return uuid.Nil, fmt.Sprintf("there is no agent %q yet, so nobody checks it", name)
	}
	return id, ""
}

// onlyServices finds the services that a channel is limited to, by what the
// file calls them. Several can have the same name in the admin: it then hears
// about all of them. One that isn't there is a warning. When none is, the
// channel keeps an ID that no service has, because an empty list would let it
// hear about everything.
func onlyServices(tx *gorm.DB, channel string, names []string) (ids models.UUIDArray, warnings []string, err error) {
	ids = models.UUIDArray{}
	if len(names) == 0 {
		return ids, nil, nil
	}
	var svcs []models.Service
	if err := tx.Select("id", "name", "discovery_key").Order("name, id").Find(&svcs).Error; err != nil {
		return nil, nil, err
	}
	for _, name := range names {
		found := false
		for _, svc := range svcs {
			if svc.Name != name && svc.ID.String() != name && svc.DiscoveryKey != keyPrefix+name {
				continue
			}
			found = true
			if !slices.Contains(ids, svc.ID) {
				ids = append(ids, svc.ID)
			}
		}
		if !found {
			warnings = append(warnings, fmt.Sprintf("alert %q, only_services: there is no service %q", channel, name))
		}
	}
	if len(ids) == 0 {
		ids = append(ids, uuid.Nil)
	}
	return ids, warnings, nil
}

func applyChannels(tx *gorm.DB, planned []plannedChannel) (warnings []string, err error) {
	var all []models.NotificationChannel
	if err := tx.Order("created_at").Find(&all).Error; err != nil {
		return nil, err
	}
	find := func(source, name string) *models.NotificationChannel {
		for i := range all {
			if all[i].Source == source && all[i].Name == name {
				return &all[i]
			}
		}
		return nil
	}
	keep := map[uuid.UUID]bool{}
	for _, p := range planned {
		want := p.NotificationChannel
		only, missing, err := onlyServices(tx, want.Name, p.services)
		if err != nil {
			return nil, err
		}
		want.OnlyServices, warnings = only, append(warnings, missing...)
		have := find(models.SourceFile, want.Name)
		if have == nil {
			have = find(models.SourceManual, want.Name)
		}
		if have == nil {
			want.ID = uuid.New()
			if err := tx.Create(&want).Error; err != nil {
				return nil, err
			}
			continue
		}
		keep[have.ID] = true
		if have.Source == want.Source && have.Type == want.Type && have.Enabled == want.Enabled && sameConfig(have.Config, want.Config) &&
			slices.Equal(have.OnlyGroups, want.OnlyGroups) && slices.Equal(have.OnlyServices, want.OnlyServices) {
			continue
		}
		if err := tx.Model(&models.NotificationChannel{}).Where("id = ?", have.ID).Updates(map[string]interface{}{
			"source": want.Source, "type": want.Type, "enabled": want.Enabled, "config": want.Config,
			"only_groups": want.OnlyGroups, "only_services": want.OnlyServices,
		}).Error; err != nil {
			return nil, err
		}
	}
	for _, channel := range all {
		if channel.Source == models.SourceFile && !keep[channel.ID] {
			log.Printf("📄 Alert channel %q is not in the file any more, so it is removed", channel.Name)
			if err := tx.Delete(&models.NotificationChannel{}, "id = ?", channel.ID).Error; err != nil {
				return nil, err
			}
		}
	}
	return warnings, nil
}

// sameConfig compares configs the way they are stored, where 587 and 587.0
// are the same
func sameConfig(a, b models.JSON) bool {
	left, errA := json.Marshal(a)
	right, errB := json.Marshal(b)
	return errA == nil && errB == nil && string(left) == string(right)
}

// Release gives everything that came from a file back to the admin. It is for
// a server that has no file any more.
func Release(db *gorm.DB) error {
	return db.Transaction(func(tx *gorm.DB) error {
		if err := releaseServices(tx); err != nil {
			return err
		}
		return releaseChannels(tx)
	})
}

func releaseServices(tx *gorm.DB) error {
	return tx.Model(&models.Service{}).Where("source = ?", models.SourceFile).
		Updates(map[string]interface{}{"source": models.SourceManual, "discovery_key": ""}).Error
}

func releaseChannels(tx *gorm.DB) error {
	return tx.Model(&models.NotificationChannel{}).Where("source = ?", models.SourceFile).
		Update("source", models.SourceManual).Error
}
