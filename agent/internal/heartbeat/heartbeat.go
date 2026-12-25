package heartbeat

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log"
	"net/http"
	"time"

	"github.com/stealthy-developer/UptimeHub/checks/checker"
)

// Heartbeat manages periodic heartbeats to the Master server
type Heartbeat struct {
	client         *http.Client
	masterURL      string
	token          func() string
	onUnauthorized func()
	interval       time.Duration
	stopCh         chan struct{}
	done           chan struct{}
}

// NewHeartbeat creates a new Heartbeat manager. token returns the current
// agent token. onUnauthorized, if not nil, is called when the master rejects
// the token so the agent can register again.
func NewHeartbeat(masterURL string, token func() string, interval time.Duration, onUnauthorized func()) *Heartbeat {
	return &Heartbeat{
		client: &http.Client{
			Timeout: 10 * time.Second,
		},
		masterURL:      masterURL,
		token:          token,
		onUnauthorized: onUnauthorized,
		interval:       interval,
		stopCh:         make(chan struct{}),
		done:           make(chan struct{}),
	}
}

// Start begins sending periodic heartbeats
func (h *Heartbeat) Start() {
	go func() {
		defer close(h.done)

		// Send initial heartbeat
		h.send()

		ticker := time.NewTicker(h.interval)
		defer ticker.Stop()

		for {
			select {
			case <-ticker.C:
				h.send()
			case <-h.stopCh:
				log.Println("💓 Heartbeat stopped")
				return
			}
		}
	}()

	log.Printf("💓 Heartbeat started (every %s)", h.interval)
}

// Stop stops the heartbeat loop and waits for it to exit
func (h *Heartbeat) Stop() {
	close(h.stopCh)
	<-h.done
}

func (h *Heartbeat) send() {
	payload := map[string]interface{}{
		"metadata": map[string]interface{}{
			"timestamp": time.Now().UTC().Format(time.RFC3339),
			"ping":      checker.CanPing(), // whether it can check with pings
		},
	}

	data, err := json.Marshal(payload)
	if err != nil {
		log.Printf("Error marshalling heartbeat: %v", err)
		return
	}

	// Abort an in-flight heartbeat when the agent shuts down
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	go func() {
		select {
		case <-h.stopCh:
			cancel()
		case <-ctx.Done():
		}
	}()

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, h.masterURL+"/api/agent/heartbeat", bytes.NewReader(data))
	if err != nil {
		log.Printf("Error creating heartbeat request: %v", err)
		return
	}

	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+h.token())

	resp, err := h.client.Do(req)
	if err != nil {
		log.Printf("⚠️  Heartbeat failed: %v", err)
		return
	}
	defer resp.Body.Close()

	if resp.StatusCode == http.StatusUnauthorized {
		log.Println("⚠️  Heartbeat rejected: agent token is no longer valid")
		if h.onUnauthorized != nil {
			h.onUnauthorized()
		}
		return
	}

	if resp.StatusCode != http.StatusOK {
		body, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
		log.Printf("⚠️  Heartbeat rejected (status %d): %s", resp.StatusCode, string(body))
		return
	}

	log.Println("💓 Heartbeat sent")
}
