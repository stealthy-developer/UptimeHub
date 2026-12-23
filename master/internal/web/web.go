// Package web serves the status page and the admin pages. They are built from
// the frontend directory into dist/ (see `make web` and the Dockerfile) and
// embedded in the master's binary, so no separate web server is needed.
package web

import (
	"crypto/sha256"
	"embed"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"io/fs"
	"mime"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strconv"
	"strings"
)

//go:embed all:dist
var embedded embed.FS

// notBuilt is what a master without built pages answers, for example one
// started with `go run`
const notBuilt = `This UptimeHub master was built without its web pages. ` +
	"The API works; run `make web` and build again for the pages, or `make frontend-dev` while developing.\n"

// file is one embedded file and what is sent with it
type file struct {
	name string // path inside the file system
	mime string
	etag string
	gzip string // path of the compressed copy, empty when there is none
	csp  string // Content-Security-Policy, only for pages
}

// Handler serves the web pages
type Handler struct {
	files fs.FS
	byURL map[string]file // request path -> file
}

// New returns a Handler for the pages embedded in this binary
func New() (*Handler, error) {
	dist, err := fs.Sub(embedded, "dist")
	if err != nil {
		return nil, err
	}
	return NewFromFS(dist)
}

// NewFromFS returns a Handler for the pages in files: the output of Next.js's
// static export, where /admin/login is stored as admin/login.html. A file
// with a .gz copy next to it is sent compressed to browsers that accept it.
func NewFromFS(files fs.FS) (*Handler, error) {
	h := &Handler{files: files, byURL: map[string]file{}}
	err := fs.WalkDir(files, ".", func(name string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || path.Ext(name) == ".gz" || name == "README.md" {
			return err
		}
		content, err := fs.ReadFile(files, name)
		if err != nil {
			return err
		}
		sum := sha256.Sum256(content)
		f := file{name: name, mime: contentType(name), etag: `"` + hex.EncodeToString(sum[:8]) + `"`}
		if _, err := fs.Stat(files, name+".gz"); err == nil {
			f.gzip = name + ".gz"
		}
		if path.Ext(name) == ".html" {
			f.csp = policy(name, content)
		}
		h.byURL["/"+name] = f
		if page, ok := strings.CutSuffix(name, ".html"); ok {
			h.byURL[strings.TrimSuffix("/"+page, "index")] = f
		}
		return nil
	})
	if errors.Is(err, fs.ErrNotExist) {
		err = nil
	}
	return h, err
}

// inlineScript matches a script that is written into a page. Next.js starts
// its pages with a few of them.
var inlineScript = regexp.MustCompile(`(?s)<script([^>]*)>(.*?)</script>`)

// policy returns the Content-Security-Policy of a page. A browser then runs
// only the scripts that were built into it, so text that somebody manages to
// put on a page can't act as whoever reads it.
func policy(name string, page []byte) string {
	scripts := "'self'"
	seen := map[string]bool{}
	for _, m := range inlineScript.FindAllSubmatch(page, -1) {
		if strings.Contains(string(m[1]), " src=") {
			continue
		}
		sum := sha256.Sum256(m[2])
		hash := " 'sha256-" + base64.StdEncoding.EncodeToString(sum[:]) + "'"
		if !seen[hash] {
			seen[hash] = true
			scripts += hash
		}
	}
	// Charts and bars have their sizes in style attributes
	out := "default-src 'self'; script-src " + scripts + "; style-src 'self' 'unsafe-inline'; img-src 'self' data: blob:; " +
		"object-src 'none'; base-uri 'none'; form-action 'self'"
	if isAdmin(name) {
		out += "; frame-ancestors 'none'"
	}
	return out
}

// isAdmin reports whether a page is for people who sign in. Those are never
// shown inside another site; the status page may be.
func isAdmin(name string) bool {
	return name == "admin.html" || strings.HasPrefix(name, "admin/")
}

// HasPages reports whether the pages are part of this build
func (h *Handler) HasPages() bool {
	_, ok := h.byURL["/"]
	return ok
}

// contentType returns a file's MIME type. The common ones are listed because
// the mime package otherwise asks the operating system, which may not know.
func contentType(name string) string {
	switch path.Ext(name) {
	case ".html":
		return "text/html; charset=utf-8"
	case ".js":
		return "text/javascript; charset=utf-8"
	case ".css":
		return "text/css; charset=utf-8"
	case ".txt":
		return "text/plain; charset=utf-8"
	case ".json":
		return "application/json"
	case ".svg":
		return "image/svg+xml"
	case ".ico":
		return "image/x-icon"
	case ".woff2":
		return "font/woff2"
	}
	if t := mime.TypeByExtension(path.Ext(name)); t != "" {
		return t
	}
	return "application/octet-stream"
}

// servicePage matches the address a service's page had before 0.3.0. Alerts
// that were already sent link to it.
var servicePage = regexp.MustCompile(`^/admin/services/([0-9a-fA-F]{8}(?:-[0-9a-fA-F]{4}){3}-[0-9a-fA-F]{12})/?$`)

// ServeHTTP answers with the page or file at the request's path
func (h *Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Content-Type-Options", "nosniff")
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		http.Error(w, "Not found", http.StatusNotFound)
		return
	}
	if !h.HasPages() {
		http.Error(w, notBuilt, http.StatusNotFound)
		return
	}
	if m := servicePage.FindStringSubmatch(r.URL.Path); m != nil {
		http.Redirect(w, r, "/admin/services/detail?id="+url.QueryEscape(m[1]), http.StatusFound)
		return
	}

	f, ok := h.byURL[r.URL.Path]
	if !ok {
		// /admin/login/ is the same page as /admin/login
		if clean := path.Clean(r.URL.Path); clean != r.URL.Path {
			if _, exists := h.byURL[clean]; exists {
				target := url.URL{Path: clean, RawQuery: r.URL.RawQuery}
				http.Redirect(w, r, target.String(), http.StatusPermanentRedirect)
				return
			}
		}
		h.send(w, r, h.byURL["/404.html"], http.StatusNotFound)
		return
	}
	h.send(w, r, f, http.StatusOK)
}

func (h *Handler) send(w http.ResponseWriter, r *http.Request, f file, status int) {
	header := w.Header()
	name := f.name
	if f.gzip != "" {
		header.Set("Vary", "Accept-Encoding")
		if acceptsGzip(r.Header.Get("Accept-Encoding")) {
			name = f.gzip
			header.Set("Content-Encoding", "gzip")
		}
	}
	if strings.HasPrefix(f.name, "_next/static/") {
		// The file's name changes with its content
		header.Set("Cache-Control", "public, max-age=31536000, immutable")
	} else {
		header.Set("Cache-Control", "no-cache") // keep it, but ask if it changed
	}
	if f.csp != "" {
		header.Set("Content-Security-Policy", f.csp)
		if isAdmin(f.name) {
			header.Set("X-Frame-Options", "DENY")
		}
	}
	if status == http.StatusOK {
		header.Set("ETag", f.etag)
		if matches(r.Header.Get("If-None-Match"), f.etag) {
			header.Del("Content-Encoding")
			w.WriteHeader(http.StatusNotModified)
			return
		}
	}

	content, err := fs.ReadFile(h.files, name)
	if err != nil { // no 404.html in this build
		header.Del("Content-Encoding")
		http.Error(w, "Not found", http.StatusNotFound)
		return
	}
	header.Set("Content-Type", f.mime)
	header.Set("Content-Length", strconv.Itoa(len(content)))
	w.WriteHeader(status)
	if r.Method != http.MethodHead {
		_, _ = w.Write(content)
	}
}

// matches reports whether an If-None-Match header names etag. Proxies that
// compress may have turned it into a weak one.
func matches(header, etag string) bool {
	for _, candidate := range strings.Split(header, ",") {
		if strings.TrimPrefix(strings.TrimSpace(candidate), "W/") == etag {
			return true
		}
	}
	return false
}

// acceptsGzip reports whether an Accept-Encoding header allows gzip
func acceptsGzip(header string) bool {
	for _, item := range strings.Split(header, ",") {
		name, params, _ := strings.Cut(strings.TrimSpace(item), ";")
		if strings.EqualFold(strings.TrimSpace(name), "gzip") {
			q, isQ := strings.CutPrefix(strings.TrimSpace(params), "q=")
			weight, err := strconv.ParseFloat(q, 64)
			return !isQ || err != nil || weight > 0
		}
	}
	return false
}
