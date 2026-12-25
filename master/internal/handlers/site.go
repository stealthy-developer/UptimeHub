package handlers

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"

	"github.com/stealthy-developer/UptimeHub/master/internal/dto"
	"github.com/stealthy-developer/UptimeHub/master/internal/models"
	"github.com/stealthy-developer/UptimeHub/master/internal/services"
)

const maxLogoBytes = 256 << 10

// SiteHandler handles how the status page looks: its name, logo and color
type SiteHandler struct {
	db *gorm.DB
	// copyURL is where the copy of the status page is; empty when it has none
	copyURL string
	emails  bool
	// inFile tells whether CONFIG_FILE says how the page looks; it may be nil
	inFile func() bool
}

// NewSiteHandler creates a new SiteHandler
func NewSiteHandler(db *gorm.DB, copyURL string) *SiteHandler {
	return &SiteHandler{db: db, copyURL: copyURL}
}

// loadSite returns the site's settings, empty ones until somebody saved them
func loadSite(db *gorm.DB) (models.Site, error) {
	var site models.Site
	err := db.Where("id = ?", models.SiteID).Limit(1).Find(&site).Error
	site.ID = models.SiteID
	return site, err
}

// OfferEmails puts a button for news by email on the status page
func (h *SiteHandler) OfferEmails() { h.emails = true }

// FollowFile makes a file say how the page looks, whenever inFile is true
func (h *SiteHandler) FollowFile(inFile func() bool) { h.inFile = inFile }

func (h *SiteHandler) response(site models.Site) dto.SiteResponse {
	out := dto.SiteResponse{Site: site, CopyURL: h.copyURL, Emails: h.emails, InFile: h.inFile != nil && h.inFile()}
	if len(site.Logo) > 0 {
		// Another address for each logo, so that browsers can keep it
		out.LogoURL = fmt.Sprintf("/api/site/logo?v=%d", site.UpdatedAt.UnixMilli())
	}
	return out
}

// Get handles GET /api/site
func (h *SiteHandler) Get(c *gin.Context) {
	site, err := loadSite(h.db)
	if err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to load the status page's settings"})
		return
	}
	c.JSON(http.StatusOK, h.response(site))
}

// Logo handles GET /api/site/logo
func (h *SiteHandler) Logo(c *gin.Context) {
	site, err := loadSite(h.db)
	if err != nil || len(site.Logo) == 0 {
		c.JSON(http.StatusNotFound, dto.ErrorResponse{Error: "There is no logo"})
		return
	}
	// An SVG can hold scripts. As an image it never runs them, and opened by
	// itself this keeps it from doing so.
	c.Header("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Header("Cache-Control", "public, max-age=86400")
	c.Data(http.StatusOK, site.LogoType, site.Logo)
}

// Update handles PUT /api/admin/site. What is left out stays as it is.
func (h *SiteHandler) Update(c *gin.Context) {
	if h.inFile != nil && h.inFile() {
		c.JSON(http.StatusConflict, errInFile)
		return
	}
	var req dto.UpdateSiteRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid request", Message: err.Error()})
		return
	}
	site, columns := models.Site{ID: models.SiteID}, []string{}
	for _, text := range []struct {
		column string
		sent   *string
		field  *string
	}{
		{"title", req.Title, &site.Title},
		{"description", req.Description, &site.Description},
		{"homepage", req.Homepage, &site.Homepage},
		{"color", req.Color, &site.Color},
		{"language", req.Language, &site.Language},
	} {
		if text.sent != nil {
			*text.field, columns = strings.TrimSpace(*text.sent), append(columns, text.column)
		}
	}
	site.Color, site.Language = strings.ToLower(site.Color), strings.ToLower(site.Language)
	if req.ResponseTimes != nil {
		site.ResponseTimes, columns = *req.ResponseTimes, append(columns, "response_times")
	}
	if err := services.ValidateSite(site); err != nil {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Invalid settings", Message: err.Error()})
		return
	}
	h.save(c, site, columns...)
}

// SetLogo handles PUT /api/admin/site/logo. The body is the image itself.
func (h *SiteHandler) SetLogo(c *gin.Context) {
	logo, err := io.ReadAll(http.MaxBytesReader(c.Writer, c.Request.Body, maxLogoBytes))
	var tooBig *http.MaxBytesError
	switch {
	case errors.As(err, &tooBig):
		c.JSON(http.StatusRequestEntityTooLarge, dto.ErrorResponse{Error: "The logo can be 256 KB big"})
		return
	case err != nil:
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "Reading the logo failed"})
		return
	}
	kind := logoType(logo)
	if kind == "" {
		c.JSON(http.StatusBadRequest, dto.ErrorResponse{Error: "The logo must be a PNG, JPEG, WebP, GIF or SVG image"})
		return
	}
	h.save(c, models.Site{ID: models.SiteID, Logo: logo, LogoType: kind}, "logo", "logo_type")
}

// logoType tells what kind of image data is by looking at it, whatever the
// browser says; empty when it is none that browsers show
func logoType(data []byte) string {
	switch kind := http.DetectContentType(data); kind {
	case "image/png", "image/jpeg", "image/webp", "image/gif":
		return kind
	case "text/xml; charset=utf-8", "text/plain; charset=utf-8":
		if start := data[:min(len(data), 4096)]; bytes.Contains(start, []byte("<svg")) {
			return "image/svg+xml"
		}
	}
	return ""
}

// DeleteLogo handles DELETE /api/admin/site/logo
func (h *SiteHandler) DeleteLogo(c *gin.Context) {
	h.save(c, models.Site{ID: models.SiteID}, "logo", "logo_type")
}

// save stores these columns of site and answers with all of it
func (h *SiteHandler) save(c *gin.Context, site models.Site, columns ...string) {
	err := h.db.Clauses(clause.OnConflict{
		Columns:   []clause.Column{{Name: "id"}},
		DoUpdates: clause.AssignmentColumns(append(columns, "updated_at")),
	}).Create(&site).Error
	if err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to save the settings"})
		return
	}
	h.Get(c)
}
