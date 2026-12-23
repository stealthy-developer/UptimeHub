package handlers_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/stealthy-developer/UptimeHub/master/internal/middleware"
	"github.com/stealthy-developer/UptimeHub/master/internal/models"
	"github.com/stealthy-developer/UptimeHub/master/internal/services"
)

// browser keeps cookies and sends requests like UptimeHub's own pages
type browser struct {
	*api
	cookies map[string]*http.Cookie
}

func (a *api) browser() *browser { return &browser{a, map[string]*http.Cookie{}} }

func (b *browser) send(method, path, body string, page bool) *httptest.ResponseRecorder {
	b.t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if page {
		req.Header.Set(middleware.PageHeader, "1")
	}
	for _, cookie := range b.cookies {
		req.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	b.router.ServeHTTP(w, req)
	for _, cookie := range w.Result().Cookies() {
		if !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode || cookie.Path != "/api/admin" {
			b.t.Errorf("cookie %+v is open to scripts, other sites or other paths", cookie)
		}
		b.cookies[cookie.Name] = cookie
		if cookie.MaxAge < 0 {
			delete(b.cookies, cookie.Name)
		}
	}
	return w
}

func (b *browser) code(method, path, body string) int {
	b.t.Helper()
	return b.send(method, path, body, true).Code
}

func (b *browser) signIn(email, password string) int {
	b.t.Helper()
	return b.code("POST", "/api/admin/login", `{"email":"`+email+`","password":"`+password+`","cookie":true}`)
}

func TestSessionInACookie(t *testing.T) {
	a := newAPI(t, "uptimehub_api_cookie")
	a.createUser("admin@example.com", "correct-horse-1", "admin")
	b := a.browser()

	w := b.send("POST", "/api/admin/login", `{"email":"admin@example.com","password":"correct-horse-1","cookie":true}`, true)
	if w.Code != http.StatusOK || strings.Contains(w.Body.String(), "token") || len(b.cookies) != 2 {
		t.Fatalf("sign in: %d %s with %d cookies", w.Code, w.Body, len(b.cookies))
	}
	if code := b.code("GET", "/api/admin/me", ""); code != http.StatusOK {
		t.Fatalf("the session doesn't work: %d", code)
	}

	// Another site can make the browser send the cookie, but not the header
	const group = `{"name":"prod"}`
	if w := b.send("POST", "/api/admin/agent-groups", group, false); w.Code != http.StatusForbidden {
		t.Errorf("a change without the page's header: %d, want 403", w.Code)
	}
	if code := b.code("POST", "/api/admin/agent-groups", group); code != http.StatusCreated {
		t.Errorf("a change from the page: %d, want 201", code)
	}
	if w := b.send("POST", "/api/admin/logout", "", false); w.Code != http.StatusForbidden {
		t.Errorf("another site signs somebody out: %d, want 403", w.Code)
	}

	if w := a.browser().send("POST", "/api/admin/login", `{"email":"admin@example.com","password":"correct-horse-1","cookie":true}`, false); w.Code != http.StatusForbidden {
		t.Errorf("another site signs somebody in: %d, want 403", w.Code)
	}

	// Ending the others keeps this one, and the browser stays known
	other := a.browser()
	other.signIn("admin@example.com", "correct-horse-1")
	token := a.login("admin@example.com", "correct-horse-1")
	if code := b.code("POST", "/api/admin/me/sign-out-others", ""); code != http.StatusOK {
		t.Fatalf("sign out the others: %d", code)
	}
	if code := b.code("GET", "/api/admin/me", ""); code != http.StatusOK {
		t.Errorf("this session ended too: %d", code)
	}
	if code := other.code("GET", "/api/admin/me", ""); code != http.StatusUnauthorized {
		t.Errorf("another browser is still signed in: %d", code)
	}
	if code := a.do("GET", "/api/admin/me", token, nil, nil); code != http.StatusUnauthorized {
		t.Errorf("a token still works: %d", code)
	}

	if code := b.code("PUT", "/api/admin/me/password", `{"current_password":"correct-horse-1","new_password":"even-longer-2"}`); code != http.StatusOK {
		t.Fatalf("change the password: %d", code)
	}
	if code := b.code("GET", "/api/admin/me", ""); code != http.StatusOK {
		t.Errorf("signed out by the own new password: %d", code)
	}
	// While the database is away nobody is sent to the sign-in page
	if err := a.db.Migrator().RenameTable("admin_users", "away"); err != nil {
		t.Fatal(err)
	}
	if code := b.code("GET", "/api/admin/me", ""); code != http.StatusServiceUnavailable {
		t.Errorf("without the database: %d, want 503", code)
	}
	if err := a.db.Migrator().RenameTable("away", "admin_users"); err != nil {
		t.Fatal(err)
	}
	if code := b.code("POST", "/api/admin/logout", ""); code != http.StatusOK || len(b.cookies) != 1 {
		t.Errorf("sign out: %d, %d cookies left, want only the one of the known browser", code, len(b.cookies))
	}
	if code := b.code("GET", "/api/admin/me", ""); code != http.StatusUnauthorized {
		t.Errorf("after signing out: %d", code)
	}
}

func TestStrangersCannotLockAnybodyOut(t *testing.T) {
	a := newAPI(t, "uptimehub_api_lock")
	a.createUser("admin@example.com", "correct-horse-1", "admin")
	owner, stranger := a.browser(), a.browser()
	if code := owner.signIn("admin@example.com", "correct-horse-1"); code != http.StatusOK {
		t.Fatalf("sign in: %d", code)
	}

	for i := 0; i < 10; i++ {
		stranger.signIn("admin@example.com", "guess-number-1")
	}
	if code := stranger.signIn("admin@example.com", "correct-horse-1"); code != http.StatusTooManyRequests {
		t.Errorf("a stranger after 10 guesses: %d, want 429", code)
	}
	if code := owner.signIn("admin@example.com", "correct-horse-1"); code != http.StatusOK {
		t.Errorf("the owner in a known browser: %d, want 200", code)
	}

	// A known browser can't guess forever either, and only for its own user
	for i := 0; i < 10; i++ {
		owner.signIn("admin@example.com", "guess-number-1")
	}
	if code := owner.signIn("admin@example.com", "correct-horse-1"); code != http.StatusTooManyRequests {
		t.Errorf("a known browser after 10 guesses: %d, want 429", code)
	}

	// The way back in: `server reset-password`
	password, err := services.ResetPassword(a.db, "Admin@example.com")
	if err != nil {
		t.Fatal(err)
	}
	if code := owner.code("GET", "/api/admin/me", ""); code != http.StatusUnauthorized {
		t.Errorf("an old session after the reset: %d, want 401", code)
	}
	if code := a.browser().signIn("admin@example.com", password); code != http.StatusOK {
		t.Errorf("with the new password: %d, want 200 at once", code)
	}
	if _, err := services.ResetPassword(a.db, "nobody@example.com"); err == nil || !strings.Contains(err.Error(), "admin@example.com") {
		t.Errorf("unknown user: %v, want the admins' addresses", err)
	}
}

func TestDeleteAgent(t *testing.T) {
	a := newAPI(t, "uptimehub_api_agent_gone")
	a.createUser("admin@example.com", "correct-horse-1", "admin")
	tok := a.login("admin@example.com", "correct-horse-1")
	group := a.createGroup(tok, "prod")
	gone, stays := a.register(group, "old", "cluster-1"), a.register(group, "new", "cluster-2")
	a.discover(gone, discovered("one"))
	a.discover(stays, discovered("two"))

	builtIn := models.Agent{Name: "This server", Token: "x", BuiltIn: true, Status: "active"}
	if err := a.db.Create(&builtIn).Error; err != nil {
		t.Fatal(err)
	}
	if code := a.do("DELETE", "/api/admin/agents/"+builtIn.ID.String(), tok, nil, nil); code != http.StatusBadRequest {
		t.Errorf("remove the built-in checks: %d, want 400", code)
	}
	if code := a.do("DELETE", "/api/admin/agents/"+gone.AgentID, tok, nil, nil); code != http.StatusOK {
		t.Fatalf("remove an agent: %d", code)
	}
	if code := a.do("DELETE", "/api/admin/agents/"+gone.AgentID, tok, nil, nil); code != http.StatusNotFound {
		t.Errorf("remove it again: %d, want 404", code)
	}
	if svcs := a.services(tok); len(svcs) != 1 || svcs["shop/two"].AgentID == nil {
		t.Errorf("services = %v, want only the other agent's", svcs)
	}
	if code := a.do("GET", "/api/agent/config", gone.Token, nil, nil); code != http.StatusUnauthorized {
		t.Errorf("its token still works: %d", code)
	}
}
