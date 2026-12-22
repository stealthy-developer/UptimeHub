package handlers

import (
	"encoding/xml"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/stealthy-developer/UptimeHub/master/internal/dto"
	"github.com/stealthy-developer/UptimeHub/master/internal/models"
)

type atomFeed struct {
	XMLName xml.Name    `xml:"http://www.w3.org/2005/Atom feed"`
	ID      string      `xml:"id"`
	Title   string      `xml:"title"`
	Updated string      `xml:"updated"`
	Links   []atomLink  `xml:"link"`
	Author  atomAuthor  `xml:"author"`
	Entries []atomEntry `xml:"entry"`
}

type atomLink struct {
	Rel  string `xml:"rel,attr,omitempty"`
	Href string `xml:"href,attr"`
}

type atomAuthor struct {
	Name string `xml:"name"`
}

type atomEntry struct {
	ID        string   `xml:"id"`
	Title     string   `xml:"title"`
	Published string   `xml:"published"`
	Updated   string   `xml:"updated"`
	Link      atomLink `xml:"link"`
	Content   atomText `xml:"content"`
}

type atomText struct {
	Type string `xml:"type,attr"`
	Text string `xml:",chardata"`
}

// Feed handles GET /feed.atom: incidents and planned maintenance, for feed
// readers and for chat apps that can follow a feed. It has what the status
// page shows and nothing else.
func (h *PublicHandler) Feed(c *gin.Context) {
	incidents, err := h.publicIncidents()
	if err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to load incidents"})
		return
	}
	var windows []models.MaintenanceWindow
	if err := h.db.Where("scheduled_end > ?", time.Now()).Order("scheduled_start ASC").Find(&windows).Error; err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to load maintenance"})
		return
	}
	site, err := loadSite(h.db)
	if err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to load the status page's settings"})
		return
	}

	base := h.baseURL(c)
	title := site.Title
	if title == "" {
		title = "UptimeHub"
	}
	feed := atomFeed{
		ID:     base + "/feed.atom",
		Title:  title + " status",
		Links:  []atomLink{{Rel: "self", Href: base + "/feed.atom"}, {Rel: "alternate", Href: base + "/"}},
		Author: atomAuthor{Name: title},
	}
	var newest time.Time
	add := func(entry atomEntry, updated time.Time) {
		entry.Updated, entry.Link = atomTime(updated), atomLink{Href: base + "/"}
		if updated.After(newest) {
			newest = updated
		}
		feed.Entries = append(feed.Entries, entry)
	}
	for _, w := range windows {
		text := fmt.Sprintf("Planned from %s to %s.", readableTime(w.ScheduledStart), readableTime(w.ScheduledEnd))
		if w.Description != "" {
			text = w.Description + "\n\n" + text
		}
		add(atomEntry{
			ID: "urn:uuid:" + w.ID.String(), Title: "Maintenance: " + w.Title,
			Published: atomTime(w.CreatedAt), Content: atomText{"text", text},
		}, w.CreatedAt)
	}
	for _, inc := range incidents {
		entry, updated := incidentEntry(inc)
		add(entry, updated)
	}
	if newest.IsZero() {
		newest = time.Unix(0, 0) // nothing has happened yet
	}
	feed.Updated = atomTime(newest)

	out, err := xml.Marshal(feed)
	if err != nil {
		c.JSON(http.StatusInternalServerError, dto.ErrorResponse{Error: "Failed to write the feed"})
		return
	}
	c.Header("Cache-Control", "public, max-age=60")
	c.Data(http.StatusOK, "application/atom+xml; charset=utf-8", append([]byte(xml.Header), out...))
}

// incidentEntry writes one incident, with all its updates, newest first
func incidentEntry(inc dto.PublicIncident) (atomEntry, time.Time) {
	updated := inc.StartedAt
	var text strings.Builder
	for i := len(inc.Updates) - 1; i >= 0; i-- {
		u := inc.Updates[i]
		if u.CreatedAt.After(updated) {
			updated = u.CreatedAt
		}
		fmt.Fprintf(&text, "%s, %s: %s\n", readableTime(u.CreatedAt), u.Status, u.Message)
	}
	if inc.ResolvedAt != nil && inc.ResolvedAt.After(updated) {
		updated = *inc.ResolvedAt
	}
	title := inc.Title
	if inc.Status == "resolved" {
		title = "Resolved: " + title
	}
	text.WriteString(inc.Description)
	return atomEntry{
		ID: "urn:uuid:" + inc.ID.String(), Title: title,
		Published: atomTime(inc.StartedAt), Content: atomText{"text", strings.TrimSpace(text.String())},
	}, updated
}

func atomTime(t time.Time) string     { return t.UTC().Format(time.RFC3339) }
func readableTime(t time.Time) string { return t.UTC().Format("2 Jan 2006 15:04 UTC") }

// baseURL is where people open UptimeHub: PUBLIC_URL, or without it the
// address of this request
func (h *PublicHandler) baseURL(c *gin.Context) string {
	if h.publicURL != "" {
		return h.publicURL
	}
	scheme := "http"
	if c.Request.TLS != nil || c.GetHeader("X-Forwarded-Proto") == "https" {
		scheme = "https"
	}
	return scheme + "://" + c.Request.Host
}
