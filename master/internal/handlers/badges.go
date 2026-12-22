package handlers

import (
	"fmt"
	"html"
	"net/http"
	"unicode/utf8"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

// Colors of a badge's right side. White text is readable on all of them.
const (
	badgeGreen = "#15803d"
	badgeAmber = "#b45309"
	badgeRed   = "#b91c1c"
	badgeGray  = "#4b5563"
)

// Badge handles GET /api/badges/:id/:kind, a small picture for a README or a
// website. id is a public service or "all"; kind is status.svg or uptime.svg.
func (h *PublicHandler) Badge(c *gin.Context) {
	kind := c.Param("kind")
	if kind != "status.svg" && kind != "uptime.svg" {
		sendBadge(c, http.StatusNotFound, "badge", "not found", badgeGray)
		return
	}

	var svcs []models.Service
	label := "status"
	query := h.db.Where("is_public = true")
	if id := c.Param("id"); id != "all" {
		parsed, err := uuid.Parse(id)
		if err != nil {
			sendBadge(c, http.StatusNotFound, "service", "not found", badgeGray)
			return
		}
		query = query.Where("id = ?", parsed)
	}
	if err := query.Find(&svcs).Error; err != nil {
		sendBadge(c, http.StatusInternalServerError, "status", "unavailable", badgeGray)
		return
	}
	if c.Param("id") != "all" {
		if len(svcs) == 0 {
			// The same for private services, which nobody may find out about
			sendBadge(c, http.StatusNotFound, "service", "not found", badgeGray)
			return
		}
		label = svcs[0].Name
	}

	if kind == "status.svg" {
		value, color := statusBadge(svcs)
		sendBadge(c, http.StatusOK, label, value, color)
		return
	}
	if c.Param("id") == "all" {
		label = "uptime"
	}
	value, color := h.uptimeBadge(svcs)
	sendBadge(c, http.StatusOK, label, value, color)
}

func statusBadge(svcs []models.Service) (value, color string) {
	count := map[string]int{}
	for _, svc := range svcs {
		count[svc.Status]++
	}
	switch {
	case count["down"] > 0 && len(svcs) > 1:
		return fmt.Sprintf("%d of %d down", count["down"], len(svcs)), badgeRed
	case count["down"] > 0:
		return "down", badgeRed
	case count["degraded"] > 0:
		return "degraded", badgeAmber
	case count["up"] > 0:
		return "up", badgeGreen
	}
	return "unknown", badgeGray
}

func (h *PublicHandler) uptimeBadge(svcs []models.Service) (value, color string) {
	total, known := 0.0, 0
	for _, svc := range svcs {
		if pct := h.averageUptime(svc.ID); pct != nil {
			total += *pct
			known++
		}
	}
	if known == 0 {
		return "no data yet", badgeGray
	}
	pct := total / float64(known)
	color = badgeRed
	if pct >= 99 {
		color = badgeGreen
	} else if pct >= 95 {
		color = badgeAmber
	}
	return fmt.Sprintf("%.2f%%", pct), color
}

func sendBadge(c *gin.Context, status int, label, value, color string) {
	c.Header("Cache-Control", "public, max-age=60")
	c.Header("Content-Security-Policy", "default-src 'none'; sandbox")
	c.Header("X-Content-Type-Options", "nosniff")
	c.Data(status, "image/svg+xml", badgeSVG(label, value, color))
}

// badgeSVG draws a badge. The widths are close enough for every font, and
// textLength makes the text fit them.
func badgeSVG(label, value, color string) []byte {
	if runes := []rune(label); len(runes) > 40 {
		label = string(runes[:39]) + "…"
	}
	left, right := badgeWidth(label), badgeWidth(value)
	label, value = html.EscapeString(label), html.EscapeString(value)
	return []byte(fmt.Sprintf(`<svg xmlns="http://www.w3.org/2000/svg" width="%[1]d" height="20" role="img" aria-label="%[4]s: %[5]s"><title>%[4]s: %[5]s</title>`+
		`<clipPath id="r"><rect width="%[1]d" height="20" rx="3"/></clipPath>`+
		`<g clip-path="url(#r)"><rect width="%[2]d" height="20" fill="#334155"/><rect x="%[2]d" width="%[3]d" height="20" fill="%[6]s"/></g>`+
		`<g fill="#fff" text-anchor="middle" font-family="Verdana,DejaVu Sans,sans-serif" font-size="11">`+
		`<text x="%[7]g" y="14" textLength="%[8]d">%[4]s</text><text x="%[9]g" y="14" textLength="%[10]d">%[5]s</text></g></svg>`,
		left+right, left, right, label, value, color,
		float64(left)/2, left-12, float64(left)+float64(right)/2, right-12))
}

func badgeWidth(text string) int {
	return 12 + utf8.RuneCountInString(text)*7
}
