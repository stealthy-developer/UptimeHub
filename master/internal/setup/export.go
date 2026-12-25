package setup

import (
	"regexp"
	"slices"
	"strings"
	"time"

	yaml "github.com/goccy/go-yaml"
	"github.com/google/uuid"
	"gorm.io/gorm"

	checks "github.com/stealthy-developer/UptimeHub/checks/checker"
	"github.com/stealthy-developer/UptimeHub/master/internal/models"
	"github.com/stealthy-developer/UptimeHub/master/internal/notifier"
	"github.com/stealthy-developer/UptimeHub/master/internal/services"
)

const exportNote = `# Services, alerts and the look of the status page, for CONFIG_FILE.
# How to use it: https://github.com/stealthy-developer/UptimeHub/blob/main/docs/config-file.md
#
# Services that agents and Docker find by themselves are not in here. Secrets
# are left out: give the server the environment variables in ${...}.

`

// Export writes what is set up now as a file to start with. Applying it
// changes nothing, because services and channels are recognized by their name.
func Export(db *gorm.DB) ([]byte, error) {
	var file File
	var site models.Site
	if err := db.Limit(1).Find(&site, "id = ?", models.SiteID).Error; err != nil {
		return nil, err
	}
	if look := (StatusPage{Title: literal(site.Title), Description: literal(site.Description), Homepage: literal(site.Homepage), Color: site.Color, ResponseTimes: site.ResponseTimes, Language: site.Language}); look != (StatusPage{}) {
		file.StatusPage = &look
	}

	agents, err := loadAgents(db)
	if err != nil {
		return nil, err
	}
	var svcs []models.Service
	if err := db.Where("source <> ?", models.SourceDiscovered).Order("group_name, name, created_at").Find(&svcs).Error; err != nil {
		return nil, err
	}
	names := map[string]int{}
	for _, svc := range svcs {
		names[svc.Name]++
	}
	for _, svc := range svcs {
		s := exportService(svc, agents)
		if names[svc.Name] > 1 && svc.Source == models.SourceManual {
			s.ID = svc.ID.String() // the file tells services apart by name
		}
		file.Services = append(file.Services, s)
	}

	var channels []models.NotificationChannel
	if err := db.Order("name, created_at").Find(&channels).Error; err != nil {
		return nil, err
	}
	// Channels can be limited to services that agents found too
	var all []models.Service
	if err := db.Select("id", "name").Find(&all).Error; err != nil {
		return nil, err
	}
	named := map[string]bool{}
	for _, channel := range channels {
		if named[channel.Name] {
			continue // the file takes the first; the other stays in the admin
		}
		named[channel.Name] = true
		file.Alerts = append(file.Alerts, exportChannel(channel, all))
	}

	data, err := yaml.MarshalWithOptions(file, yaml.IndentSequence(true))
	if err != nil {
		return nil, err
	}
	return append([]byte(exportNote), data...), nil
}

func exportService(svc models.Service, agents agentList) Service {
	s := Service{Name: svc.Name, Group: svc.GroupName, Public: svc.IsPublic}
	if id, ok := strings.CutPrefix(svc.DiscoveryKey, keyPrefix); ok && id != svc.Name {
		s.ID = id
	}
	switch svc.Type {
	case services.Heartbeat:
		s.Every, s.Grace = writeSeconds(svc.JobEvery), writeSeconds(svc.JobGrace)
		return s
	case services.ContainerCheck:
		s.Container = svc.URL
	case "tcp":
		s.TCP = literal(svc.URL)
	case checks.DNS:
		s.DNS, s.Record = literal(svc.URL), svc.DNSRecord
	case checks.Ping:
		s.Ping = literal(svc.URL)
	default:
		s.URL = literal(svc.URL)
	}
	if svc.AgentID != nil && svc.Type != services.ContainerCheck {
		for _, a := range agents {
			if a.ID == *svc.AgentID && !a.BuiltIn {
				s.Agent = agents.call(a)
			}
		}
	}
	for _, id := range svc.AlsoFrom {
		for _, a := range agents {
			if a.ID == id {
				s.AlsoFrom = append(s.AlsoFrom, agents.call(a))
			}
		}
	}
	s.Text = literal(svc.ExpectText)
	if svc.StatusCodes != "" {
		s.StatusCodes = svc.StatusCodes
	}
	for name := range svc.Headers {
		if s.Headers == nil {
			s.Headers = map[string]string{}
		}
		s.Headers[name] = variableFor("header", svc.Name, name)
	}
	if svc.SlowMs > 0 {
		s.Slow = (time.Duration(svc.SlowMs) * time.Millisecond).String()
	}
	// Only what isn't as usual
	if svc.CheckInterval != 30 {
		s.Interval = writeSeconds(svc.CheckInterval)
	}
	if svc.Timeout != 10 {
		s.Timeout = writeSeconds(svc.Timeout)
	}
	if svc.Retries != 3 {
		s.Retries = &svc.Retries
	}
	if svc.FailureThreshold != 3 {
		s.Failures = &svc.FailureThreshold
	}
	return s
}

// call returns the name of an agent, or its ID when others have that name too
func (l agentList) call(a models.Agent) string {
	if l.only(a.Name) {
		return a.Name
	}
	return a.ID.String()
}

// only reports whether just one agent has this name
func (l agentList) only(name string) bool {
	_, warning := l.find(name)
	return warning == ""
}

var notInVariable = regexp.MustCompile(`[^A-Z0-9]+`)

// variableFor returns the variable that stands for a secret in the file
func variableFor(names ...string) string {
	name := strings.ToUpper(strings.Join(names, "_"))
	return "${" + strings.Trim(notInVariable.ReplaceAllString(name, "_"), "_") + "}"
}

// exportChannel writes a channel. all are the services that there are.
func exportChannel(channel models.NotificationChannel, all []models.Service) Alert {
	a := Alert{Name: channel.Name, Type: channel.Type, Config: map[string]interface{}{}, OnlyGroups: channel.OnlyGroups}
	for _, id := range channel.OnlyServices {
		a.OnlyServices = append(a.OnlyServices, callService(id, all))
	}
	if !channel.Enabled {
		a.Enabled = &channel.Enabled
	}
	variable := func(names ...string) string {
		return variableFor(append([]string{"alert", channel.Name}, names...)...)
	}
	for name, value := range channel.Config {
		if text, ok := value.(string); ok && text == "" {
			continue
		}
		switch headers, isMap := value.(map[string]interface{}); {
		case slices.Contains(notifier.SecretFields[channel.Type], name):
			a.Config[name] = variable(name)
		case isMap && slices.Contains(notifier.SecretMaps[channel.Type], name):
			hidden := map[string]interface{}{}
			for header := range headers {
				hidden[header] = variable(name, header)
			}
			a.Config[name] = hidden
		default:
			if text, ok := value.(string); ok {
				value = literal(text)
			}
			a.Config[name] = value
		}
	}
	return a
}

// callService returns the name of a service, or its ID when others have that
// name too, and when it is gone
func callService(id uuid.UUID, all []models.Service) string {
	name, same := "", 0
	for _, svc := range all {
		if svc.ID == id {
			name = svc.Name
		}
	}
	for _, svc := range all {
		if svc.Name == name {
			same++
		}
	}
	if name == "" || same > 1 {
		return id.String()
	}
	return name
}

// literal keeps ${...} in a text from being taken for a variable
func literal(text string) string {
	return strings.ReplaceAll(text, "${", "$${")
}
