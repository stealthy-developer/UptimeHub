package services

import (
	"context"
	"errors"
	"log"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/stealthy-developer/UptimeHub/checks/checker"
	"github.com/stealthy-developer/UptimeHub/checks/scheduler"
	"github.com/stealthy-developer/UptimeHub/master/internal/docker"
	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

// ContainerCheck is the type of service that is up while its container runs
// and its health check, if it has one, passes. Its URL is the container's name.
const ContainerCheck = "container"

const (
	dockerSync = 15 * time.Second // how often containers are listed
	// dockerGone is how long a watched container may be missing before its
	// service is removed. An update takes it away for a moment.
	dockerGone    = 10 * time.Minute
	dockerKeys    = "docker/"
	labelPrefix   = "uptimehub."
	composeName   = "com.docker.compose.service"
	composeGroup  = "com.docker.compose.project"
	dockerTimeout = 10 * time.Second
)

// Docker watches the containers of one Docker server: it checks container
// services, adds containers labelled uptimehub.enable=true as services, and
// knows which running ones nobody is watching.
type Docker struct {
	db     *gorm.DB
	client *docker.Client
	sync   time.Duration
	gone   time.Duration
	self   string // the host name, which is the ID of UptimeHub's own container
	wg     sync.WaitGroup

	missing map[string]time.Time // since when a watched container is gone
	failing bool                 // the last sync failed, so don't repeat the log line
}

// NewDocker creates a Docker for a server at host, in the form of DOCKER_HOST
func NewDocker(db *gorm.DB, host string) (*Docker, error) {
	client, err := docker.New(host)
	if err != nil {
		return nil, err
	}
	self, _ := os.Hostname()
	return &Docker{db: db, client: client, sync: dockerSync, gone: dockerGone, self: self, missing: map[string]time.Time{}}, nil
}

// Start looks for labelled containers until ctx is cancelled. agentID
// returns the built-in agent, which checks them.
func (d *Docker) Start(ctx context.Context, agentID func() uuid.UUID) {
	d.wg.Add(1)
	go func() {
		defer d.wg.Done()
		ticker := time.NewTicker(d.sync)
		defer ticker.Stop()
		for {
			id := agentID()
			if id == uuid.Nil { // not there yet on the very first start
				select {
				case <-ctx.Done():
					return
				case <-time.After(time.Second):
				}
				continue
			}
			err := d.discover(ctx, id, time.Now())
			if err != nil && !d.failing && ctx.Err() == nil {
				log.Printf("⚠️  Looking for Docker containers failed, trying again every %s: %v", d.sync, err)
			} else if err == nil && d.failing {
				log.Println("🐳 Docker is reachable again")
			}
			d.failing = err != nil

			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}()
	log.Println("🐳 Looking for Docker containers")
}

// Wait blocks until the search has stopped
func (d *Docker) Wait() { d.wg.Wait() }

// Check wraps next, which checks everything that isn't a container. d may be
// nil: container checks then fail and say why.
func (d *Docker) Check(next scheduler.CheckFunc) scheduler.CheckFunc {
	return func(ctx context.Context, t checker.Target) checker.CheckResult {
		if t.Type != ContainerCheck {
			return next(ctx, t)
		}
		return d.checkContainer(ctx, t)
	}
}

func (d *Docker) checkContainer(ctx context.Context, t checker.Target) checker.CheckResult {
	start := time.Now()
	result := checker.CheckResult{ServiceID: t.ServiceID, URL: t.URL, CheckedAt: start.UTC()}
	if d == nil {
		result.ErrorMessage = "Docker is not connected: set DOCKER_HOST"
		return result
	}
	timeout := t.Timeout
	if timeout <= 0 {
		timeout = dockerTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	state, err := d.client.State(ctx, t.URL)
	result.ResponseTime = int(time.Since(start).Milliseconds())
	switch {
	case errors.Is(err, docker.ErrNotFound):
		result.ErrorMessage = "Container not found"
	case err != nil:
		result.ErrorMessage = "Docker did not answer: " + err.Error()
	default:
		result.ErrorMessage = state.Problem()
	}
	result.IsUp = result.ErrorMessage == ""
	return result
}

// discover adds, updates and removes the services of labelled containers
func (d *Docker) discover(ctx context.Context, agentID uuid.UUID, now time.Time) error {
	containers, err := d.client.Containers(ctx)
	if err != nil {
		return err
	}
	var known []models.Service
	if err := d.db.Where("agent_id = ? AND source = 'discovered' AND discovery_key LIKE ?", agentID, dockerKeys+"%").Find(&known).Error; err != nil {
		return err
	}
	byKey := make(map[string]models.Service, len(known))
	for _, svc := range known {
		byKey[svc.DiscoveryKey] = svc
	}

	present := map[string]bool{}
	for _, c := range containers {
		if !labelTrue(c.Labels[labelPrefix+"enable"]) {
			continue
		}
		want := containerService(c)
		present[want.DiscoveryKey] = true
		have, found := byKey[want.DiscoveryKey]
		if !found {
			want.AgentID = &agentID
			if err := d.db.Create(&want).Error; err != nil {
				return err
			}
			log.Printf("🐳 Found container %s", c.Name)
			continue
		}
		// The rest can be changed in the admin UI, and stays that way
		if have.URL != want.URL || have.Type != want.Type {
			if err := d.db.Model(&have).Updates(map[string]interface{}{"url": want.URL, "type": want.Type}).Error; err != nil {
				return err
			}
		}
	}

	// Containers that lost their label are let go at once, missing ones later
	unlabelled := map[string]bool{}
	for _, c := range containers {
		unlabelled[dockerKeys+c.Name] = !present[dockerKeys+c.Name]
	}
	var remove []uuid.UUID
	for key, svc := range byKey {
		if present[key] {
			delete(d.missing, key)
			continue
		}
		since, ok := d.missing[key]
		if !ok {
			since = now
			d.missing[key] = now
		}
		if unlabelled[key] || now.Sub(since) >= d.gone {
			remove = append(remove, svc.ID)
			delete(d.missing, key)
			log.Printf("🐳 Container %s is gone; its service is removed", strings.TrimPrefix(key, dockerKeys))
		}
	}
	if len(remove) == 0 {
		return nil
	}
	return d.db.Transaction(func(tx *gorm.DB) error { return removeServices(tx, remove) })
}

// containerService returns the service a labelled container asks for
func containerService(c docker.Container) models.Service {
	label := func(name string) string { return strings.TrimSpace(c.Labels[labelPrefix+name]) }
	svc := models.Service{
		Name:         firstOf(label("name"), c.Labels[composeName], c.Name),
		GroupName:    firstOf(label("group"), c.Labels[composeGroup]),
		IsPublic:     labelTrue(label("public")),
		Type:         ContainerCheck,
		URL:          c.Name,
		Source:       "discovered",
		DiscoveryKey: dockerKeys + c.Name,
	}
	if seconds, err := strconv.Atoi(label("interval")); err == nil && seconds >= 5 {
		svc.CheckInterval = seconds
	}

	kind, address, port := label("type"), label("url"), label("port")
	switch {
	case address != "" && kind == "tcp":
		svc.Type, svc.URL = "tcp", address
	case address != "":
		svc.Type, svc.URL = "http", address
	case port != "" && kind == "tcp":
		svc.Type, svc.URL = "tcp", c.Name+":"+port
	case port != "":
		svc.Type, svc.URL = "http", "http://"+c.Name+":"+port+"/"+strings.TrimPrefix(label("path"), "/")
	}
	return svc
}

// UnwatchedContainer is a running container that no service checks
type UnwatchedContainer struct {
	Name  string `json:"name"`
	Title string `json:"title"` // what to call its service
	Group string `json:"group"`
	Image string `json:"image"`
	// Status is Docker's own description, such as "Up 2 hours (healthy)"
	Status string `json:"status"`
}

// Unwatched lists the running containers that no service checks, except
// UptimeHub's own and those labelled uptimehub.enable=false
func (d *Docker) Unwatched(ctx context.Context) ([]UnwatchedContainer, error) {
	containers, err := d.client.Containers(ctx)
	if err != nil {
		return nil, err
	}
	var svcs []models.Service
	if err := d.db.Select("type", "url").Find(&svcs).Error; err != nil {
		return nil, err
	}
	watched := map[string]bool{}
	for _, svc := range svcs {
		watched[hostOf(svc)] = true
	}

	out := []UnwatchedContainer{}
	for _, c := range containers {
		own := d.self != "" && strings.HasPrefix(c.ID, d.self)
		if c.State != "running" || c.Labels[labelPrefix+"enable"] != "" || own {
			continue
		}
		service := c.Labels[composeName]
		// Containers on one network reach each other by either name
		if watched[strings.ToLower(c.Name)] || (service != "" && watched[strings.ToLower(service)]) {
			continue
		}
		out = append(out, UnwatchedContainer{Name: c.Name, Title: firstOf(service, c.Name), Group: c.Labels[composeGroup], Image: c.Image, Status: c.Status})
	}
	return out, nil
}

// hostOf returns the host a service is checked at, or its container's name
func hostOf(svc models.Service) string {
	host := svc.URL
	switch svc.Type {
	case ContainerCheck:
	case "tcp":
		if i := strings.LastIndex(host, ":"); i >= 0 {
			host = host[:i]
		}
	default:
		if u, err := url.Parse(svc.URL); err == nil {
			host = u.Hostname()
		}
	}
	return strings.ToLower(host)
}

func labelTrue(value string) bool {
	on, _ := strconv.ParseBool(strings.TrimSpace(value))
	return on
}

func firstOf(values ...string) string {
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" {
			return v
		}
	}
	return ""
}
