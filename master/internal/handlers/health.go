package handlers

import (
	"context"
	"crypto/subtle"
	"net/http"
	"runtime"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/stealthy-developer/UptimeHub/master/internal/metrics"
	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

// HealthHandler serves liveness, readiness and metrics.
type HealthHandler struct {
	db           *gorm.DB
	registry     *metrics.Registry
	metricsToken string
}

// NewHealthHandler creates a HealthHandler. When metricsToken is set,
// /metrics needs "Authorization: Bearer <token>".
func NewHealthHandler(db *gorm.DB, registry *metrics.Registry, metricsToken string) *HealthHandler {
	return &HealthHandler{db: db, registry: registry, metricsToken: metricsToken}
}

// Livez handles GET /livez (and /health): the process is up.
func (h *HealthHandler) Livez(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"status": "ok", "service": "uptimehub-master"})
}

// Readyz handles GET /readyz: the database answers, so requests can be served.
func (h *HealthHandler) Readyz(c *gin.Context) {
	ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
	defer cancel()
	sqlDB, err := h.db.DB()
	if err == nil {
		err = sqlDB.PingContext(ctx)
	}
	if err != nil {
		c.JSON(http.StatusServiceUnavailable, gin.H{"status": "unavailable", "database": "unreachable"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"status": "ok", "database": "ok"})
}

// Metrics handles GET /metrics in the Prometheus text format. Without a
// token it only answers requests that come straight to the master, as
// Prometheus does. The web pages are on the same port, so the proxy that
// makes them public would otherwise make the metrics public too.
func (h *HealthHandler) Metrics(c *gin.Context) {
	if h.metricsToken == "" && viaProxy(c.Request) {
		c.String(http.StatusForbidden, "Set METRICS_TOKEN to read /metrics through a proxy.\n")
		return
	}
	if h.metricsToken != "" {
		got := strings.TrimPrefix(c.GetHeader("Authorization"), "Bearer ")
		if subtle.ConstantTimeCompare([]byte(got), []byte(h.metricsToken)) != 1 {
			c.Header("WWW-Authenticate", `Bearer realm="metrics"`)
			c.AbortWithStatus(http.StatusUnauthorized)
			return
		}
	}
	c.Header("Content-Type", "text/plain; version=0.0.4; charset=utf-8")
	c.Status(http.StatusOK)
	h.registry.Render(c.Writer)
}

// viaProxy reports whether a proxy passed the request on
func viaProxy(r *http.Request) bool {
	for _, header := range []string{"X-Forwarded-For", "X-Forwarded-Host", "X-Real-Ip", "Forwarded", "Via"} {
		if r.Header.Get(header) != "" {
			return true
		}
	}
	return false
}

// RegisterAppMetrics adds gauges read from the database and the runtime at
// scrape time. version is the build version.
func RegisterAppMetrics(reg *metrics.Registry, db *gorm.DB, version string) {
	countBy := func(model interface{}, column string) func() []metrics.Sample {
		return func() []metrics.Sample {
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			var rows []struct {
				Key   string
				Count int64
			}
			if err := db.WithContext(ctx).Model(model).
				Select(column + " AS key, count(*) AS count").
				Group(column).Scan(&rows).Error; err != nil {
				return nil
			}
			out := make([]metrics.Sample, 0, len(rows))
			for _, r := range rows {
				out = append(out, metrics.Sample{LabelValues: []string{r.Key}, Value: float64(r.Count)})
			}
			return out
		}
	}
	reg.NewGaugeFunc("uptimehub_services", "Monitored services by status.",
		countBy(&models.Service{}, "status"), "status")
	reg.NewGaugeFunc("uptimehub_agents", "Registered agents by status.",
		countBy(&models.Agent{}, "status"), "status")
	reg.NewGaugeFunc("uptimehub_open_incidents", "Incidents that are not resolved.", func() []metrics.Sample {
		ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
		defer cancel()
		var n int64
		if err := db.WithContext(ctx).Model(&models.Incident{}).Where("resolved_at IS NULL").Count(&n).Error; err != nil {
			return nil
		}
		return []metrics.Sample{{Value: float64(n)}}
	})
	reg.NewGaugeFunc("uptimehub_build_info", "Build information; always 1.", func() []metrics.Sample {
		return []metrics.Sample{{LabelValues: []string{version, runtime.Version()}, Value: 1}}
	}, "version", "go_version")
	reg.NewGaugeFunc("uptimehub_go_goroutines", "Goroutines in the master process.", func() []metrics.Sample {
		return []metrics.Sample{{Value: float64(runtime.NumGoroutine())}}
	})
	reg.NewGaugeFunc("uptimehub_go_heap_alloc_bytes", "Bytes of allocated heap objects.", func() []metrics.Sample {
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		return []metrics.Sample{{Value: float64(ms.HeapAlloc)}}
	})
}
