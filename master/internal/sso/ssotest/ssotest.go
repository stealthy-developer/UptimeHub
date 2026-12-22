// Package ssotest is a small OpenID Connect provider for tests
package ssotest

import (
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"math/big"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

// The client that Provider knows
const (
	ClientID     = "uptimehub"
	ClientSecret = "a secret with + and /"
)

// Provider signs in whoever Claims describes, without asking
type Provider struct {
	*httptest.Server
	Claims   jwt.MapClaims // in the ID token, over the usual ones
	UserInfo map[string]interface{}
	Key      *rsa.PrivateKey // signs
	Kid      string
	Listed   *rsa.PublicKey // what the provider says its key is
	Refuse   bool           // the person presses Cancel
	// RedirectURL is the only address it sends people back to
	RedirectURL string

	attempts map[string]url.Values // code -> how the sign-in was started
}

// New starts a Provider
func New(t *testing.T) *Provider {
	t.Helper()
	p := &Provider{Kid: "one", attempts: map[string]url.Values{}}
	p.NewKey(t)
	mux := http.NewServeMux()
	mux.HandleFunc("/.well-known/openid-configuration", func(w http.ResponseWriter, _ *http.Request) {
		answer(w, http.StatusOK, map[string]string{
			"issuer":                 p.URL,
			"authorization_endpoint": p.URL + "/authorize?tenant=1",
			"token_endpoint":         p.URL + "/token",
			"userinfo_endpoint":      p.URL + "/userinfo",
			"jwks_uri":               p.URL + "/keys",
		})
	})
	mux.HandleFunc("/keys", func(w http.ResponseWriter, _ *http.Request) {
		answer(w, http.StatusOK, map[string]interface{}{"keys": []interface{}{
			map[string]string{"kty": "oct", "kid": "other"},
			map[string]string{"kty": "RSA", "use": "sig", "kid": p.Kid, "n": encode(p.Listed.N.Bytes()), "e": encode(big.NewInt(int64(p.Listed.E)).Bytes())},
		}})
	})
	mux.HandleFunc("/authorize", func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		if q.Get("tenant") != "1" || q.Get("client_id") != ClientID || q.Get("response_type") != "code" || q.Get("code_challenge_method") != "S256" ||
			q.Get("redirect_uri") != p.RedirectURL {
			http.Error(w, "bad request", http.StatusBadRequest)
			return
		}
		back := url.Values{"state": {q.Get("state")}}
		if p.Refuse {
			back.Set("error", "access_denied")
		} else {
			code := encode([]byte(q.Get("state")))[:12]
			p.attempts[code] = q
			back.Set("code", code)
		}
		http.Redirect(w, r, p.RedirectURL+"?"+back.Encode(), http.StatusFound)
	})
	mux.HandleFunc("/token", p.token)
	mux.HandleFunc("/userinfo", func(w http.ResponseWriter, r *http.Request) {
		if p.UserInfo == nil || r.Header.Get("Authorization") != "Bearer access" {
			answer(w, http.StatusUnauthorized, map[string]string{"error": "invalid_token"})
			return
		}
		answer(w, http.StatusOK, p.UserInfo)
	})
	p.Server = httptest.NewServer(mux)
	t.Cleanup(p.Close)
	return p
}

// NewKey gives the provider another key, and lists it
func (p *Provider) NewKey(t *testing.T) {
	t.Helper()
	key, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	p.Key, p.Listed = key, &key.PublicKey
}

func (p *Provider) token(w http.ResponseWriter, r *http.Request) {
	id, secret, _ := r.BasicAuth()
	id, _ = url.QueryUnescape(id)
	secret, _ = url.QueryUnescape(secret)
	if id != ClientID || secret != ClientSecret {
		answer(w, http.StatusUnauthorized, map[string]string{"error": "invalid_client"})
		return
	}
	code := r.PostFormValue("code")
	started, ok := p.attempts[code]
	delete(p.attempts, code)
	challenge := sha256.Sum256([]byte(r.PostFormValue("code_verifier")))
	if !ok || started.Get("code_challenge") != encode(challenge[:]) || started.Get("redirect_uri") != r.PostFormValue("redirect_uri") {
		answer(w, http.StatusBadRequest, map[string]string{"error": "invalid_grant"})
		return
	}
	claims := jwt.MapClaims{
		"iss": p.URL, "aud": ClientID, "sub": "ali", "nonce": started.Get("nonce"),
		"iat": time.Now().Unix(), "exp": time.Now().Add(time.Hour).Unix(),
	}
	for name, value := range p.Claims {
		claims[name] = value
	}
	token := jwt.NewWithClaims(jwt.SigningMethodRS256, claims)
	token.Header["kid"] = p.Kid
	signed, err := token.SignedString(p.Key)
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	answer(w, http.StatusOK, map[string]string{"id_token": signed, "access_token": "access", "token_type": "Bearer"})
}

func answer(w http.ResponseWriter, status int, body interface{}) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func encode(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }
