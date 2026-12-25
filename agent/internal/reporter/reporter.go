package reporter

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"sync"
	"time"

	"github.com/stealthy-developer/UptimeHub/checks/checker"
)

// ErrUnauthorized is returned when the master rejects the agent token, for
// example because the agent was deleted or the master's database was reset.
// The agent should register again.
var ErrUnauthorized = errors.New("master rejected the agent token")

// Reporter sends health check results to the Master server
type Reporter struct {
	client    *http.Client
	masterURL string

	mu    sync.RWMutex
	token string
}

// NewReporter creates a new Reporter
func NewReporter(masterURL, token string) *Reporter {
	return &Reporter{
		client: &http.Client{
			Timeout: 30 * time.Second,
		},
		masterURL: masterURL,
		token:     token,
	}
}

// SetToken updates the authentication token
func (r *Reporter) SetToken(token string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.token = token
}

// Token returns the current authentication token
func (r *Reporter) Token() string {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.token
}

// statusError turns a non-success response into an error, mapping 401 to
// ErrUnauthorized
func statusError(resp *http.Response) error {
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
	if resp.StatusCode == http.StatusUnauthorized {
		return fmt.Errorf("%w (status 401): %s", ErrUnauthorized, string(body))
	}
	return fmt.Errorf("master returned status %d: %s", resp.StatusCode, string(body))
}

// CheckResultPayload matches the Master's expected format
type CheckResultPayload struct {
	ServiceID    string    `json:"service_id"`
	URL          string    `json:"url"`
	StatusCode   int       `json:"status_code"`
	ResponseTime int       `json:"response_time_ms"`
	IsUp         bool      `json:"is_up"`
	ErrorMessage string    `json:"error_message,omitempty"`
	CheckedAt    time.Time `json:"checked_at"`

	CertExpiresAt *time.Time `json:"cert_expires_at,omitempty"`
}

// StatusRequest is the batch request body
type StatusRequest struct {
	Results []CheckResultPayload `json:"results"`
}

// ReportResults sends a batch of check results to the Master
func (r *Reporter) ReportResults(ctx context.Context, results []CheckResultPayload) error {
	body := StatusRequest{Results: results}

	data, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("failed to marshal results: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.masterURL+"/api/agent/status", bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+r.Token())

	resp, err := r.client.Do(req)
	if err != nil {
		return fmt.Errorf("failed to send results: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return statusError(resp)
	}

	log.Printf("📤 Reported %d check results to master", len(results))
	return nil
}

// DiscoveredServicePayload describes a K8s service found by discovery
type DiscoveredServicePayload struct {
	Key       string `json:"key"`
	Name      string `json:"name"`
	Namespace string `json:"namespace"`
	Type      string `json:"type"`
	URL       string `json:"url"`

	// What the annotations ask for; left out when they don't
	Title    *string `json:"title,omitempty"`
	Group    *string `json:"group,omitempty"`
	Interval *int    `json:"interval,omitempty"`
	Public   *bool   `json:"public,omitempty"`

	Release *ReleasePayload `json:"release,omitempty"`
}

// ReleasePayload describes what runs behind a discovered service
type ReleasePayload struct {
	Version string `json:"version"`
	Setup   string `json:"setup"`
	Started string `json:"started"`
}

// DiscoveryRequest is the batch request body for reporting discovered services
type DiscoveryRequest struct {
	Complete bool                       `json:"complete"`
	Services []DiscoveredServicePayload `json:"services"`
}

// ReportDiscovered sends the current set of discovered services to the Master.
// complete indicates the list covers all sources, allowing the Master to prune
// services that no longer exist in the cluster.
func (r *Reporter) ReportDiscovered(ctx context.Context, services []DiscoveredServicePayload, complete bool) error {
	body := DiscoveryRequest{Complete: complete, Services: services}

	data, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("failed to marshal discovered services: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.masterURL+"/api/agent/discovery", bytes.NewReader(data))
	if err != nil {
		return fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+r.Token())

	resp, err := r.client.Do(req)
	if err != nil {
		return fmt.Errorf("failed to send discovered services: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return statusError(resp)
	}

	log.Printf("📡 Synced %d discovered services with master", len(services))
	return nil
}

// RegisterRequest is the body for agent registration
type RegisterRequest struct {
	Name      string                 `json:"name"`
	ClusterID string                 `json:"cluster_id,omitempty"`
	Metadata  map[string]interface{} `json:"metadata"`
}

// RegisterResponse holds the registration response
type RegisterResponse struct {
	AgentID string `json:"agent_id"`
	Token   string `json:"token"`
}

// Register registers the agent with the Master and returns the session token.
// clusterID tells apart agents that have the same name in different clusters;
// it may be empty when it is not known.
func (r *Reporter) Register(ctx context.Context, name, clusterID, enrollmentToken string, metadata map[string]interface{}) (*RegisterResponse, error) {
	body := RegisterRequest{
		Name:      name,
		ClusterID: clusterID,
		Metadata:  metadata,
	}

	data, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("failed to marshal registration: %w", err)
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, r.masterURL+"/api/agent/register", bytes.NewReader(data))
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+enrollmentToken)

	resp, err := r.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to register: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusCreated {
		respBody, _ := io.ReadAll(resp.Body)
		return nil, fmt.Errorf("registration failed (status %d): %s", resp.StatusCode, string(respBody))
	}

	var result RegisterResponse
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return nil, fmt.Errorf("failed to decode registration response: %w", err)
	}

	log.Printf("✅ Agent registered: %s (ID: %s)", name, result.AgentID)
	return &result, nil
}

// ServiceConfig from Master
type ServiceConfig struct {
	ID               string `json:"id"`
	Type             string `json:"type"`
	URL              string `json:"url"`
	CheckInterval    int    `json:"check_interval"`
	Timeout          int    `json:"timeout"`
	Retries          int    `json:"retries"`
	FailureThreshold int    `json:"failure_threshold"`

	// For http, see checker.Target
	Text        string            `json:"text"`
	StatusCodes string            `json:"status_codes"`
	Headers     map[string]string `json:"headers"`

	Record string `json:"record"` // for dns
}

// ConfigResponse from Master
type ConfigResponse struct {
	Services     []ServiceConfig `json:"services"`
	GlobalConfig struct {
		DefaultInterval int `json:"default_interval"`
		DefaultTimeout  int `json:"default_timeout"`
	} `json:"global_config"`
}

// checkTypes returns the types of service that this agent can check. The
// master keeps the others back, which would only look down.
func checkTypes() string {
	types := "http,tcp," + checker.DNS
	if checker.CanPing() {
		types += "," + checker.Ping
	}
	return types
}

// FetchConfig retrieves the current config from the Master
func (r *Reporter) FetchConfig(ctx context.Context) (*ConfigResponse, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, r.masterURL+"/api/agent/config?types="+checkTypes(), nil)
	if err != nil {
		return nil, fmt.Errorf("failed to create request: %w", err)
	}

	req.Header.Set("Authorization", "Bearer "+r.Token())

	resp, err := r.client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("failed to fetch config: %w", err)
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		return nil, statusError(resp)
	}

	var config ConfigResponse
	if err := json.NewDecoder(resp.Body).Decode(&config); err != nil {
		return nil, fmt.Errorf("failed to decode config: %w", err)
	}

	return &config, nil
}
