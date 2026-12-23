package services

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

func TestSetUpJob(t *testing.T) {
	for _, tt := range []struct {
		every, grace int
		want         int // grace; 0 for a mistake
	}{
		{86400, 0, 3600}, {600, 0, 60}, {7200, 0, 720}, {86400, 60, 60}, {366 * 86400, 0, 3600},
		{59, 0, 0}, {0, 0, 0}, {367 * 86400, 0, 0}, {86400, -1, 0}, {86400, 32 * 86400, 0},
	} {
		svc := models.Service{Name: "Backup"}
		err := SetUpJob(&svc, tt.every, tt.grace)
		if (err == nil) != (tt.want > 0) || (err == nil && (svc.JobGrace != tt.want || svc.FailureThreshold != 1 || ValidPingKey(svc.PingKey) != nil)) {
			t.Errorf("every %d, grace %d: %v, %+v", tt.every, tt.grace, err, svc)
		}
	}
}

func TestJobFailure(t *testing.T) {
	long := JobFailure(3, strings.Repeat("ä", 5000)+"\x00 the end\n")
	reason := FailureReason(models.CheckResult{ErrorMessage: long})
	if reason != "Job failed: exit code 3" || !strings.HasSuffix(long, "the end") || len([]rune(long)) > maxPingText+50 {
		t.Errorf("reason %q, text of %d letters", reason, len([]rune(long)))
	}
	if got := JobFailure(0, " \n"); got != "Job failed" || FailureReason(models.CheckResult{ErrorMessage: got}) != got {
		t.Errorf("without output: %q", got)
	}
}

type jobTest struct {
	*outageTest
	jobs *Jobs
	now  time.Time
}

func newJobTest(t *testing.T, name string) *jobTest {
	o := newOutageTest(t, name, true)
	jobs := NewJobs(o.db, o.monitor, func() uuid.UUID { return BuiltinAgentID(o.db) })
	return &jobTest{outageTest: o, jobs: jobs, now: time.Now().Add(-240 * time.Hour)}
}

func (j *jobTest) add(name string, every, grace int) models.Service {
	j.Helper()
	agent := BuiltinAgentID(j.db)
	svc := models.Service{Name: name, AgentID: &agent, Status: "unknown"}
	if err := SetUpJob(&svc, every, grace); err != nil {
		j.Fatal(err)
	}
	if err := j.db.Create(&svc).Error; err != nil {
		j.Fatal(err)
	}
	return svc
}

func (j *jobTest) state(svc models.Service) models.Service {
	var now models.Service
	j.db.First(&now, "id = ?", svc.ID)
	return now
}

func TestJobs(t *testing.T) {
	j := newJobTest(t, "uptimehub_services_jobs")
	if err := j.db.Create(&models.Agent{Name: BuiltinAgentName, Token: "self", BuiltIn: true, Status: AgentStatusActive}).Error; err != nil {
		t.Fatal(err)
	}
	j.jobs.started = j.now
	backup := j.add("Backup", 86400, 3600)
	at := func(d time.Duration) time.Time { return j.now.Add(d) }
	ping := func(d time.Duration, problem string) {
		t.Helper()
		if err := j.jobs.Ping(backup.PingKey, problem, at(d)); err != nil {
			t.Fatal(err)
		}
	}
	look := func(d time.Duration) {
		t.Helper()
		if err := j.jobs.look(at(d)); err != nil {
			t.Fatal(err)
		}
	}
	becomes := func(status string) {
		t.Helper()
		eventually(t, "the job to be "+status, func() bool { return j.state(backup).Status == status })
	}

	// Nobody is late before the first report
	look(100 * time.Hour)
	time.Sleep(100 * time.Millisecond)
	becomes("unknown")

	ping(time.Hour, "")
	becomes("up")
	look(25 * time.Hour) // 24 hours later, still in its grace
	time.Sleep(100 * time.Millisecond)
	becomes("up")
	look(26*time.Hour + time.Minute)
	becomes("down")

	var incident models.Incident
	j.db.First(&incident, "service_id = ?", backup.ID)
	if incident.Title != "Backup did not run as planned" || incident.Cause != "Job is late: last report 25h1m ago, expected every 24h" {
		t.Errorf("incident: %q because of %q", incident.Title, incident.Cause)
	}

	ping(27*time.Hour, "")
	becomes("up")
	eventually(t, "the incident to end", func() bool {
		j.db.First(&incident, "id = ?", incident.ID)
		return incident.ResolvedAt != nil
	})

	// A failure counts at once, and until the next run that goes well
	ping(28*time.Hour, JobFailure(2, "disk full"))
	becomes("down")
	look(29 * time.Hour)
	time.Sleep(100 * time.Millisecond)
	becomes("down")
	var last models.Incident
	j.db.Order("started_at DESC").First(&last, "service_id = ? AND resolved_at IS NULL", backup.ID)
	if last.Cause != "Job failed: exit code 2" {
		t.Errorf("cause: %q", last.Cause)
	}
	ping(30*time.Hour, "")
	becomes("up")

	// Reports that are no news don't fill the database
	count := func() (n int64) {
		j.db.Model(&models.CheckResult{}).Where("service_id = ?", backup.ID).Count(&n)
		return n
	}
	before := count()
	for i := 0; i < 20; i++ {
		ping(30*time.Hour+time.Duration(i)*time.Second, "")
	}
	if after := count(); after != before {
		t.Errorf("%d results for 20 reports without news", after-before)
	}

	if err := j.jobs.Ping("not-a-key-that-exists", "", at(0)); !errors.Is(err, ErrNoSuchJob) {
		t.Errorf("unknown key: %v", err)
	}
	if err := j.jobs.Ping("", "", at(0)); !errors.Is(err, ErrNoSuchJob) {
		t.Errorf("no key: %v", err)
	}
}

// Jobs that ran while the server was away get a moment to say so
func TestJobsAfterARestart(t *testing.T) {
	j := newJobTest(t, "uptimehub_services_jobs_restart")
	if err := j.db.Create(&models.Agent{Name: BuiltinAgentName, Token: "self", BuiltIn: true, Status: AgentStatusActive}).Error; err != nil {
		t.Fatal(err)
	}
	job := j.add("Report", 3600, 60)
	j.db.Model(&models.Service{}).Where("id = ?", job.ID).Updates(map[string]interface{}{"last_ping_at": j.now, "status": "up"})
	j.jobs.started = j.now.Add(5 * time.Hour)

	if err := j.jobs.look(j.jobs.started.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	time.Sleep(100 * time.Millisecond)
	if got := j.state(job).Status; got != "up" {
		t.Errorf("a minute after the start: %s", got)
	}
	if err := j.jobs.look(j.jobs.started.Add(3 * time.Minute)); err != nil {
		t.Fatal(err)
	}
	eventually(t, "the job to be late", func() bool { return j.state(job).Status == "down" })
}
