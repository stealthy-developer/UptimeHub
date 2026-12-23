package handlers

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"

	"github.com/stealthy-developer/UptimeHub/master/internal/dto"
	"github.com/stealthy-developer/UptimeHub/master/internal/metrics"
	"github.com/stealthy-developer/UptimeHub/master/internal/setup"
)

// ConfigFileHandler tells what became of CONFIG_FILE, and writes one to start
// with
type ConfigFileHandler struct {
	db     *gorm.DB
	loader *setup.Loader // nil without a file
}

// NewConfigFileHandler creates a new ConfigFileHandler
func NewConfigFileHandler(db *gorm.DB, loader *setup.Loader) *ConfigFileHandler {
	return &ConfigFileHandler{db: db, loader: loader}
}

// Get handles GET /api/admin/config-file
func (h *ConfigFileHandler) Get(c *gin.Context) {
	if h.loader == nil {
		c.JSON(http.StatusOK, dto.ConfigFileResponse{})
		return
	}
	state := h.loader.State()
	c.JSON(http.StatusOK, dto.ConfigFileResponse{Enabled: true, State: &state})
}

// Export handles GET /api/admin/config-file/export: what is set up now, as a
// file. Secrets are left out of it.
func (h *ConfigFileHandler) Export(c *gin.Context) {
	data, err := setup.Export(h.db)
	if err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to write the file"})
		return
	}
	c.Header("Content-Disposition", `attachment; filename="uptimehub.yaml"`)
	c.Data(http.StatusOK, "application/yaml; charset=utf-8", data)
}

// RegisterConfigFileMetrics adds whether the file is in use as it is, so that
// Prometheus can tell when a mistake was pushed
func RegisterConfigFileMetrics(reg *metrics.Registry, loader *setup.Loader) {
	reg.NewGaugeFunc("uptimehub_config_file_ok", "1 when CONFIG_FILE is in use as it is now, 0 when it has mistakes.", func() []metrics.Sample {
		state, ok := loader.State(), 0.0
		if len(state.Problems) == 0 && state.AppliedAt != nil {
			ok = 1
		}
		return []metrics.Sample{{Value: ok}}
	})
}
