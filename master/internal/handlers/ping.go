package handlers

import (
	"errors"
	"io"
	"log"
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/stealthy-developer/UptimeHub/master/internal/services"
)

// Ping handles GET, POST and HEAD of /ping/:key and /ping/:key/:result, which
// scheduled jobs call when they are done. result is "fail" or the job's exit
// code, so that a crontab line can end in /ping/KEY/$?; without it the job
// went well. What a failed job sends along in a POST is kept as its output.
//
// The answers are for a terminal or a log. 503 is one that `curl --retry`
// tries again after.
func Ping(jobs *services.Jobs) gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Header("Cache-Control", "no-store")
		failed, code := false, 0
		if result := c.Param("result"); result != "" && result != "fail" {
			n, err := strconv.Atoi(result)
			if err != nil || n < 0 || n > 255 {
				c.String(http.StatusBadRequest, "The address ends in the key, /fail or an exit code\n")
				return
			}
			failed, code = n != 0, n
		} else {
			failed = result == "fail"
		}

		problem := ""
		if failed {
			var output tail
			// Whatever came before an error is better than nothing
			_, _ = io.Copy(&output, c.Request.Body)
			problem = services.JobFailure(code, string(output))
		}
		switch err := jobs.Ping(c.Param("key"), problem, time.Now()); {
		case errors.Is(err, services.ErrNoSuchJob):
			c.String(http.StatusNotFound, "No such job\n")
		case err != nil:
			log.Printf("⚠️  Storing the report of a job failed: %v", err)
			c.Header("Retry-After", "10")
			c.String(http.StatusServiceUnavailable, "Please try again\n")
		default:
			c.String(http.StatusOK, "OK\n")
		}
	}
}

// tail keeps the end of what is written to it, so that a job can send its
// whole log
type tail []byte

const tailBytes = 8 << 10

func (t *tail) Write(p []byte) (int, error) {
	kept := append(*t, p[max(len(p)-tailBytes, 0):]...)
	if extra := len(kept) - tailBytes; extra > 0 {
		kept = append(kept[:0], kept[extra:]...)
	}
	*t = kept
	return len(p), nil
}
