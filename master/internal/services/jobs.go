package services

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"log"
	"regexp"
	"strings"
	"time"

	"github.com/google/uuid"
	"gorm.io/gorm"

	"github.com/stealthy-developer/UptimeHub/master/internal/models"
	"github.com/stealthy-developer/UptimeHub/master/internal/notifier"
)

// Heartbeat is the type of service that isn't checked but reports itself: a
// scheduled job, such as a backup. It is up as long as the job calls its
// address in time and doesn't say that it failed.
const Heartbeat = "heartbeat"

const (
	// jobsLook is how often jobs are judged. Each time counts as a check, so
	// uptime, incidents and alerts work as they do for any other service.
	jobsLook = time.Minute
	// jobsPatience is how long nobody is called late after a start. Jobs that
	// ran while UptimeHub was away may still be trying.
	jobsPatience = 2 * time.Minute

	minJobEvery = 60              // seconds
	maxJobEvery = 366 * 24 * 3600 // a yearly job
	maxJobGrace = 31 * 24 * 3600

	// maxPingText is how much of a failed job's output is kept: its end, which
	// usually says what went wrong
	maxPingText = 1000

	// How the results of jobs start, see FailureReason
	jobLate   = "Job is late"
	jobFailed = "Job failed"
)

var pingKey = regexp.MustCompile(`^[A-Za-z0-9_-]{16,100}$`)

// NewPingKey returns the secret part of a job's address
func NewPingKey() (string, error) {
	random := make([]byte, 18)
	if _, err := rand.Read(random); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(random), nil
}

// ValidPingKey tells whether a key that somebody chose is long enough and fits
// in an address
func ValidPingKey(key string) error {
	if !pingKey.MatchString(key) {
		return errors.New("the key must have 16 to 100 letters, digits, - or _")
	}
	return nil
}

// SetUpJob makes svc a job that runs every so many seconds and may be grace
// seconds late; 0 takes a grace that suits it
func SetUpJob(svc *models.Service, every, grace int) error {
	if every < minJobEvery || every > maxJobEvery {
		return errors.New("say how often the job runs, from every minute to once a year")
	}
	if grace < 0 || grace > maxJobGrace {
		return errors.New("a job can be 31 days late at most")
	}
	if grace == 0 {
		grace = min(max(every/10, 60), 3600)
	}
	if svc.PingKey == "" {
		key, err := NewPingKey()
		if err != nil {
			return err
		}
		svc.PingKey = key
	}
	svc.Type, svc.URL, svc.JobEvery, svc.JobGrace = Heartbeat, "", every, grace
	// One look is enough, because waiting for it was the grace
	svc.CheckInterval, svc.FailureThreshold = int(jobsLook.Seconds()), 1
	svc.Timeout, svc.Retries = 10, 3 // unused, as for any other service
	return nil
}

// PingPath is the address that a job calls, without the host
func PingPath(svc models.Service) string {
	if svc.Type != Heartbeat || svc.PingKey == "" {
		return ""
	}
	return "/ping/" + svc.PingKey
}

// Jobs watches scheduled jobs. The built-in agent owns them.
type Jobs struct {
	db      *gorm.DB
	monitor *MonitorService
	agentID func() uuid.UUID
	started time.Time // zero while nobody judges the jobs
}

// NewJobs creates the watch over scheduled jobs. agentID returns the built-in
// agent.
func NewJobs(db *gorm.DB, monitor *MonitorService, agentID func() uuid.UUID) *Jobs {
	return &Jobs{db: db, monitor: monitor, agentID: agentID}
}

// Start judges the jobs until ctx is cancelled. Call it before the first Ping.
func (j *Jobs) Start(ctx context.Context) {
	j.started = time.Now()
	go func() {
		ticker := time.NewTicker(jobsLook)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if err := j.look(time.Now()); err != nil && ctx.Err() == nil {
					log.Printf("⚠️  Looking at the scheduled jobs failed, trying again in a minute: %v", err)
				}
			}
		}
	}()
}

// look stores for every job whether it is fine right now
func (j *Jobs) look(now time.Time) error {
	agent := j.agentID()
	if agent == uuid.Nil {
		return nil
	}
	var jobs []models.Service
	if err := j.db.Where("agent_id = ? AND type = ? AND last_ping_at IS NOT NULL", agent, Heartbeat).Find(&jobs).Error; err != nil {
		return err
	}
	var results []models.CheckResult
	for _, job := range jobs {
		problem := jobProblem(job, now)
		if strings.HasPrefix(problem, jobLate) && now.Sub(j.started) < jobsPatience {
			continue
		}
		results = append(results, jobResult(job, problem, now))
	}
	_, _, err := j.monitor.ProcessCheckResults(agent, results)
	return err
}

// jobProblem returns what is wrong with a job that has reported before, or ""
func jobProblem(job models.Service, now time.Time) string {
	if job.LastPingProblem != "" {
		return job.LastPingProblem
	}
	silent := now.Sub(*job.LastPingAt)
	if silent <= time.Duration(job.JobEvery+job.JobGrace)*time.Second {
		return ""
	}
	return fmt.Sprintf("%s: last report %s ago, expected every %s", jobLate, notifier.HumanDuration(silent),
		notifier.HumanDuration(time.Duration(job.JobEvery)*time.Second))
}

func jobResult(job models.Service, problem string, now time.Time) models.CheckResult {
	return models.CheckResult{ServiceID: job.ID, IsUp: problem == "", ErrorMessage: problem, CheckedAt: now}
}

// ErrNoSuchJob is the answer to a key that no job has
var ErrNoSuchJob = errors.New("no such job")

// Ping takes the report of a job. problem is empty when the job went well, and
// otherwise comes from JobFailure.
func (j *Jobs) Ping(key, problem string, now time.Time) error {
	if ValidPingKey(key) != nil {
		return ErrNoSuchJob
	}
	var job models.Service
	if err := j.db.Where("ping_key = ? AND type = ?", key, Heartbeat).Limit(1).Find(&job).Error; err != nil {
		return err
	}
	if job.ID == uuid.Nil {
		return ErrNoSuchJob
	}
	if err := j.db.Model(&models.Service{}).Where("id = ?", job.ID).
		UpdateColumns(map[string]interface{}{"last_ping_at": now, "last_ping_problem": problem}).Error; err != nil {
		return err
	}
	// The next look would notice it too. News shouldn't wait for that, and
	// what is no news isn't worth a row for every call.
	news := job.Status != "up"
	if problem != "" {
		news = job.Status != "down"
	}
	if !news || j.started.IsZero() || job.AgentID == nil {
		return nil
	}
	_, _, err := j.monitor.ProcessCheckResults(*job.AgentID, []models.CheckResult{jobResult(job, problem, now)})
	return err
}

// JobFailure describes a run that went wrong: its exit code, 0 when it is
// unknown, and the end of what the job printed. Only the first line gets into
// alerts and incidents, the output stays in the admin.
func JobFailure(exitCode int, output string) string {
	text := jobFailed
	if exitCode != 0 {
		text = fmt.Sprintf("%s: exit code %d", jobFailed, exitCode)
	}
	output = strings.TrimSpace(strings.ToValidUTF8(strings.ReplaceAll(output, "\x00", ""), "�"))
	if letters := []rune(output); len(letters) > maxPingText {
		output = "…" + string(letters[len(letters)-maxPingText:])
	}
	if output != "" {
		text += "\n" + output
	}
	return text
}
