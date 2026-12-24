package checker

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestExpectations(t *testing.T) {
	big := strings.Repeat("x", maxPage) + "far away"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/shop":
			_, _ = w.Write([]byte("<h1>Fish &amp; Chips</h1> Add to basket"))
		case "/private":
			if r.Header.Get("Authorization") != "Bearer secret" {
				w.WriteHeader(http.StatusUnauthorized)
			}
		case "/moved":
			http.Redirect(w, r, "/shop", http.StatusMovedPermanently)
		case "/big":
			_, _ = w.Write([]byte(big))
		case "/host":
			_, _ = w.Write([]byte(r.Host + " " + r.UserAgent()))
		case "/slow-page":
			_, _ = w.Write([]byte("begin"))
			w.(http.Flusher).Flush()
			time.Sleep(300 * time.Millisecond)
		}
	}))
	defer srv.Close()

	key := map[string]string{"authorization": "Bearer secret"}
	for _, tt := range []struct {
		name   string
		target Target
		up     bool
		code   int
		err    string
	}{
		{"text is there", Target{URL: "/shop", Text: "Add to basket"}, true, 200, ""},
		{"text with an entity", Target{URL: "/shop", Text: "Fish & Chips"}, true, 200, ""},
		{"text as it is in the source", Target{URL: "/shop", Text: "Fish &amp; Chips"}, true, 200, ""},
		{"text is missing", Target{URL: "/shop", Text: "Checkout"}, false, 200, TextMissing + `: "Checkout"`},
		{"capitals count", Target{URL: "/shop", Text: "add to basket"}, false, 200, TextMissing},
		{"after a redirect", Target{URL: "/moved", Text: "Add to basket"}, true, 200, ""},
		{"only the first MB", Target{URL: "/big", Text: "far away"}, false, 200, TextMissing + " in the first MB"},
		{"the page takes too long", Target{URL: "/slow-page", Text: "end", Timeout: 100 * time.Millisecond}, false, 0, "reading the page failed"},
		{"needs a key", Target{URL: "/private"}, false, 401, "unhealthy status code: 401"},
		{"with a key", Target{URL: "/private", Headers: key}, true, 200, ""},
		{"401 is fine", Target{URL: "/private", StatusCodes: "200-299, 401"}, true, 401, ""},
		{"only 401 is fine", Target{URL: "/shop", StatusCodes: "401"}, false, 200, NotAccepted + ": 200"},
		{"the redirect is what counts", Target{URL: "/moved", StatusCodes: "301"}, true, 301, ""},
		{"redirects are followed otherwise", Target{URL: "/moved", StatusCodes: "200"}, true, 200, ""},
		{"own Host and User-Agent", Target{URL: "/host", Text: "shop.example.com me/1", Headers: map[string]string{"Host": "shop.example.com", "User-Agent": "me/1"}}, true, 200, ""},
		{"codes nobody can read", Target{URL: "/shop", StatusCodes: "2xx"}, false, 0, "not a status code"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tt.target.URL = srv.URL + tt.target.URL
			got := NewChecker(5*time.Second).check(context.Background(), tt.target)
			if got.IsUp != tt.up || got.StatusCode != tt.code || !strings.Contains(got.ErrorMessage, tt.err) || (tt.err == "") != (got.ErrorMessage == "") {
				t.Errorf("got up=%v code=%d %q", got.IsUp, got.StatusCode, got.ErrorMessage)
			}
		})
	}
}

// A key must not go to another server that the first one sends us to
func TestHeadersStayWithTheirServer(t *testing.T) {
	var got http.Header
	other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { got = r.Header.Clone() }))
	defer other.Close()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/here" {
			got = r.Header.Clone()
			return
		}
		if r.URL.Path == "/" {
			http.Redirect(w, r, "/here", http.StatusFound)
			return
		}
		http.Redirect(w, r, other.URL, http.StatusFound)
	}))
	defer srv.Close()

	headers := map[string]string{"X-Api-Key": "secret", "Authorization": "Bearer secret"}
	c := NewChecker(5 * time.Second)
	if r := c.check(context.Background(), Target{URL: srv.URL + "/", Headers: headers}); !r.IsUp || got.Get("X-Api-Key") != "secret" {
		t.Errorf("the same server: %+v, headers %v", r, got)
	}
	if r := c.check(context.Background(), Target{URL: srv.URL + "/away", Headers: headers}); !r.IsUp || got.Get("X-Api-Key") != "" || got.Get("Authorization") != "" {
		t.Errorf("another server: %+v, headers %v", r, got)
	}
}

func TestValidateExpectations(t *testing.T) {
	for _, tt := range []struct {
		name, text, codes string
		headers           map[string]string
		want              string
	}{
		{"nothing", "", "", nil, ""},
		{"everything", "Hello", "200-299,401 , 503", map[string]string{"X-Key": "a\tb"}, ""},
		{"long text", strings.Repeat("x", 501), "", nil, "500 characters"},
		{"no code", "", "ok", nil, "not a status code"},
		{"backwards", "", "299-200", nil, "not a status code"},
		{"too high", "", "200-600", nil, "not a status code"},
		{"a comma too many", "", "200,", nil, "not a status code"},
		{"bad name", "", "", map[string]string{"X Key": "a"}, "can't be the name"},
		{"line break", "", "", map[string]string{"X-Key": "secret\nX-Other: b"}, "line breaks"},
		{"twice", "", "", map[string]string{"X-Key": "a", "x-key": "b"}, "twice"},
	} {
		err := ValidateExpectations(tt.text, tt.codes, tt.headers)
		if (err == nil) != (tt.want == "") || (err != nil && (!strings.Contains(err.Error(), tt.want) || strings.Contains(err.Error(), "secret"))) {
			t.Errorf("%s: %v", tt.name, err)
		}
	}
}
