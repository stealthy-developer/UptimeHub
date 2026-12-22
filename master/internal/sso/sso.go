// Package sso signs people in with a company login: any provider that speaks
// OpenID Connect, such as Keycloak, Authentik, Okta, Entra ID or Google.
//
// It uses the authorization code flow with PKCE, a state and a nonce, and
// checks the signature of the ID token against the provider's own keys.
package sso

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	// maxAnswer is the most that is read from the provider in one answer
	maxAnswer = 1 << 20
	// setupLasts is how long the provider's addresses are kept
	setupLasts = time.Hour
	// keysEvery limits how often an unknown key makes us ask for new ones
	keysEvery = time.Minute
	// restAfter is how long nobody asks a provider that didn't answer, so
	// that sign-ins fail at once instead of waiting in a line
	restAfter = 5 * time.Second
)

// signingMethods are the ones an ID token may use. Never "none", and never
// one with a shared secret.
var signingMethods = []string{"RS256", "RS384", "RS512", "PS256", "PS384", "PS512", "ES256", "ES384", "ES512", "EdDSA"}

// Config is what the provider was told about UptimeHub, and the other way round
type Config struct {
	Issuer       string // such as https://login.example.com/realms/company
	ClientID     string
	ClientSecret string // empty for a public client
	RedirectURL  string // UptimeHub's own address that the provider returns to
	Scopes       []string
	GroupsClaim  string // where a person's groups are
}

// Identity is who signed in, as the provider says
type Identity struct {
	Subject       string // the provider's address and the person's ID there
	Email         string
	EmailVerified bool
	Name          string
	Groups        []string
}

// Attempt holds the secrets of one sign-in. They stay in the person's own
// browser until the provider sends them back.
type Attempt struct {
	State    string `json:"state"`
	Nonce    string `json:"nonce"`
	Verifier string `json:"verifier"`
}

// NewAttempt makes the secrets for one sign-in
func NewAttempt() (Attempt, error) {
	var a Attempt
	for _, field := range []*string{&a.State, &a.Nonce, &a.Verifier} {
		random := make([]byte, 32)
		if _, err := rand.Read(random); err != nil {
			return Attempt{}, err
		}
		*field = base64.RawURLEncoding.EncodeToString(random)
	}
	return a, nil
}

// SameState compares the state that came back with the one that was sent
func (a Attempt) SameState(state string) bool {
	return a.State != "" && subtle.ConstantTimeCompare([]byte(a.State), []byte(state)) == 1
}

// Provider is an OpenID Connect provider. It is asked for its addresses at
// the first sign-in, so UptimeHub starts without it.
type Provider struct {
	cfg    Config
	client *http.Client

	mu      sync.Mutex
	setup   *setup
	setupAt time.Time
	failed  error // why the last try to get the setup failed
	triedAt time.Time
	keys    map[string]interface{}
	keysAt  time.Time
}

// setup is the part of the provider's discovery document that is used
type setup struct {
	Issuer        string `json:"issuer"`
	Authorization string `json:"authorization_endpoint"`
	Token         string `json:"token_endpoint"`
	UserInfo      string `json:"userinfo_endpoint"`
	Keys          string `json:"jwks_uri"`
	// How the token endpoint wants the client's secret
	TokenAuth []string `json:"token_endpoint_auth_methods_supported"`
}

// NewProvider returns a Provider. It doesn't contact it yet.
func NewProvider(cfg Config) *Provider {
	return &Provider{cfg: cfg, client: &http.Client{Timeout: 10 * time.Second}}
}

// load returns the provider's addresses
func (p *Provider) load(ctx context.Context) (*setup, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.setup != nil && time.Since(p.setupAt) < setupLasts {
		return p.setup, nil
	}
	if p.failed != nil && time.Since(p.triedAt) < restAfter {
		return nil, p.failed
	}
	// Goes on when this person leaves: others may be waiting for it too
	s, err := p.fetchSetup(context.WithoutCancel(ctx))
	p.failed, p.triedAt = err, time.Now()
	if err != nil {
		if p.setup != nil {
			p.failed = nil
			return p.setup, nil // the one from before most likely still works
		}
		return nil, err
	}
	p.setup, p.setupAt = s, time.Now()
	return s, nil
}

func (p *Provider) fetchSetup(ctx context.Context) (*setup, error) {
	var s setup
	address := strings.TrimSuffix(p.cfg.Issuer, "/") + "/.well-known/openid-configuration"
	if err := p.get(ctx, address, "", &s); err != nil {
		return nil, fmt.Errorf("read the provider's setup: %w", err)
	}
	if s.Issuer != p.cfg.Issuer {
		return nil, fmt.Errorf("the provider calls itself %q, but OIDC_ISSUER is %q", s.Issuer, p.cfg.Issuer)
	}
	if s.Authorization == "" || s.Token == "" || s.Keys == "" {
		return nil, errors.New("the provider's setup has no addresses for signing in")
	}
	return &s, nil
}

// SignInURL is where the person signs in
func (p *Provider) SignInURL(ctx context.Context, a Attempt) (string, error) {
	s, err := p.load(ctx)
	if err != nil {
		return "", err
	}
	u, err := url.Parse(s.Authorization)
	if err != nil {
		return "", err
	}
	challenge := sha256.Sum256([]byte(a.Verifier))
	q := u.Query()
	q.Set("response_type", "code")
	q.Set("client_id", p.cfg.ClientID)
	q.Set("redirect_uri", p.cfg.RedirectURL)
	q.Set("scope", strings.Join(p.cfg.Scopes, " "))
	q.Set("state", a.State)
	q.Set("nonce", a.Nonce)
	q.Set("code_challenge", base64.RawURLEncoding.EncodeToString(challenge[:]))
	q.Set("code_challenge_method", "S256")
	u.RawQuery = q.Encode()
	return u.String(), nil
}

// Finish trades the code that the provider sent back for who signed in
func (p *Provider) Finish(ctx context.Context, a Attempt, code string) (*Identity, error) {
	s, err := p.load(ctx)
	if err != nil {
		return nil, err
	}
	idToken, accessToken, err := p.trade(ctx, s, a, code)
	if err != nil {
		return nil, err
	}

	claims := jwt.MapClaims{}
	_, err = jwt.ParseWithClaims(idToken, claims, func(t *jwt.Token) (interface{}, error) {
		kid, _ := t.Header["kid"].(string)
		return p.key(ctx, s, kid)
	}, jwt.WithValidMethods(signingMethods), jwt.WithIssuer(s.Issuer), jwt.WithAudience(p.cfg.ClientID),
		jwt.WithExpirationRequired(), jwt.WithLeeway(time.Minute))
	if err != nil {
		return nil, fmt.Errorf("the ID token is not valid: %w", err)
	}
	if nonce := text(claims, "nonce"); subtle.ConstantTimeCompare([]byte(nonce), []byte(a.Nonce)) != 1 {
		return nil, errors.New("the ID token belongs to another sign-in")
	}
	if azp := text(claims, "azp"); azp != "" && azp != p.cfg.ClientID {
		return nil, errors.New("the ID token was made for another application")
	}
	subject := text(claims, "sub")
	if subject == "" {
		return nil, errors.New("the ID token doesn't say who signed in")
	}

	// Some providers leave these out of the ID token
	_, hasGroups := claims[p.cfg.GroupsClaim]
	if (text(claims, "email") == "" || !hasGroups) && s.UserInfo != "" && accessToken != "" {
		more := map[string]interface{}{}
		if err := p.get(ctx, s.UserInfo, accessToken, &more); err != nil {
			return nil, fmt.Errorf("read the person's details: %w", err)
		}
		if text(more, "sub") != subject {
			return nil, errors.New("the person's details are about somebody else")
		}
		// An address and whether it is verified belong together
		if text(claims, "email") == "" {
			claims["email"], claims["email_verified"] = more["email"], more["email_verified"]
		}
		for _, name := range []string{"name", "preferred_username", p.cfg.GroupsClaim} {
			if _, ok := claims[name]; !ok {
				claims[name] = more[name]
			}
		}
	}

	name := text(claims, "name")
	if name == "" {
		name = text(claims, "preferred_username")
	}
	return &Identity{
		Subject:       s.Issuer + "|" + subject,
		Email:         strings.ToLower(strings.TrimSpace(text(claims, "email"))),
		EmailVerified: isTrue(claims["email_verified"]),
		Name:          name,
		Groups:        list(claims[p.cfg.GroupsClaim]),
	}, nil
}

// trade gives the provider the code and gets the tokens
func (p *Provider) trade(ctx context.Context, s *setup, a Attempt, code string) (idToken, accessToken string, err error) {
	form := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"redirect_uri":  {p.cfg.RedirectURL},
		"code_verifier": {a.Verifier},
	}
	inBody := p.cfg.ClientSecret == "" || onlyPost(s.TokenAuth)
	if inBody {
		form.Set("client_id", p.cfg.ClientID)
		if p.cfg.ClientSecret != "" {
			form.Set("client_secret", p.cfg.ClientSecret)
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, s.Token, strings.NewReader(form.Encode()))
	if err != nil {
		return "", "", err
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if !inBody {
		req.SetBasicAuth(url.QueryEscape(p.cfg.ClientID), url.QueryEscape(p.cfg.ClientSecret))
	}
	var answer struct {
		IDToken     string `json:"id_token"`
		AccessToken string `json:"access_token"`
	}
	if err := p.do(req, &answer); err != nil {
		return "", "", fmt.Errorf("trade the code: %w", err)
	}
	if answer.IDToken == "" {
		return "", "", errors.New("the provider sent no ID token; is the openid scope allowed?")
	}
	return answer.IDToken, answer.AccessToken, nil
}

// onlyPost reports whether the secret has to go in the body. Without a list,
// the standard says a header.
func onlyPost(methods []string) bool {
	post := false
	for _, m := range methods {
		if m == "client_secret_basic" {
			return false
		}
		post = post || m == "client_secret_post"
	}
	return post
}

// key returns the provider's key called kid. Providers change their keys now
// and then, so an unknown one makes us ask again.
func (p *Provider) key(ctx context.Context, s *setup, kid string) (interface{}, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if key := pick(p.keys, kid); key != nil {
		return key, nil
	}
	if p.keys != nil && time.Since(p.keysAt) < keysEvery {
		return nil, fmt.Errorf("the provider has no key %q", kid)
	}
	var set struct {
		Keys []json.RawMessage `json:"keys"`
	}
	if err := p.get(ctx, s.Keys, "", &set); err != nil {
		return nil, fmt.Errorf("read the provider's keys: %w", err)
	}
	p.keys, p.keysAt = parseKeys(set.Keys), time.Now()
	if key := pick(p.keys, kid); key != nil {
		return key, nil
	}
	return nil, fmt.Errorf("the provider has no key %q", kid)
}

// pick finds a key. A token may leave out its name when there is only one.
func pick(keys map[string]interface{}, kid string) interface{} {
	if kid == "" && len(keys) == 1 {
		for _, key := range keys {
			return key
		}
	}
	return keys[kid]
}

func (p *Provider) get(ctx context.Context, address, bearer string, out interface{}) error {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return err
	}
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	return p.do(req, out)
}

func (p *Provider) do(req *http.Request, out interface{}) error {
	req.Header.Set("Accept", "application/json")
	resp, err := p.client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxAnswer))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		// Errors have a code that says a lot, such as invalid_client
		var problem struct {
			Error       string `json:"error"`
			Description string `json:"error_description"`
		}
		_ = json.Unmarshal(body, &problem)
		return fmt.Errorf("the provider answered %d %s %s", resp.StatusCode, problem.Error, problem.Description)
	}
	return json.Unmarshal(body, out)
}

func text(claims map[string]interface{}, name string) string {
	s, _ := claims[name].(string)
	return s
}

// isTrue reads a claim that some providers send as text
func isTrue(v interface{}) bool {
	return v == true || v == "true"
}

// list reads a claim with one or more names
func list(v interface{}) []string {
	switch v := v.(type) {
	case string:
		return []string{v}
	case []interface{}:
		var out []string
		for _, item := range v {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}
