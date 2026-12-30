package models

import (
	"fmt"
	"slices"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

// AgentGroup represents a cluster or group of worker agents
type AgentGroup struct {
	ID        uuid.UUID      `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	Name      string         `gorm:"size:255;not null;uniqueIndex:idx_agent_groups_name,where:deleted_at IS NULL" json:"name"`
	Token     string         `gorm:"size:512;not null;uniqueIndex" json:"-"` // SHA-256 digest, see security.HashToken
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	DeletedAt gorm.DeletedAt `gorm:"index" json:"-"`
	Agents    []Agent        `gorm:"foreignKey:AgentGroupID" json:"agents,omitempty"`
}

// Agent represents a registered worker agent running in a Kubernetes cluster,
// or the master's built-in checks
type Agent struct {
	ID            uuid.UUID      `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	AgentGroupID  *uuid.UUID     `gorm:"type:uuid;index" json:"agent_group_id"`
	Name          string         `gorm:"size:255;not null" json:"name"`
	ClusterID     string         `gorm:"size:64;not null;default:''" json:"cluster_id"` // identifies the Kubernetes cluster; empty if unknown
	Token         string         `gorm:"size:512;not null;uniqueIndex" json:"-"`        // SHA-256 digest, see security.HashToken
	Status        string         `gorm:"size:20;default:'pending'" json:"status"`       // pending, active, inactive
	LastHeartbeat *time.Time     `json:"last_heartbeat"`
	Metadata      JSON           `gorm:"type:jsonb;default:'{}'" json:"metadata"`
	BuiltIn       bool           `gorm:"not null" json:"built_in"` // the master's own checks, see services.BuiltinChecks
	CreatedAt     time.Time      `json:"created_at"`
	UpdatedAt     time.Time      `json:"updated_at"`
	DeletedAt     gorm.DeletedAt `gorm:"index" json:"-"`
	AgentGroup    *AgentGroup    `gorm:"foreignKey:AgentGroupID" json:"group,omitempty"`
	Services      []Service      `gorm:"foreignKey:AgentID" json:"services,omitempty"`
}

// Service represents a monitored endpoint
type Service struct {
	ID               uuid.UUID  `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	AgentID          *uuid.UUID `gorm:"type:uuid;index" json:"agent_id"`
	Name             string     `gorm:"size:255;not null" json:"name"`
	Type             string     `gorm:"size:50;not null;default:'http'" json:"type"`
	URL              string     `gorm:"size:2048;not null" json:"url"`
	CheckInterval    int        `gorm:"default:30" json:"check_interval"` // seconds
	Timeout          int        `gorm:"default:10" json:"timeout"`        // seconds
	Retries          int        `gorm:"default:3" json:"retries"`
	FailureThreshold int        `gorm:"default:3" json:"failure_threshold"`
	Status           string     `gorm:"size:20;default:'unknown'" json:"status"` // up, down, degraded, unknown
	// No gorm default: GORM would replace an explicit false with it
	IsPublic  bool   `gorm:"not null" json:"is_public"`
	GroupName string `gorm:"size:255" json:"group_name"`
	Source    string `gorm:"size:20;not null;default:'manual'" json:"source"` // manual, discovered, file
	// DiscoveryKey is what a discovered service is recognized by, or one from
	// the file
	DiscoveryKey string `gorm:"size:512;index" json:"discovery_key,omitempty"`
	// Annotated holds what the annotations in the cluster asked for the last
	// time, see services.ApplyAnnotations
	Annotated string `gorm:"type:text;not null;default:''" json:"-"`
	// Version is what runs behind the service, such as its image. Empty when
	// nobody can tell. ReleaseState holds the parts that are compared to notice
	// restarts, see services.Release.
	Version      string `gorm:"type:text;not null;default:''" json:"version,omitempty"`
	ReleaseState string `gorm:"type:text;not null;default:''" json:"-"`
	// CertExpiresAt is when the TLS certificate runs out, for https addresses
	CertExpiresAt *time.Time `json:"cert_expires_at,omitempty"`
	// CertWarned is the number of days of the last warning about it, 0 for none
	CertWarned int `gorm:"not null;default:0" json:"-"`

	// What the answer of a website has to look like, see checker.Target: a
	// text on the page, and the status codes that count as up
	ExpectText  string `gorm:"type:text;not null" json:"expect_text"`
	StatusCodes string `gorm:"type:text;not null" json:"status_codes"`
	// Headers are sent with the check. They may hold keys, so the API only
	// tells their names.
	Headers     StringMap `gorm:"type:jsonb;not null" json:"-"`
	HeaderNames []string  `gorm:"-" json:"header_names,omitempty"`
	// DNSRecord is the type of record that a service of the type dns looks up;
	// ExpectText is then what the record must say
	DNSRecord string `gorm:"column:dns_record;type:text;not null" json:"dns_record,omitempty"`
	// SlowMs is the response time from which on the service is slow, 0 for
	// never. SlowSince is empty while it isn't, and SlowWarnedAt while nobody
	// was told, see services.SlowWarnings.
	SlowMs       int        `gorm:"not null" json:"slow_ms"`
	SlowSince    *time.Time `json:"slow_since,omitempty"`
	SlowWarnedAt *time.Time `json:"-"`

	// AlsoFrom are more agents that check the same address, next to AgentID, see
	// services.CheckPlaces. FailingFrom are the names of those that can't reach
	// it, only filled in where services.AttachPlaces was called.
	AlsoFrom    UUIDArray `gorm:"type:uuid[];not null" json:"also_from"`
	FailingFrom []string  `gorm:"-" json:"failing_from,omitempty"`

	// The next ones are for scheduled jobs, see services.Heartbeat. JobEvery is
	// how often the job runs and JobGrace how late it may be, in seconds.
	JobEvery int `gorm:"not null;default:0" json:"job_every,omitempty"`
	JobGrace int `gorm:"not null;default:0" json:"job_grace,omitempty"`
	// PingKey is the secret part of the address that the job calls. Whoever
	// has it can only say that the job ran.
	PingKey string `gorm:"size:100;not null;default:''" json:"-"`
	// LastPingAt is when the job reported last, and LastPingProblem what went
	// wrong, as the job told it; empty when it said that all went well
	LastPingAt      *time.Time `json:"last_ping_at,omitempty"`
	LastPingProblem string     `gorm:"type:text;not null;default:''" json:"last_ping_problem,omitempty"`

	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	DeletedAt gorm.DeletedAt `gorm:"index" json:"-"`
	Agent     *Agent         `gorm:"foreignKey:AgentID" json:"agent,omitempty"`
}

// AfterFind fills in what the API tells about the headers
func (s *Service) AfterFind(*gorm.DB) error {
	s.HeaderNames = s.Headers.Names()
	return nil
}

// Where a service or an alert channel comes from
const (
	SourceManual     = "manual"
	SourceDiscovered = "discovered" // services only
	// SourceFile is CONFIG_FILE. What is in it can't be changed in the admin.
	SourceFile = "file"
)

// CheckResult stores an individual health check result
type CheckResult struct {
	ID           uuid.UUID `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	ServiceID    uuid.UUID `gorm:"type:uuid;not null;index:idx_check_service_time" json:"service_id"`
	AgentID      uuid.UUID `gorm:"type:uuid;not null" json:"agent_id"`
	StatusCode   int       `json:"status_code"`
	ResponseTime int       `json:"response_time_ms"` // milliseconds
	IsUp         bool      `gorm:"not null" json:"is_up"`
	ErrorMessage string    `gorm:"type:text" json:"error_message,omitempty"`
	CheckedAt    time.Time `gorm:"not null;index:idx_check_service_time" json:"checked_at"`
	CreatedAt    time.Time `json:"created_at"`

	// CertExpiresAt is kept with the service, not with every check
	CertExpiresAt *time.Time `gorm:"-" json:"-"`
}

// ServicePlace is the newest check of a service from one of several places,
// see services.CheckPlaces
type ServicePlace struct {
	ServiceID    uuid.UUID `gorm:"type:uuid;primaryKey"`
	AgentID      uuid.UUID `gorm:"type:uuid;primaryKey"`
	IsUp         bool      `gorm:"not null"`
	StatusCode   int       `gorm:"not null"`
	ResponseTime int       `gorm:"not null"` // milliseconds
	ErrorMessage string    `gorm:"type:text;not null"`
	CheckedAt    time.Time `gorm:"not null"` // by the agent's clock
	SeenAt       time.Time `gorm:"not null"` // when it arrived, by ours
	Failures     int       `gorm:"not null"` // in a row
	FailingSince *time.Time
	// WarnedAt is when people were told that this place can't reach the service
	// and others can; empty while they weren't
	WarnedAt *time.Time
}

// Change is something that happened to a service and may explain an outage:
// a new version, a restart, a new certificate or another address
type Change struct {
	ID         uuid.UUID `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	ServiceID  uuid.UUID `gorm:"type:uuid;not null" json:"service_id"`
	Kind       string    `gorm:"size:20;not null" json:"kind"` // version, restart, certificate, settings
	Summary    string    `gorm:"type:text;not null" json:"summary"`
	Times      int       `gorm:"not null;default:1" json:"times"` // more than 1 when it kept happening
	HappenedAt time.Time `gorm:"not null" json:"happened_at"`     // the last time
	CreatedAt  time.Time `json:"created_at"`
}

// Text is the summary, with how often it happened
func (c Change) Text() string {
	if c.Times > 1 {
		return fmt.Sprintf("%s (%d times)", c.Summary, c.Times)
	}
	return c.Summary
}

// CheckSummary adds up the checks of a service in 15 minutes. Check results
// are replaced by these once they are older than RAW_CHECK_DAYS.
type CheckSummary struct {
	ServiceID   uuid.UUID `gorm:"type:uuid;primaryKey" json:"service_id"`
	PeriodStart time.Time `gorm:"primaryKey" json:"period_start"`
	TotalMs     int64     `gorm:"not null" json:"total_ms"` // response times of the successful checks together
	Checks      int       `gorm:"not null" json:"checks"`
	Failures    int       `gorm:"not null" json:"failures"`
	MaxMs       *int      `json:"max_ms"` // slowest successful check
}

// UptimeAggregation stores hourly/daily uptime stats
type UptimeAggregation struct {
	ID            uuid.UUID `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	ServiceID     uuid.UUID `gorm:"type:uuid;not null;uniqueIndex:idx_agg_unique" json:"service_id"`
	PeriodStart   time.Time `gorm:"not null;uniqueIndex:idx_agg_unique" json:"period_start"`
	PeriodEnd     time.Time `gorm:"not null" json:"period_end"`
	PeriodType    string    `gorm:"size:10;not null;uniqueIndex:idx_agg_unique" json:"period_type"` // hourly, daily
	TotalChecks   int       `gorm:"default:0" json:"total_checks"`
	Successful    int       `gorm:"default:0" json:"successful"`
	UptimePct     float64   `gorm:"type:decimal(5,2)" json:"uptime_pct"`
	AvgResponseMs int       `json:"avg_response_ms"`
}

// Incident represents a service incident (auto or manual)
type Incident struct {
	ID          uuid.UUID        `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	ServiceID   *uuid.UUID       `gorm:"type:uuid;index" json:"service_id"`
	Title       string           `gorm:"size:500;not null" json:"title"`
	Description string           `gorm:"type:text" json:"description"`
	Status      string           `gorm:"size:20;default:'investigating'" json:"status"` // investigating, identified, monitoring, resolved
	Severity    string           `gorm:"size:20;default:'minor'" json:"severity"`       // minor, major, critical
	Cause       string           `gorm:"size:255;not null;default:''" json:"cause"`     // why the check failed, for admins and alerts only
	StartedAt   time.Time        `gorm:"default:now()" json:"started_at"`
	ResolvedAt  *time.Time       `json:"resolved_at"`
	IsManual    bool             `gorm:"default:false" json:"is_manual"`
	CreatedAt   time.Time        `json:"created_at"`
	UpdatedAt   time.Time        `json:"updated_at"`
	Updates     []IncidentUpdate `gorm:"foreignKey:IncidentID" json:"updates,omitempty"`
	Service     *Service         `gorm:"foreignKey:ServiceID" json:"service,omitempty"`

	// FailingSince is when the checks of the service began to fail. StartedAt
	// is later: when enough of them had failed to open the incident. Empty for
	// incidents opened by hand or by a version before 1.4.
	FailingSince *time.Time `json:"failing_since,omitempty"`

	// OutageID is the same for incidents that belong to one outage, which
	// people get one alert about. Empty for incidents opened by hand.
	OutageID *uuid.UUID `gorm:"type:uuid" json:"outage_id"`
	// AlertedAt and RecoveryAlertedAt are when people were told that the
	// service is down and back up; empty while that is still to be done
	AlertedAt         *time.Time `json:"-"`
	RecoveryAlertedAt *time.Time `json:"-"`

	// TakenBy is the name of who looks after it, empty while nobody does. Only
	// the team gets to see it.
	TakenBy string     `gorm:"type:text;not null" json:"taken_by,omitempty"`
	TakenAt *time.Time `json:"taken_at,omitempty"`
	// RemindedAt is when people last heard that nobody does, and Reminders how
	// often, see services.Reminders
	RemindedAt *time.Time `json:"-"`
	Reminders  int        `gorm:"not null" json:"-"`

	// Changes are what happened to the service just before, newest first
	Changes []Change `gorm:"-" json:"changes,omitempty"`
	// Link is a page for alerts that aren't about one service
	Link string `gorm:"-" json:"-"`
	// Drill marks the alerts of a fire drill
	Drill bool `gorm:"-" json:"-"`
}

// Began is when it began, as far as that is known
func (i Incident) Began() time.Time {
	if i.FailingSince != nil && i.FailingSince.Before(i.StartedAt) {
		return *i.FailingSince
	}
	return i.StartedAt
}

// IncidentUpdate represents a status update on an incident
type IncidentUpdate struct {
	ID         uuid.UUID `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	IncidentID uuid.UUID `gorm:"type:uuid;not null;index" json:"incident_id"`
	Status     string    `gorm:"size:20;not null" json:"status"`
	Message    string    `gorm:"type:text;not null" json:"message"`
	CreatedAt  time.Time `json:"created_at"`

	// MailedAt is when it was put in an email to the status page's visitors,
	// or left out of one; empty while that is still to be done
	MailedAt *time.Time `json:"-"`
}

// MaintenanceWindow represents a scheduled maintenance period
type MaintenanceWindow struct {
	ID             uuid.UUID `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	Title          string    `gorm:"size:500;not null" json:"title"`
	Description    string    `gorm:"type:text" json:"description"`
	ServiceIDs     UUIDArray `gorm:"type:uuid[]" json:"service_ids"`
	ScheduledStart time.Time `gorm:"not null" json:"scheduled_start"`
	ScheduledEnd   time.Time `gorm:"not null" json:"scheduled_end"`
	CreatedAt      time.Time `json:"created_at"`

	// Repeats is empty, daily, weekly or monthly. The times above are then the
	// present or the next ones, and services.RepeatMaintenance moves them on by
	// the clock of TimeZone. RepeatDay is the day of a monthly one, because
	// the 31st is the 30th in some months.
	Repeats   string `gorm:"type:text;not null" json:"repeats"`
	RepeatDay int    `gorm:"not null" json:"-"`
	TimeZone  string `gorm:"type:text;not null" json:"time_zone,omitempty"`
	// RepeatOf is set for a time that is over: the window it was one of. Such
	// a row only keeps that time out of the uptime.
	RepeatOf *uuid.UUID `gorm:"type:uuid" json:"-"`

	MailedAt *time.Time `json:"-"` // see IncidentUpdate.MailedAt
}

// Subscriber is a visitor of the status page who gets incident news by email.
// Unsubscribing deletes the row.
type Subscriber struct {
	ID    uuid.UUID `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	Email string    `gorm:"size:255;not null" json:"email"` // in lower case
	// Token is in the links of their emails, to confirm and to unsubscribe.
	// It can do nothing else, so it is kept as it is.
	Token       string     `gorm:"size:64;not null" json:"-"`
	ConfirmedAt *time.Time `json:"confirmed_at"`      // empty until they open the link in the first email
	AskedAt     time.Time  `gorm:"not null" json:"-"` // when they were last sent such a link
	// MailedAt is the time of the newest VisitorMail they were sent
	MailedAt *time.Time `json:"-"`
	// Failures counts emails in a row that the mail server refused
	Failures  int       `gorm:"not null;default:0" json:"failures"`
	CreatedAt time.Time `json:"created_at"`
	// Language is the one of the page where they signed up, such as de. Empty
	// is English, as for everybody who signed up before 1.3.
	Language string `gorm:"type:text;not null" json:"language"`
}

// VisitorMail is one email to all confirmed subscribers
type VisitorMail struct {
	ID        uuid.UUID  `gorm:"type:uuid;primaryKey;default:gen_random_uuid()"`
	Subject   string     `gorm:"type:text;not null"`
	Body      string     `gorm:"type:text;not null"`
	CreatedAt time.Time  `gorm:"not null"`
	DoneAt    *time.Time // when everybody had it
	// Subjects and Bodies are the same email in other languages, by their code.
	// They only have those that somebody reads.
	Subjects StringMap `gorm:"type:jsonb;not null"`
	Bodies   StringMap `gorm:"type:jsonb;not null"`
}

// AdminUser represents an admin dashboard user
type AdminUser struct {
	ID           uuid.UUID `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	Email        string    `gorm:"size:255;not null;uniqueIndex" json:"email"`
	PasswordHash string    `gorm:"size:255;not null" json:"-"`
	Name         string    `gorm:"size:255" json:"name"`
	Role         string    `gorm:"size:20;default:'admin'" json:"role"`
	TokenVersion int       `gorm:"not null;default:0" json:"-"` // bumped to sign out all sessions
	// SSOSubject is who they are at the single sign-on provider: its address
	// and their ID there. Empty for people who only have a password.
	SSOSubject string         `gorm:"column:sso_subject;type:text;not null;default:''" json:"-"`
	CreatedAt  time.Time      `json:"created_at"`
	UpdatedAt  time.Time      `json:"updated_at"`
	DeletedAt  gorm.DeletedAt `gorm:"index" json:"-"`
}

// APIKey lets a script or pipeline use the admin API. It never does more than
// the person who made it may do, and is deleted together with them.
type APIKey struct {
	ID         uuid.UUID  `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	Name       string     `gorm:"size:255;not null" json:"name"`
	Token      string     `gorm:"size:512;not null;uniqueIndex" json:"-"`  // SHA-256 digest, see security.HashToken
	Hint       string     `gorm:"size:20;not null;default:''" json:"hint"` // its first characters, to tell keys apart
	Role       string     `gorm:"size:20;not null" json:"role"`
	UserID     uuid.UUID  `gorm:"type:uuid;not null;index" json:"user_id"`
	ExpiresAt  *time.Time `json:"expires_at"` // null: never
	LastUsedAt *time.Time `json:"last_used_at"`
	CreatedAt  time.Time  `json:"created_at"`
	User       *AdminUser `gorm:"foreignKey:UserID" json:"-"`
}

// SiteID is the ID of the only Site row
const SiteID = 1

// Site is how the status page looks. Empty fields keep UptimeHub's own look.
type Site struct {
	ID          int    `gorm:"primaryKey;autoIncrement:false" json:"-"`
	Title       string `gorm:"size:255;not null;default:''" json:"title"`
	Description string `gorm:"type:text;not null;default:''" json:"description"`
	Homepage    string `gorm:"type:text;not null;default:''" json:"homepage"`
	Color       string `gorm:"size:20;not null;default:''" json:"color"` // such as #2563eb
	// ResponseTimes shows visitors how fast the public services answer
	ResponseTimes bool `gorm:"not null" json:"response_times"`
	// Language is one of services.Languages for everybody; empty shows visitors
	// the page in the language of their browser
	Language  string    `gorm:"type:text;not null" json:"language"`
	Logo      []byte    `gorm:"type:bytea" json:"-"`
	LogoType  string    `gorm:"size:50;not null;default:''" json:"-"` // its MIME type
	UpdatedAt time.Time `json:"-"`
}

// Domain is a registered name that services are reached at, see
// services.DomainWarnings
type Domain struct {
	Name      string     `gorm:"type:text;primaryKey" json:"name"`
	ExpiresAt *time.Time `json:"expires_at"` // nil when the registry doesn't tell
	Problem   string     `gorm:"type:text;not null" json:"problem"`
	LookedAt  *time.Time `json:"looked_at"`
	NextLook  time.Time  `gorm:"not null" json:"-"`
	Warned    int        `gorm:"not null" json:"-"` // days of the last warning, 0 for none
}

// NotificationChannel represents a destination for alerts (email, slack, etc.)
type NotificationChannel struct {
	ID        uuid.UUID      `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	Name      string         `gorm:"size:255;not null" json:"name"`
	Type      string         `gorm:"size:50;not null" json:"type"` // see notifier.KnownType
	Config    JSON           `gorm:"type:jsonb;default:'{}'" json:"config"`
	Enabled   bool           `gorm:"not null" json:"enabled"`                         // no gorm default, see Service.IsPublic
	Source    string         `gorm:"size:20;not null;default:'manual'" json:"source"` // manual, file
	CreatedAt time.Time      `json:"created_at"`
	UpdatedAt time.Time      `json:"updated_at"`
	DeletedAt gorm.DeletedAt `gorm:"index" json:"-"`

	// OnlyGroups and OnlyServices are what the channel hears about: services in
	// these groups, and these services. With neither it hears about everything.
	// A service that is deleted stays in the list, because a channel must not
	// start to hear about everything when its last one goes.
	OnlyGroups   StringList `gorm:"type:jsonb;not null" json:"only_groups"`
	OnlyServices UUIDArray  `gorm:"type:uuid[];not null" json:"only_services"`
}

// HearsEverything reports whether the channel isn't limited to some services
func (c NotificationChannel) HearsEverything() bool {
	return len(c.OnlyGroups) == 0 && len(c.OnlyServices) == 0
}

// Hears reports whether the channel hears about a service
func (c NotificationChannel) Hears(svc Service) bool {
	return c.HearsEverything() || slices.Contains(c.OnlyServices, svc.ID) ||
		(svc.GroupName != "" && slices.Contains(c.OnlyGroups, svc.GroupName))
}

// AlertLog tracks sent alerts
type AlertLog struct {
	ID         uuid.UUID            `gorm:"type:uuid;primaryKey;default:gen_random_uuid()" json:"id"`
	ChannelID  uuid.UUID            `gorm:"type:uuid;not null;index" json:"channel_id"`
	IncidentID uuid.UUID            `gorm:"type:uuid;not null;index" json:"incident_id"` // or the outage, or an alert no incident is stored for
	Title      string               `gorm:"type:text;not null;default:''" json:"title"`  // what the alert said, in one line
	Status     string               `gorm:"size:50;not null" json:"status"`              // sent, failed
	Error      string               `gorm:"type:text" json:"error,omitempty"`
	CreatedAt  time.Time            `json:"created_at"`
	Channel    *NotificationChannel `gorm:"foreignKey:ChannelID" json:"channel,omitempty"`
}
