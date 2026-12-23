package web

import (
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"testing/fstest"
)

func pages(t *testing.T) *Handler {
	t.Helper()
	h, err := NewFromFS(fstest.MapFS{
		"README.md":                 {Data: []byte("not a page")},
		"index.html":                {Data: []byte("status page")},
		"404.html":                  {Data: []byte("no such page")},
		"admin.html":                {Data: []byte("dashboard")},
		"admin/login.html":          {Data: []byte("login")},
		"admin/services.html":       {Data: []byte("services")},
		"_next/static/a1/app.js":    {Data: []byte("script")},
		"_next/static/a1/app.js.gz": {Data: []byte("zipped")},
		"manifest.json":             {Data: []byte("{}")},
	})
	if err != nil {
		t.Fatal(err)
	}
	return h
}

func get(h http.Handler, path string, headers ...string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "http://uptime.example"+path, nil)
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestPages(t *testing.T) {
	h := pages(t)
	for _, tc := range []struct {
		path, body, mime string
		status           int
	}{
		{"/", "status page", "text/html; charset=utf-8", 200},
		{"/admin", "dashboard", "text/html; charset=utf-8", 200},
		{"/admin/login", "login", "text/html; charset=utf-8", 200},
		{"/admin/services?x=1", "services", "text/html; charset=utf-8", 200},
		{"/manifest.json", "{}", "application/json", 200},
		{"/_next/static/a1/app.js", "script", "text/javascript; charset=utf-8", 200},
		{"/nope", "no such page", "text/html; charset=utf-8", 404},
		{"/README.md", "no such page", "text/html; charset=utf-8", 404},
		{"/_next/static/a1/app.js.gz", "no such page", "text/html; charset=utf-8", 404},
		{"/../../etc/passwd", "no such page", "text/html; charset=utf-8", 404},
	} {
		rec := get(h, tc.path)
		if rec.Code != tc.status || rec.Body.String() != tc.body || rec.Header().Get("Content-Type") != tc.mime {
			t.Errorf("%s = %d %q (%s), want %d %q (%s)", tc.path, rec.Code, rec.Body, rec.Header().Get("Content-Type"), tc.status, tc.body, tc.mime)
		}
	}
}

func TestRedirects(t *testing.T) {
	h := pages(t)
	for path, want := range map[string]string{
		"/admin/login/": "/admin/login",
		// Links in alerts sent before 0.3.0
		"/admin/services/3f0c2a4e-9d1b-4c58-8a77-0123456789ab": "/admin/services/detail?id=3f0c2a4e-9d1b-4c58-8a77-0123456789ab",
	} {
		rec := get(h, path)
		if rec.Code < 300 || rec.Code > 399 || rec.Header().Get("Location") != want {
			t.Errorf("%s = %d to %q, want a redirect to %q", path, rec.Code, rec.Header().Get("Location"), want)
		}
	}
	// Never to another site
	for _, path := range []string{"//evil.example", "//evil.example/", "/\\evil.example/"} {
		if rec := get(h, path); rec.Code != http.StatusNotFound {
			t.Errorf("%s = %d to %q, want 404", path, rec.Code, rec.Header().Get("Location"))
		}
	}
}

func TestCachingAndCompression(t *testing.T) {
	h := pages(t)

	page := get(h, "/")
	if page.Header().Get("Cache-Control") != "no-cache" {
		t.Errorf("a page must be checked for changes, got %q", page.Header().Get("Cache-Control"))
	}
	if again := get(h, "/", "If-None-Match", `W/`+page.Header().Get("ETag")); again.Code != http.StatusNotModified || again.Body.Len() > 0 {
		t.Errorf("unchanged page = %d with %d bytes, want 304 without a body", again.Code, again.Body.Len())
	}

	script := get(h, "/_next/static/a1/app.js", "Accept-Encoding", "br, gzip")
	if script.Body.String() != "zipped" || script.Header().Get("Content-Encoding") != "gzip" || script.Header().Get("Vary") != "Accept-Encoding" {
		t.Errorf("compressed script = %q, %v", script.Body, script.Header())
	}
	if script.Header().Get("Cache-Control") != "public, max-age=31536000, immutable" {
		t.Errorf("script Cache-Control = %q", script.Header().Get("Cache-Control"))
	}
	if plain := get(h, "/_next/static/a1/app.js", "Accept-Encoding", "gzip;q=0"); plain.Body.String() != "script" || plain.Header().Get("Content-Encoding") != "" {
		t.Errorf("gzip refused by the browser, got %q", plain.Body)
	}
}

func TestWithoutBuiltPages(t *testing.T) {
	h, err := NewFromFS(fstest.MapFS{"README.md": {Data: []byte("x")}})
	if err != nil {
		t.Fatal(err)
	}
	if h.HasPages() {
		t.Error("HasPages = true without pages")
	}
	if rec := get(h, "/"); rec.Code != http.StatusNotFound || rec.Body.String() == "" {
		t.Errorf("/ = %d %q, want 404 with an explanation", rec.Code, rec.Body)
	}
}

func TestOnlyReads(t *testing.T) {
	req := httptest.NewRequest(http.MethodPost, "/admin/login", nil)
	rec := httptest.NewRecorder()
	pages(t).ServeHTTP(rec, req)
	if rec.Code != http.StatusNotFound {
		t.Errorf("POST = %d, want 404", rec.Code)
	}
}

func TestEmbeddedFilesLoad(t *testing.T) {
	if _, err := New(); err != nil {
		t.Fatal(err)
	}
}

func TestPagesRunOnlyTheirOwnScripts(t *testing.T) {
	h, err := NewFromFS(fstest.MapFS{
		"index.html": {Data: []byte(`<script src="/_next/static/a.js" async=""></script><script>alert(1)</script>` +
			"<script id=\"x\">two\nlines</script><script>alert(1)</script>")},
		"admin.html":         {Data: []byte("dashboard")},
		"admin/login.html":   {Data: []byte("login")},
		"_next/static/a1.js": {Data: []byte("script")},
	})
	if err != nil {
		t.Fatal(err)
	}
	page := get(h, "/")
	got := page.Header().Get("Content-Security-Policy")
	// echo -n 'alert(1)' | openssl dgst -sha256 -binary | base64
	const scripts = "script-src 'self' 'sha256-bhHHL3z2vDgxUt0W3dWQOrprscmda2Y5pLsLg4GF+pI=' 'sha256-TWO';"
	if want := strings.Replace(scripts, "TWO", base64.StdEncoding.EncodeToString(sha("two\nlines")), 1); !strings.Contains(got, want) {
		t.Errorf("policy = %q, want %q in it", got, want)
	}
	if strings.Contains(got, "frame-ancestors") || page.Header().Get("X-Frame-Options") != "" {
		t.Errorf("the status page can't be shown in another site: %v", page.Header())
	}
	for _, path := range []string{"/admin", "/admin/login"} {
		admin := get(h, path)
		if !strings.Contains(admin.Header().Get("Content-Security-Policy"), "frame-ancestors 'none'") || admin.Header().Get("X-Frame-Options") != "DENY" {
			t.Errorf("%s can be shown in another site: %v", path, admin.Header())
		}
		// A browser takes the headers of a page it knows from this answer
		if again := get(h, path, "If-None-Match", admin.Header().Get("ETag")); again.Code != http.StatusNotModified || again.Header().Get("Content-Security-Policy") == "" {
			t.Errorf("%s unchanged = %d without the policy", path, again.Code)
		}
	}
	if script := get(h, "/_next/static/a1.js"); script.Header().Get("Content-Security-Policy") != "" {
		t.Error("a script needs no policy")
	}
}

func sha(text string) []byte {
	sum := sha256.Sum256([]byte(text))
	return sum[:]
}
