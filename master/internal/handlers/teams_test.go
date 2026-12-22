package handlers_test

import (
	"bytes"
	"encoding/json"
	"encoding/xml"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/stealthy-developer/UptimeHub/master/internal/dto"
	"github.com/stealthy-developer/UptimeHub/master/internal/handlers"
	"github.com/stealthy-developer/UptimeHub/master/internal/models"
	"github.com/stealthy-developer/UptimeHub/master/internal/sso"
	"github.com/stealthy-developer/UptimeHub/master/internal/sso/ssotest"
)

func TestAPIKeys(t *testing.T) {
	a := newAPI(t, "uptimehub_api_keys")
	a.createUser("admin@example.com", "correct-horse-1", "admin")
	a.createUser("boss@example.com", "correct-horse-1", "admin")
	a.createUser("viewer@example.com", "correct-horse-1", "viewer")
	tok := a.login("admin@example.com", "correct-horse-1")

	create := func(session, role string, days int) (int, dto.APIKeyResponse) {
		t.Helper()
		var key dto.APIKeyResponse
		code := a.do("POST", "/api/admin/api-keys", session, map[string]interface{}{"name": "pipeline", "role": role, "expires_in_days": days}, &key)
		return code, key
	}
	if code, _ := create(a.login("viewer@example.com", "correct-horse-1"), "viewer", 0); code != http.StatusForbidden {
		t.Errorf("a viewer's key: %d, want 403", code)
	}
	code, admin := create(tok, "admin", 30)
	if code != http.StatusCreated || !strings.HasPrefix(admin.Token, "uhk_") || !strings.HasPrefix(admin.Token, admin.Hint) || admin.ExpiresAt == nil || admin.CreatedBy != "admin@example.com" {
		t.Fatalf("create: %d, %+v", code, admin)
	}
	_, viewer := create(tok, "viewer", 0)

	var kept models.APIKey
	a.db.First(&kept, "id = ?", admin.ID)
	if strings.Contains(kept.Token, admin.Token) {
		t.Error("the key itself is in the database")
	}
	var list []map[string]interface{}
	if code := a.do("GET", "/api/admin/api-keys", tok, nil, &list); code != http.StatusOK || len(list) != 2 || list[0]["token"] != nil {
		t.Errorf("list: %d, %v", code, list)
	}

	service := map[string]string{"name": "Shop", "type": "http", "url": "https://shop.example.com"}
	for _, tt := range []struct {
		key, method, path string
		body              interface{}
		want              int
	}{
		{admin.Token, "GET", "/api/admin/services", nil, http.StatusOK},
		{admin.Token, "POST", "/api/admin/services", service, http.StatusCreated},
		{viewer.Token, "GET", "/api/admin/services", nil, http.StatusOK},
		{viewer.Token, "POST", "/api/admin/services", service, http.StatusForbidden},
		{admin.Token + "0", "GET", "/api/admin/services", nil, http.StatusUnauthorized},
		// Nothing that would outlive the key
		{admin.Token, "GET", "/api/admin/users", nil, http.StatusForbidden},
		{admin.Token, "POST", "/api/admin/users", map[string]string{"email": "eve@example.com", "role": "admin", "password": "correct-horse-1"}, http.StatusForbidden},
		{admin.Token, "PUT", "/api/admin/me/password", map[string]string{"current_password": "correct-horse-1", "new_password": "correct-horse-2"}, http.StatusForbidden},
		{admin.Token, "GET", "/api/admin/api-keys", nil, http.StatusForbidden},
		{admin.Token, "POST", "/api/admin/api-keys", map[string]string{"name": "x", "role": "admin"}, http.StatusForbidden},
	} {
		if code := a.do(tt.method, tt.path, tt.key, tt.body, nil); code != tt.want {
			t.Errorf("%s %s: %d, want %d", tt.method, tt.path, code, tt.want)
		}
	}
	a.db.First(&kept, "id = ?", admin.ID)
	if kept.LastUsedAt == nil {
		t.Error("the key doesn't say when it was used")
	}

	// The key does no more than its maker may do
	a.db.Model(&models.AdminUser{}).Where("email = ?", "admin@example.com").Update("role", "viewer")
	if code := a.do("POST", "/api/admin/services", admin.Token, service, nil); code != http.StatusForbidden {
		t.Errorf("an admin key of a viewer: %d, want 403", code)
	}
	a.db.Model(&models.AdminUser{}).Where("email = ?", "admin@example.com").Update("role", "admin")

	a.db.Model(&models.APIKey{}).Where("id = ?", admin.ID).Update("expires_at", time.Now().Add(-time.Second))
	if code := a.do("GET", "/api/admin/services", admin.Token, nil, nil); code != http.StatusUnauthorized {
		t.Errorf("an expired key: %d, want 401", code)
	}
	if code := a.do("DELETE", "/api/admin/api-keys/"+admin.ID.String(), tok, nil, nil); code != http.StatusOK {
		t.Errorf("delete: %d", code)
	}
	if code := a.do("DELETE", "/api/admin/api-keys/"+admin.ID.String(), tok, nil, nil); code != http.StatusNotFound {
		t.Errorf("delete again: %d, want 404", code)
	}

	// Keys go with the person who made them
	var maker models.AdminUser
	a.db.First(&maker, "email = ?", "admin@example.com")
	if code := a.do("DELETE", "/api/admin/users/"+maker.ID.String(), a.login("boss@example.com", "correct-horse-1"), nil, nil); code != http.StatusOK {
		t.Fatalf("delete the maker: %d", code)
	}
	if code := a.do("GET", "/api/admin/services", viewer.Token, nil, nil); code != http.StatusUnauthorized {
		t.Errorf("a key of somebody who is gone: %d, want 401", code)
	}
}

// send sends a request with any body and returns the whole answer
func (a *api) send(method, path, token string, body []byte) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, bytes.NewReader(body))
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	a.router.ServeHTTP(w, req)
	return w
}

func TestSite(t *testing.T) {
	a := newAPI(t, "uptimehub_api_site")
	a.createUser("admin@example.com", "correct-horse-1", "admin")
	tok := a.login("admin@example.com", "correct-horse-1")

	var site dto.SiteResponse
	if code := a.do("GET", "/api/site", "", nil, &site); code != http.StatusOK || site.Title != "" || site.LogoURL != "" {
		t.Fatalf("before anybody changed it: %d, %+v", code, site)
	}
	if w := a.send("GET", "/api/site/logo", "", nil); w.Code != http.StatusNotFound {
		t.Errorf("no logo: %d, want 404", w.Code)
	}

	png := append([]byte("\x89PNG\r\n\x1a\n"), 1, 2, 3)
	if w := a.send("PUT", "/api/admin/site/logo", tok, png); w.Code != http.StatusOK {
		t.Fatalf("logo: %d %s", w.Code, w.Body)
	}
	good := map[string]string{"title": " Acme ", "description": "All of Acme", "homepage": "https://acme.example.com", "color": "#FF6600"}
	if code := a.do("PUT", "/api/admin/site", tok, good, &site); code != http.StatusOK || site.Title != "Acme" || site.Color != "#ff6600" || site.LogoURL == "" {
		t.Fatalf("save: %d, %+v (the logo must stay)", code, site)
	}
	w := a.send("GET", site.LogoURL, "", nil)
	if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "image/png" || !bytes.Equal(w.Body.Bytes(), png) || !strings.Contains(w.Header().Get("Content-Security-Policy"), "sandbox") {
		t.Errorf("logo: %d %v", w.Code, w.Header())
	}

	for name, bad := range map[string]map[string]string{
		"script as website": {"homepage": "javascript:alert(1)"},
		"style as color":    {"color": "red;background:url(x)"},
		"endless name":      {"title": strings.Repeat("x", 81)},
	} {
		if code := a.do("PUT", "/api/admin/site", tok, bad, nil); code != http.StatusBadRequest {
			t.Errorf("%s: %d, want 400", name, code)
		}
	}
	for name, tt := range map[string]struct {
		body []byte
		want int
	}{
		"svg":     {[]byte(`<?xml version="1.0"?><svg xmlns="http://www.w3.org/2000/svg"/>`), http.StatusOK},
		"page":    {[]byte(`<html><svg></svg></html>`), http.StatusBadRequest},
		"nothing": {nil, http.StatusBadRequest},
		"too big": {append([]byte("\x89PNG\r\n\x1a\n"), make([]byte, 300<<10)...), http.StatusRequestEntityTooLarge},
	} {
		if w := a.send("PUT", "/api/admin/site/logo", tok, tt.body); w.Code != tt.want {
			t.Errorf("%s as logo: %d, want %d", name, w.Code, tt.want)
		}
	}
	if w := a.send("PUT", "/api/admin/site/logo", "", png); w.Code != http.StatusUnauthorized {
		t.Errorf("logo from a stranger: %d, want 401", w.Code)
	}
	site = dto.SiteResponse{}
	if code := a.do("DELETE", "/api/admin/site/logo", tok, nil, &site); code != http.StatusOK || site.LogoURL != "" || site.Title != "Acme" {
		t.Errorf("remove the logo: %d, %+v", code, site)
	}
}

func TestBadgesAndFeed(t *testing.T) {
	a := newAPI(t, "uptimehub_api_badges")
	shop := models.Service{Name: "Shop <1>", Type: "http", URL: "https://shop.example.com", Status: "up", IsPublic: true}
	secret := models.Service{Name: "Payroll", Type: "http", URL: "https://payroll.internal", Status: "down"}
	for _, svc := range []*models.Service{&shop, &secret} {
		if err := a.db.Create(svc).Error; err != nil {
			t.Fatal(err)
		}
	}
	now := time.Now().UTC()
	for _, inc := range []models.Incident{
		{ServiceID: &shop.ID, Title: "Shop is slow", Status: "resolved", StartedAt: now.Add(-time.Hour), ResolvedAt: &now, IsManual: true, Description: "Orders took long",
			Updates: []models.IncidentUpdate{{Status: "investigating", Message: "Looking & searching"}}},
		{ServiceID: &secret.ID, Title: "Payroll is down", Status: "investigating", StartedAt: now},
	} {
		if err := a.db.Create(&inc).Error; err != nil {
			t.Fatal(err)
		}
	}

	for path, want := range map[string]struct {
		code int
		text string
	}{
		"/api/badges/" + shop.ID.String() + "/status.svg":   {http.StatusOK, "Shop &lt;1&gt;: up"},
		"/api/badges/" + shop.ID.String() + "/uptime.svg":   {http.StatusOK, "no data yet"},
		"/api/badges/all/status.svg":                        {http.StatusOK, "status: up"},
		"/api/badges/" + secret.ID.String() + "/status.svg": {http.StatusNotFound, "not found"},
		"/api/badges/x/status.svg":                          {http.StatusNotFound, "not found"},
		"/api/badges/all/other.svg":                         {http.StatusNotFound, "not found"},
	} {
		w := a.send("GET", path, "", nil)
		if w.Code != want.code || !strings.Contains(w.Body.String(), want.text) || w.Header().Get("Content-Type") != "image/svg+xml" || strings.Contains(w.Body.String(), "Payroll") {
			t.Errorf("%s: %d %s", path, w.Code, w.Body)
		}
		if err := xml.Unmarshal(w.Body.Bytes(), new(struct{})); err != nil {
			t.Errorf("%s is broken: %v", path, err)
		}
	}

	w := a.send("GET", "/feed.atom", "", nil)
	var feed struct {
		Updated string `xml:"updated"`
		Entries []struct {
			Title   string `xml:"title"`
			Content string `xml:"content"`
		} `xml:"entry"`
	}
	if err := xml.Unmarshal(w.Body.Bytes(), &feed); err != nil || w.Code != http.StatusOK {
		t.Fatalf("feed: %d, %v", w.Code, err)
	}
	if len(feed.Entries) != 1 || feed.Entries[0].Title != "Resolved: Shop is slow" || !strings.Contains(feed.Entries[0].Content, "Looking & searching") || feed.Updated == "" {
		t.Errorf("feed = %+v", feed)
	}
	if strings.Contains(w.Body.String(), "Payroll") {
		t.Error("the feed tells about a private service")
	}
}

func TestAnnotationsOfDiscoveredServices(t *testing.T) {
	a := newAPI(t, "uptimehub_api_annotations")
	a.createUser("admin@example.com", "correct-horse-1", "admin")
	tok := a.login("admin@example.com", "correct-horse-1")
	agent := a.register(a.createGroup(tok, "production"), "eu", "cluster-1")
	discover := func(more map[string]interface{}) models.Service {
		t.Helper()
		item := map[string]interface{}{"key": "svc/shop/web", "name": "web", "namespace": "shop", "type": "http", "url": "http://web.shop"}
		for k, v := range more {
			item[k] = v
		}
		if code := a.do("POST", "/api/agent/discovery", agent.Token, map[string]interface{}{"complete": true, "services": []interface{}{item}}, nil); code != http.StatusOK {
			t.Fatalf("discovery: %d", code)
		}
		var svc models.Service
		if err := a.db.First(&svc, "discovery_key = ?", "svc/shop/web").Error; err != nil {
			t.Fatal(err)
		}
		return svc
	}

	if svc := discover(nil); svc.Name != "shop/web" || svc.IsPublic {
		t.Fatalf("without annotations: %+v", svc)
	}
	asked := map[string]interface{}{"title": "Web shop", "group": "Shops", "interval": 60, "public": true}
	svc := discover(asked)
	if svc.Name != "Web shop" || svc.GroupName != "Shops" || svc.CheckInterval != 60 || !svc.IsPublic {
		t.Fatalf("with annotations: %+v", svc)
	}
	a.do("PUT", "/api/admin/services/"+svc.ID.String(), tok, map[string]string{"name": "Our shop"}, nil)
	if svc := discover(asked); svc.Name != "Our shop" {
		t.Errorf("a name given by hand became %q", svc.Name)
	}
	if svc := discover(nil); svc.IsPublic {
		t.Error("still public without the annotation")
	}
}

// company is a company login in front of the API
type company struct {
	*api
	*ssotest.Provider
	server *httptest.Server
}

func newCompany(t *testing.T, dbName string, settings handlers.SSOSettings) *company {
	a := newAPI(t, dbName)
	p := ssotest.New(t)
	server := httptest.NewServer(a.router)
	t.Cleanup(server.Close)
	settings.Name = "Acme"
	p.RedirectURL = server.URL + "/api/admin/sso/callback"
	h := handlers.NewSSOHandler(a.db, testSecret, sso.NewProvider(sso.Config{
		Issuer: p.URL, ClientID: ssotest.ClientID, ClientSecret: ssotest.ClientSecret,
		RedirectURL: p.RedirectURL, Scopes: []string{"openid"}, GroupsClaim: "groups",
	}), settings)
	a.router.GET("/api/admin/sso", h.Options)
	a.router.GET("/api/admin/sso/start", h.Start)
	a.router.GET("/api/admin/sso/callback", h.Callback)
	a.router.POST("/api/admin/sso/finish", h.Finish)
	return &company{a, p, server}
}

// enter signs in like a browser. It returns the session, or the code the
// sign-in page gets when that failed.
func (c *company) enter(email string, verified bool, sub string, groups ...string) (dto.AdminLoginResponse, string) {
	c.t.Helper()
	c.Claims = jwt.MapClaims{"sub": sub, "email": email, "email_verified": verified, "name": "Somebody", "groups": groups}
	cookies := map[string]*http.Cookie{}
	browser := &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	visit := func(method, address string) *http.Response {
		req, err := http.NewRequest(method, address, nil)
		if err != nil {
			c.t.Fatal(err)
		}
		if strings.HasPrefix(address, c.server.URL) {
			for _, cookie := range cookies {
				req.AddCookie(cookie)
			}
		}
		resp, err := browser.Do(req)
		if err != nil {
			c.t.Fatal(err)
		}
		for _, cookie := range resp.Cookies() {
			if !cookie.HttpOnly {
				c.t.Errorf("scripts can read the cookie %s", cookie.Name)
			}
			cookies[cookie.Name] = cookie
			if cookie.MaxAge < 0 {
				delete(cookies, cookie.Name)
			}
		}
		return resp
	}

	address := c.server.URL + "/api/admin/sso/start"
	for i := 0; i < 5; i++ {
		resp := visit("GET", address)
		resp.Body.Close()
		next, err := resp.Location()
		if err != nil {
			c.t.Fatalf("%s: %d", address, resp.StatusCode)
		}
		if next.Path == "/admin/login" {
			if code := next.Query().Get("sso"); code != "done" {
				return dto.AdminLoginResponse{}, code
			}
			break
		}
		address = next.String()
	}
	resp := visit("POST", c.server.URL+"/api/admin/sso/finish")
	defer resp.Body.Close()
	var session dto.AdminLoginResponse
	if err := json.NewDecoder(resp.Body).Decode(&session); err != nil || resp.StatusCode != http.StatusOK {
		c.t.Fatalf("finish: %d, %v", resp.StatusCode, err)
	}
	if again := visit("POST", c.server.URL+"/api/admin/sso/finish"); again.StatusCode != http.StatusUnauthorized {
		c.t.Errorf("the session can be fetched twice: %d", again.StatusCode)
	}
	if code := c.do("GET", "/api/admin/me", session.Token, nil, nil); code != http.StatusOK {
		c.t.Errorf("the session doesn't work: %d", code)
	}
	return session, ""
}

func TestSSOOnlyForPeopleWithAnAccount(t *testing.T) {
	c := newCompany(t, "uptimehub_api_sso", handlers.SSOSettings{})
	c.createUser("ali@example.com", "correct-horse-1", "admin")

	var options dto.SignInOptions
	if c.do("GET", "/api/admin/sso", "", nil, &options); options.SSO != "Acme" || !options.Password {
		t.Errorf("options = %+v", options)
	}
	if _, problem := c.enter("eve@example.com", true, "eve"); problem != "no_account" {
		t.Errorf("a stranger: %q", problem)
	}
	// Eve claims to be Ali, and the provider doesn't vouch for it
	if _, problem := c.enter("ali@example.com", false, "eve"); problem != "unverified" {
		t.Errorf("an address that isn't verified: %q", problem)
	}
	if session, problem := c.enter("Ali@example.com", true, "ali"); problem != "" || session.Role != "admin" {
		t.Errorf("Ali: %q, %+v", problem, session)
	}
	// From now on Ali is known by ID: a new address changes nothing, and
	// nobody else gets in with the old one
	if session, problem := c.enter("ali@new.example.com", false, "ali"); problem != "" || session.Email != "ali@example.com" {
		t.Errorf("Ali with a new address: %q, %+v", problem, session)
	}
	if _, problem := c.enter("ali@example.com", true, "somebody-else"); problem != "no_account" {
		t.Errorf("somebody who got Ali's old address: %q", problem)
	}
	c.Refuse = true
	if _, problem := c.enter("ali@example.com", true, "ali"); problem != "refused" {
		t.Errorf("cancelled at the provider: %q", problem)
	}

	// Nobody can be made to finish a sign-in they didn't start
	resp := c.send("GET", "/api/admin/sso/callback?code=x&state=y", "", nil)
	if to, _ := url.Parse(resp.Header().Get("Location")); to.Query().Get("sso") != "expired" {
		t.Errorf("a callback out of nowhere: %d %s", resp.Code, to)
	}
}

func TestSSOFollowsGroups(t *testing.T) {
	c := newCompany(t, "uptimehub_api_sso_groups", handlers.SSOSettings{AdminGroups: []string{"ops"}, ViewerGroups: []string{"dev"}})
	c.createUser("boss@example.com", "correct-horse-1", "admin")
	for _, tt := range []struct {
		groups        []string
		role, problem string
	}{
		{[]string{"dev"}, "viewer", ""},
		{[]string{"dev", "ops"}, "admin", ""},
		{[]string{"dev"}, "viewer", ""},
		{nil, "", "no_account"},
	} {
		if session, problem := c.enter("dana@example.com", true, "dana", tt.groups...); session.Role != tt.role || problem != tt.problem {
			t.Errorf("groups %v: role %q, %q", tt.groups, session.Role, problem)
		}
	}
	// Made here, and the groups say nothing: stays what it was
	if session, problem := c.enter("boss@example.com", true, "boss"); problem != "" || session.Role != "admin" {
		t.Errorf("boss: %q, %+v", problem, session)
	}
	// The last admin stays one, or nobody could change anything
	if session, _ := c.enter("boss@example.com", true, "boss", "dev"); session.Role != "admin" {
		t.Errorf("the last admin became %q", session.Role)
	}
	if code := c.do("POST", "/api/admin/login", "", map[string]string{"email": "dana@example.com", "password": ""}, nil); code == http.StatusOK {
		t.Error("an account without a password let somebody in")
	}
}
