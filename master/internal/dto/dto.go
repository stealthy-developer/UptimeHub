package dto

import (
	"time"

	"github.com/google/uuid"

	"github.com/stealthy-developer/UptimeHub/master/internal/models"
	"github.com/stealthy-developer/UptimeHub/master/internal/notifier"
	"github.com/stealthy-developer/UptimeHub/master/internal/setup"
	"github.com/stealthy-developer/UptimeHub/master/internal/statuscopy"
	"github.com/stealthy-developer/UptimeHub/master/internal/visitors"
)

// ─── Agent DTOs ─────────────────────────────────────────────────────

type AgentRegisterRequest struct {
	Name string `json:"name" binding:"required"`
	// ClusterID tells clusters apart when their agents use the same name
	ClusterID string                 `json:"cluster_id" binding:"max=64"`
	Metadata  map[string]interface{} `json:"metadata"`
}

type AgentRegisterResponse struct {
	AgentID uuid.UUID `json:"agent_id"`
	Token   string    `json:"token"`
}

type CheckResultItem struct {
	ServiceID    uuid.UUID `json:"service_id" binding:"required"`
	URL          string    `json:"url"`
	StatusCode   int       `json:"status_code"`
	ResponseTime int       `json:"response_time_ms"`
	IsUp         bool      `json:"is_up"`
	ErrorMessage string    `json:"error_message"`
	CheckedAt    time.Time `json:"checked_at" binding:"required"`
	// CertExpiresAt is when the TLS certificate runs out, for https
	CertExpiresAt *time.Time `json:"cert_expires_at"`
}

type AgentStatusRequest struct {
	Results []CheckResultItem `json:"results" binding:"required,dive"`
}

type AgentStatusResponse struct {
	Received int `json:"received"`
	// Rejected counts results for services that are not assigned to the
	// reporting agent; they are dropped.
	Rejected int `json:"rejected,omitempty"`
}

type AgentConfigResponse struct {
	Services     []ServiceConfig `json:"services"`
	GlobalConfig GlobalConfig    `json:"global_config"`
}

type ServiceConfig struct {
	ID               uuid.UUID `json:"id"`
	Type             string    `json:"type"`
	URL              string    `json:"url"`
	CheckInterval    int       `json:"check_interval"`
	Timeout          int       `json:"timeout"`
	Retries          int       `json:"retries"`
	FailureThreshold int       `json:"failure_threshold"`

	// For http, see checker.Target; agents before 0.10 don't know these
	Text        string            `json:"text,omitempty"`
	StatusCodes string            `json:"status_codes,omitempty"`
	Headers     map[string]string `json:"headers,omitempty"`

	Record string `json:"record,omitempty"` // for dns
}

type GlobalConfig struct {
	DefaultInterval int `json:"default_interval"`
	DefaultTimeout  int `json:"default_timeout"`
}

type AgentHeartbeatRequest struct {
	Metadata map[string]interface{} `json:"metadata"`
}

type DiscoveredServiceItem struct {
	Key       string `json:"key" binding:"required"` // stable identity, e.g. "svc/default/my-api"
	Name      string `json:"name" binding:"required"`
	Namespace string `json:"namespace"`
	Type      string `json:"type" binding:"omitempty,oneof=http tcp"` // empty means http
	URL       string `json:"url" binding:"required"`
	// What the annotations in the cluster ask for; left out when they don't
	Title    *string `json:"title" binding:"omitempty,min=1,max=255"`
	Group    *string `json:"group" binding:"omitempty,max=255"`
	Interval *int    `json:"interval" binding:"omitempty,min=5,max=86400"` // seconds
	Public   *bool   `json:"public"`
	// Release is what runs behind it, when the agent may look (WATCH_CHANGES)
	Release *DiscoveredRelease `json:"release"`
}

// DiscoveredRelease is the workload behind a discovered service
type DiscoveredRelease struct {
	Version string `json:"version"` // its images
	Setup   string `json:"setup"`   // changes with the rest of the pod template
	Started string `json:"started"` // changes with kubectl rollout restart
}

type AgentDiscoveryRequest struct {
	// Complete indicates the list is the agent's full view of the cluster,
	// allowing the master to prune discovered services that no longer exist.
	Complete bool                    `json:"complete"`
	Services []DiscoveredServiceItem `json:"services" binding:"dive"`
}

type AgentDiscoveryResponse struct {
	Created int `json:"created"`
	Updated int `json:"updated"`
	Pruned  int `json:"pruned"`
}

// ─── Admin DTOs ─────────────────────────────────────────────────────

type CreateAgentGroupRequest struct {
	Name string `json:"name" binding:"required"`
}

type AgentGroupResponse struct {
	ID        uuid.UUID `json:"id"`
	Name      string    `json:"name"`
	Token     string    `json:"token,omitempty"` // Only returned on creation
	CreatedAt time.Time `json:"created_at"`
}

type AdminLoginRequest struct {
	Email    string `json:"email" binding:"required,email"`
	Password string `json:"password" binding:"required"`
	// Cookie keeps the session in a cookie that scripts can't read, and out
	// of the answer. The admin pages ask for that.
	Cookie bool `json:"cookie"`
}

type AdminLoginResponse struct {
	Token string `json:"token,omitempty"` // left out when the session is in a cookie
	Name  string `json:"name"`
	Email string `json:"email"`
	Role  string `json:"role"`
}

// SignInOptions are the ways to sign in
type SignInOptions struct {
	SSO      string `json:"sso"` // what to call it on the button; empty without single sign-on
	Password bool   `json:"password"`
}

type AdminUserResponse struct {
	ID        uuid.UUID `json:"id"`
	Email     string    `json:"email"`
	Name      string    `json:"name"`
	Role      string    `json:"role"`
	SSO       bool      `json:"sso"`          // signs in with single sign-on
	Password  bool      `json:"has_password"` // can sign in with a password
	CreatedAt time.Time `json:"created_at"`
}

// MeResponse is the signed-in user, and the version of the server for the pages
type MeResponse struct {
	AdminUserResponse
	Version string `json:"version"`
}

type ChangePasswordRequest struct {
	CurrentPassword string `json:"current_password" binding:"required"`
	NewPassword     string `json:"new_password" binding:"required"`
}

type ChangePasswordResponse struct {
	Message string `json:"message"`
	// Token replaces the caller's token; other sessions are signed out. Left
	// out when the session is in a cookie, which is replaced too.
	Token string `json:"token,omitempty"`
}

type CreateUserRequest struct {
	Email    string `json:"email" binding:"required,email"`
	Name     string `json:"name"`
	Role     string `json:"role" binding:"required,oneof=admin viewer"`
	Password string `json:"password" binding:"required"`
}

type UpdateUserRequest struct {
	Name *string `json:"name"`
	Role *string `json:"role" binding:"omitempty,oneof=admin viewer"`
	// Password sets a new password for the user and signs out their sessions
	Password *string `json:"password"`
}

type CreateAPIKeyRequest struct {
	Name string `json:"name" binding:"required,max=100"`
	Role string `json:"role" binding:"required,oneof=admin viewer"`
	// ExpiresInDays is how long the key works; 0 for as long as it exists
	ExpiresInDays int `json:"expires_in_days" binding:"min=0,max=3650"`
}

type APIKeyResponse struct {
	models.APIKey
	CreatedBy string `json:"created_by"`
	// Token is the key itself, only returned when it is made
	Token string `json:"token,omitempty"`
}

// SiteResponse is how the status page looks
type SiteResponse struct {
	models.Site
	LogoURL string `json:"logo_url"` // empty without a logo
	CopyURL string `json:"copy_url"` // of the copy that outlives this server; empty without one
	Emails  bool   `json:"emails"`   // visitors can get news by email
	InFile  bool   `json:"in_file"`  // set up in CONFIG_FILE, so the admin can't change it
}

// ConfigFileResponse tells what became of CONFIG_FILE
type ConfigFileResponse struct {
	Enabled bool `json:"enabled"`
	*setup.State
}

// SubscribeRequest is somebody who wants news by email
type SubscribeRequest struct {
	Email string `json:"email" binding:"required,max=300"`
	// Language of the page they are on, such as de
	Language string `json:"language" binding:"max=20"`
}

// SubscriberToken is what the links in those emails carry
type SubscriberToken struct {
	Token string `json:"token" binding:"required,max=100"`
}

// SubscribersResponse tells who gets news by email, and how sending it goes
type SubscribersResponse struct {
	Enabled bool `json:"enabled"`
	*visitors.State
	Subscribers []models.Subscriber `json:"subscribers"` // empty for viewers
}

// StatusCopyResponse tells how copying the status page goes
type StatusCopyResponse struct {
	Enabled bool `json:"enabled"`
	*statuscopy.State
}

type UpdateSiteRequest struct {
	Title       *string `json:"title"`
	Description *string `json:"description"`
	Homepage    *string `json:"homepage"`
	Color       *string `json:"color"`

	ResponseTimes *bool   `json:"response_times"`
	Language      *string `json:"language"`
}

type CreateServiceRequest struct {
	Name    string     `json:"name" binding:"required,max=255"`
	Type    string     `json:"type" binding:"required,oneof=http tcp dns ping container heartbeat"`
	URL     string     `json:"url" binding:"max=2048"` // see services.ValidateAddress
	AgentID *uuid.UUID `json:"agent_id"`
	// AlsoFrom are more agents that check it, see services.CheckPlaces
	AlsoFrom []uuid.UUID `json:"also_from"`
	// For a scheduled job, in seconds: how often it runs and how late it may be
	JobEvery int `json:"job_every"`
	JobGrace int `json:"job_grace"`
	// 0 takes the default
	CheckInterval    int    `json:"check_interval" binding:"min=0,max=86400"`
	Timeout          int    `json:"timeout" binding:"min=0,max=300"`
	Retries          int    `json:"retries" binding:"min=0,max=10"`
	FailureThreshold int    `json:"failure_threshold" binding:"min=0,max=100"`
	IsPublic         bool   `json:"is_public"`
	GroupName        string `json:"group_name" binding:"max=255"`
	// What the answer must look like, and from when on it is slow, see
	// services.ValidateChecks
	ExpectText  string            `json:"expect_text"`
	StatusCodes string            `json:"status_codes"`
	Headers     map[string]string `json:"headers"`
	SlowMs      int               `json:"slow_ms"`
	// DNSRecord is for the type dns; ExpectText is then what it must say
	DNSRecord string `json:"dns_record"`
}

type UpdateServiceRequest struct {
	// AgentID moves a manual service to another agent
	AgentID *uuid.UUID `json:"agent_id"`
	// AlsoFrom replaces the other agents that check it
	AlsoFrom         *[]uuid.UUID `json:"also_from"`
	Name             *string      `json:"name" binding:"omitempty,min=1,max=255"`
	Type             *string      `json:"type" binding:"omitempty,oneof=http tcp dns ping container heartbeat"`
	URL              *string      `json:"url" binding:"omitempty,max=2048"`
	JobEvery         *int         `json:"job_every"`
	JobGrace         *int         `json:"job_grace"`
	CheckInterval    *int         `json:"check_interval" binding:"omitempty,min=1,max=86400"`
	Timeout          *int         `json:"timeout" binding:"omitempty,min=1,max=300"`
	Retries          *int         `json:"retries" binding:"omitempty,min=0,max=10"`
	FailureThreshold *int         `json:"failure_threshold" binding:"omitempty,min=1,max=100"`
	IsPublic         *bool        `json:"is_public"`
	GroupName        *string      `json:"group_name" binding:"omitempty,max=255"`
	ExpectText       *string      `json:"expect_text"`
	StatusCodes      *string      `json:"status_codes"`
	// Headers replaces all of them. A value of null keeps the one there is,
	// which the API never tells.
	Headers   *map[string]*string `json:"headers"`
	SlowMs    *int                `json:"slow_ms"`
	DNSRecord *string             `json:"dns_record"`
}

// ChangeServicesRequest changes or deletes several services at once. What a
// service doesn't have, such as the interval of a scheduled job, is left out
// for it.
type ChangeServicesRequest struct {
	IDs    []uuid.UUID `json:"ids" binding:"required,min=1,max=1000"`
	Delete bool        `json:"delete"`

	AgentID          *uuid.UUID   `json:"agent_id"`
	AlsoFrom         *[]uuid.UUID `json:"also_from"`
	CheckInterval    *int         `json:"check_interval" binding:"omitempty,min=1,max=86400"`
	Timeout          *int         `json:"timeout" binding:"omitempty,min=1,max=300"`
	Retries          *int         `json:"retries" binding:"omitempty,min=0,max=10"`
	FailureThreshold *int         `json:"failure_threshold" binding:"omitempty,min=1,max=100"`
	IsPublic         *bool        `json:"is_public"`
	GroupName        *string      `json:"group_name" binding:"omitempty,max=255"`
}

// ChangeServicesResponse tells how many services were changed or deleted
type ChangeServicesResponse struct {
	Changed int `json:"changed"`
	Deleted int `json:"deleted"`
}

// ServiceResponse is a service that was just saved
type ServiceResponse struct {
	models.Service
	PingPath string `json:"ping_path,omitempty"` // what a scheduled job calls
}

// ServiceDetail is what the admin UI's page of one service shows
type ServiceDetail struct {
	Service   models.Service    `json:"service"`
	PingPath  string            `json:"ping_path,omitempty"` // for admins: what a scheduled job calls
	LastCheck *CheckDetail      `json:"last_check"`          // null until the first check
	Failures  []CheckDetail     `json:"failures"`            // of the last 7 days, newest first
	Uptime    ServiceUptime     `json:"uptime"`
	Hours     int               `json:"hours"`        // time range of points
	StepSecs  int               `json:"step_seconds"` // time one point covers
	Points    []CheckPoint      `json:"points"`       // steps without checks are left out
	Incidents []models.Incident `json:"incidents"`    // newest first
	Changes   []models.Change   `json:"changes"`      // newest first
	Domain    *models.Domain    `json:"domain"`       // null for one that nobody has to renew
	Places    []PlaceDetail     `json:"places"`       // empty when only one agent checks it
}

// PlaceDetail is what one of several agents sees of a service
type PlaceDetail struct {
	AgentID uuid.UUID `json:"agent_id"`
	Name    string    `json:"name"`
	BuiltIn bool      `json:"built_in"`
	// Check is null while the agent is offline or has nothing to say
	Check        *CheckDetail `json:"check"`
	FailingSince *time.Time   `json:"failing_since"`
}

// CheckDetail is one check with the reason it failed
type CheckDetail struct {
	CheckedAt    time.Time `json:"checked_at"`
	IsUp         bool      `json:"is_up"`
	StatusCode   int       `json:"status_code"`
	ResponseTime int       `json:"response_time_ms"`
	Reason       string    `json:"reason"` // short, without addresses
	Error        string    `json:"error"`  // as the agent reported it
}

// CheckPoint sums up the checks in one step of the response time chart
type CheckPoint struct {
	Start    time.Time `json:"start"`
	AvgMs    *int      `json:"avg_ms"` // null when every check failed
	MaxMs    *int      `json:"max_ms"`
	Checks   int       `json:"checks"`
	Failures int       `json:"failures"`
}

// ServiceUptime holds uptime percentages; null without data
type ServiceUptime struct {
	Day     *float64 `json:"day"`
	Week    *float64 `json:"week"`
	Month   *float64 `json:"month"`
	Quarter *float64 `json:"quarter"`
}

type CreateChannelRequest struct {
	Name    string                 `json:"name" binding:"required,max=255"`
	Type    string                 `json:"type"`
	Config  map[string]interface{} `json:"config"`
	Enabled *bool                  `json:"enabled"` // defaults to true
	// Groups and services that the channel hears about; everything without any
	OnlyGroups   []string    `json:"only_groups" binding:"max=1000"`
	OnlyServices []uuid.UUID `json:"only_services" binding:"max=1000"`
}

type UpdateChannelRequest struct {
	Name *string `json:"name" binding:"omitempty,min=1,max=255"`
	Type *string `json:"type"`
	// Config replaces all of it. A secret that is sent back masked is kept.
	Config  map[string]interface{} `json:"config"`
	Enabled *bool                  `json:"enabled"`
	// These replace the whole list. With both empty it hears about everything.
	OnlyGroups   *[]string    `json:"only_groups" binding:"omitempty,max=1000"`
	OnlyServices *[]uuid.UUID `json:"only_services" binding:"omitempty,max=1000"`
}

// DrillRequest picks the service whose outage is played
type DrillRequest struct {
	ServiceID uuid.UUID `json:"service_id" binding:"required"`
}

type DrillResponse struct {
	Service  string                 `json:"service"`
	Channels []notifier.DrillResult `json:"channels"`
	// How long it takes to notice a real outage of the service, in seconds
	NoticedFrom int `json:"noticed_from"`
	NoticedTo   int `json:"noticed_to"`
}

// AlertLogEntry is one alert that went out, or didn't
type AlertLogEntry struct {
	ID        uuid.UUID `json:"id"`
	Title     string    `json:"title"`
	Channel   string    `json:"channel"`
	Type      string    `json:"type"`
	Sent      bool      `json:"sent"`
	Error     string    `json:"error,omitempty"`
	CreatedAt time.Time `json:"created_at"`
}

type CreateIncidentRequest struct {
	ServiceID   *uuid.UUID `json:"service_id"`
	Title       string     `json:"title" binding:"required,max=500"`
	Description string     `json:"description"`
	Severity    string     `json:"severity" binding:"required,oneof=minor major critical"`
	Status      string     `json:"status" binding:"required,oneof=investigating identified monitoring resolved"`
}

type UpdateIncidentRequest struct {
	// News: these two go together
	Status  string `json:"status" binding:"omitempty,oneof=investigating identified monitoring resolved"`
	Message string `json:"message"`
	// Corrections
	Title       *string `json:"title" binding:"omitempty,min=1,max=500"`
	Description *string `json:"description"`
	Severity    *string `json:"severity" binding:"omitempty,oneof=minor major critical"`
}

type CreateMaintenanceRequest struct {
	Title          string      `json:"title" binding:"required,max=500"`
	Description    string      `json:"description"`
	ServiceIDs     []uuid.UUID `json:"service_ids"`
	ScheduledStart time.Time   `json:"scheduled_start" binding:"required"`
	ScheduledEnd   time.Time   `json:"scheduled_end" binding:"required"`
	// Repeats is empty, daily, weekly or monthly, by the clock of TimeZone,
	// such as Europe/Berlin
	Repeats  string `json:"repeats"`
	TimeZone string `json:"time_zone"`
}

type UpdateMaintenanceRequest struct {
	Title          *string      `json:"title" binding:"omitempty,min=1,max=500"`
	Description    *string      `json:"description"`
	ServiceIDs     *[]uuid.UUID `json:"service_ids"`
	ScheduledStart *time.Time   `json:"scheduled_start"`
	ScheduledEnd   *time.Time   `json:"scheduled_end"`
	Repeats        *string      `json:"repeats"`
	TimeZone       *string      `json:"time_zone"`
}

// ─── Public DTOs ────────────────────────────────────────────────────

type PublicServiceStatus struct {
	ID        uuid.UUID         `json:"id"`
	Name      string            `json:"name"`
	Status    string            `json:"status"`
	GroupName string            `json:"group_name"`
	UptimePct *float64          `json:"uptime_pct"` // null until there is data
	History   []UptimeDayStatus `json:"history,omitempty"`
	// ResponseMs is the average response time of the last 24 hours, and
	// ResponseTimes that of each of them, null without an answer. Both are
	// left out unless the status page is set to show them.
	ResponseMs    *int   `json:"response_ms,omitempty"`
	ResponseTimes []*int `json:"response_times,omitempty"`
}

// PublicIncident is the incident shape exposed on the public status page.
// It deliberately leaves out internal details such as service URLs, agent
// IDs and discovery keys.
type PublicIncident struct {
	ID          uuid.UUID              `json:"id"`
	ServiceID   *uuid.UUID             `json:"service_id"`
	Title       string                 `json:"title"`
	Description string                 `json:"description"`
	Status      string                 `json:"status"`
	Severity    string                 `json:"severity"`
	StartedAt   time.Time              `json:"started_at"`
	ResolvedAt  *time.Time             `json:"resolved_at"`
	Updates     []PublicIncidentUpdate `json:"updates"`
	// FailingSince is when the checks began to fail, before StartedAt
	FailingSince *time.Time        `json:"failing_since,omitempty"`
	Service      *PublicServiceRef `json:"service,omitempty"`
}

type PublicIncidentUpdate struct {
	ID        uuid.UUID `json:"id"`
	Status    string    `json:"status"`
	Message   string    `json:"message"`
	CreatedAt time.Time `json:"created_at"`
}

type PublicServiceRef struct {
	ID     uuid.UUID `json:"id"`
	Name   string    `json:"name"`
	Status string    `json:"status"`
}

type UptimeDayStatus struct {
	Date      string  `json:"date"`
	UptimePct float64 `json:"uptime_pct"`
	Status    string  `json:"status"` // up, down, degraded, partial
}

// ─── Generic Responses ──────────────────────────────────────────────

type ErrorResponse struct {
	Error   string `json:"error"`
	Message string `json:"message,omitempty"`
}

type SuccessResponse struct {
	Message string      `json:"message"`
	Data    interface{} `json:"data,omitempty"`
}
