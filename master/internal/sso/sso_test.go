package sso_test

import (
	"context"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/golang-jwt/jwt/v5"

	"github.com/stealthy-developer/UptimeHub/master/internal/sso"
	"github.com/stealthy-developer/UptimeHub/master/internal/sso/ssotest"
)

const redirect = "https://status.example.com/api/admin/sso/callback"

func client(p *ssotest.Provider) *sso.Provider {
	p.RedirectURL = redirect
	return sso.NewProvider(sso.Config{
		Issuer: p.URL, ClientID: ssotest.ClientID, ClientSecret: ssotest.ClientSecret,
		RedirectURL: redirect, Scopes: []string{"openid", "email"}, GroupsClaim: "groups",
	})
}

// signIn goes to the provider and comes back with a code
func signIn(t *testing.T, c *sso.Provider) (sso.Attempt, string) {
	t.Helper()
	attempt, err := sso.NewAttempt()
	if err != nil {
		t.Fatal(err)
	}
	address, err := c.SignInURL(context.Background(), attempt)
	if err != nil {
		t.Fatal(err)
	}
	browser := http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	resp, err := browser.Get(address)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	back, err := resp.Location()
	if err != nil {
		t.Fatalf("status %d: %v", resp.StatusCode, err)
	}
	if !strings.HasPrefix(back.String(), redirect) || !attempt.SameState(back.Query().Get("state")) {
		t.Fatalf("came back to %s", back)
	}
	return attempt, back.Query().Get("code")
}

func TestFinish(t *testing.T) {
	p := ssotest.New(t)
	p.Claims = jwt.MapClaims{"email": "Ali@Example.com", "email_verified": true, "name": "Ali", "groups": []string{"ops", "dev"}}
	c := client(p)
	attempt, code := signIn(t, c)
	got, err := c.Finish(context.Background(), attempt, code)
	if err != nil {
		t.Fatal(err)
	}
	want := &sso.Identity{Subject: p.URL + "|ali", Email: "ali@example.com", EmailVerified: true, Name: "Ali", Groups: []string{"ops", "dev"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v, want %+v", got, want)
	}
	if _, err := c.Finish(context.Background(), attempt, code); err == nil {
		t.Error("the same code worked twice")
	}
}

func TestFinishAsksForMissingDetails(t *testing.T) {
	p := ssotest.New(t)
	p.UserInfo = map[string]interface{}{"sub": "ali", "email": "ali@example.com", "email_verified": "true", "preferred_username": "ali", "groups": "ops"}
	c := client(p)
	attempt, code := signIn(t, c)
	got, err := c.Finish(context.Background(), attempt, code)
	if err != nil || !got.EmailVerified || got.Name != "ali" || !reflect.DeepEqual(got.Groups, []string{"ops"}) {
		t.Fatalf("got %+v, %v", got, err)
	}

	p.UserInfo["sub"] = "eve"
	attempt, code = signIn(t, c)
	if _, err := c.Finish(context.Background(), attempt, code); err == nil {
		t.Error("took somebody else's details")
	}
}

func TestFinishRefusesBadTokens(t *testing.T) {
	for name, claims := range map[string]jwt.MapClaims{
		"another provider":       {"iss": "https://evil.example.com"},
		"another application":    {"aud": "wiki"},
		"made for another":       {"aud": []string{ssotest.ClientID, "wiki"}, "azp": "wiki"},
		"another sign-in":        {"nonce": "x"},
		"too old":                {"exp": time.Now().Add(-time.Hour).Unix()},
		"without an end":         {"exp": nil},
		"doesn't say who it was": {"sub": ""},
	} {
		t.Run(name, func(t *testing.T) {
			p := ssotest.New(t)
			p.Claims = jwt.MapClaims{"email": "ali@example.com", "groups": []string{}}
			for k, v := range claims {
				p.Claims[k] = v
			}
			c := client(p)
			attempt, code := signIn(t, c)
			if got, err := c.Finish(context.Background(), attempt, code); err == nil {
				t.Errorf("accepted: %+v", got)
			}
		})
	}
}

func TestFinishChecksTheSignature(t *testing.T) {
	p := ssotest.New(t)
	p.Claims = jwt.MapClaims{"email": "ali@example.com", "groups": []string{}}
	listed := p.Listed
	p.NewKey(t)
	p.Listed = listed // signed with a key that isn't the provider's
	c := client(p)
	attempt, code := signIn(t, c)
	if _, err := c.Finish(context.Background(), attempt, code); err == nil {
		t.Fatal("accepted a token that the provider didn't sign")
	}
}

func TestWrongIssuer(t *testing.T) {
	p := ssotest.New(t)
	c := sso.NewProvider(sso.Config{Issuer: p.URL + "/", ClientID: ssotest.ClientID})
	attempt, _ := sso.NewAttempt()
	if _, err := c.SignInURL(context.Background(), attempt); err == nil || !strings.Contains(err.Error(), "OIDC_ISSUER") {
		t.Errorf("err = %v, want one that names the setting", err)
	}
}

func TestStateOfNoAttempt(t *testing.T) {
	if (sso.Attempt{}).SameState("") {
		t.Error("an empty state counts as the same")
	}
}
