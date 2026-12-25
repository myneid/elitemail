package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"golang.org/x/oauth2"
)

func TestRemoteRedirect(t *testing.T) {
	const base = "http://127.0.0.1:12345/callback"
	code, err := redirectCode(base+"?state=s&code=4%2Fabc%2B&scope=gmail\r\n", base, "s")
	if err != nil || code != "4/abc+" {
		t.Fatal(code, err)
	}
	for _, raw := range []string{"code", "http://localhost:12345/callback?state=s&code=c", base + "?state=x&code=c", base + "?state=s&error=access_denied", base + "?state=s", base + "?state=s&code=c&code=d", base + "?state=s&state=x&code=c", base + "?state=s&code=%zz"} {
		if c, e := redirectCode(raw, base, "s"); e == nil || c != "" {
			t.Errorf("accepted %q", raw)
		}
	}
}

// oauthStub stands in for Google's token endpoint.
func oauthStub(t *testing.T) (oauth2.Config, *int) {
	t.Helper()
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if err := r.ParseForm(); err != nil {
			http.Error(w, "bad form", 400)
			return
		}
		if r.FormValue("code") == "" || r.FormValue("code_verifier") == "" {
			http.Error(w, "missing code or PKCE verifier", 400)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Write([]byte(`{"access_token":"at","refresh_token":"rt","token_type":"Bearer","expires_in":3600}`))
	}))
	t.Cleanup(srv.Close)
	return oauth2.Config{
		ClientID:     "cid",
		ClientSecret: "secret",
		Scopes:       []string{scopeFor(true)},
		Endpoint:     oauth2.Endpoint{AuthURL: "https://accounts.google.com/o/oauth2/v2/auth", TokenURL: srv.URL, AuthStyle: oauth2.AuthStyleInParams},
	}, &calls
}

// TestConsentBrowserFlow covers the in-app sign-in: the link it shows, the
// loopback redirect it listens on, and the code exchange.
func TestConsentBrowserFlow(t *testing.T) {
	cfg, calls := oauthStub(t)
	p, err := beginConsent(cfg, false)
	if err != nil {
		t.Fatal(err)
	}
	defer p.close()
	link, err := url.Parse(p.link)
	if err != nil {
		t.Fatal(err)
	}
	q := link.Query()
	if q.Get("scope") != scopeFor(true) {
		t.Fatal("wrong scope requested", q.Get("scope"))
	}
	if q.Get("code_challenge") == "" || q.Get("code_challenge_method") != "S256" {
		t.Fatal("sign-in link is not PKCE protected", q)
	}
	if q.Get("access_type") != "offline" {
		t.Fatal("no refresh token will be issued", q.Get("access_type"))
	}
	if !strings.HasPrefix(q.Get("redirect_uri"), "http://127.0.0.1:") {
		t.Fatal("redirect is not loopback", q.Get("redirect_uri"))
	}
	if q.Get("state") != p.state {
		t.Fatal("state mismatch")
	}
	// A redirect carrying the wrong state is refused and delivers nothing.
	res, err := http.Get(p.redirect() + "?state=wrong&code=nope")
	if err != nil {
		t.Fatal(err)
	}
	res.Body.Close()
	if res.StatusCode != 400 {
		t.Fatal("forged state accepted", res.StatusCode)
	}
	if len(p.codes) != 0 {
		t.Fatal("forged redirect delivered a code")
	}
	// The real redirect completes the sign-in.
	go func() {
		r, err := http.Get(p.redirect() + "?state=" + url.QueryEscape(p.state) + "&code=abc123")
		if err == nil {
			r.Body.Close()
		}
	}()
	token, err := p.wait(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if token.RefreshToken != "rt" || token.AccessToken != "at" {
		t.Fatal("unexpected token", token)
	}
	if *calls != 1 {
		t.Fatal("token endpoint calls", *calls)
	}
}

// TestConsentCancel proves closing the modal releases a pending sign-in
// instead of parking a goroutine for the whole consent window.
func TestConsentCancel(t *testing.T) {
	cfg, _ := oauthStub(t)
	p, err := beginConsent(cfg, false)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := p.wait(context.Background())
		done <- err
	}()
	p.close()
	p.close() // closing twice must not panic
	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "cancelled") {
			t.Fatal("unexpected result", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("cancelling the sign-in did not release the wait")
	}
}

// TestConsentManualNeedsPaste keeps the pasted-redirect flow from being
// waited on as if it had a local listener.
func TestConsentManualNeedsPaste(t *testing.T) {
	cfg, _ := oauthStub(t)
	p, err := beginConsent(cfg, true)
	if err != nil {
		t.Fatal(err)
	}
	defer p.close()
	if p.codes != nil || p.listener != nil {
		t.Fatal("manual sign-in should not hold a listener")
	}
	if _, err := p.wait(context.Background()); err == nil {
		t.Fatal("waited on a sign-in with no listener")
	}
	// The pasted address still completes it.
	code, err := redirectCode(p.redirect()+"?state="+url.QueryEscape(p.state)+"&code=xyz", p.redirect(), p.state)
	if err != nil {
		t.Fatal(err)
	}
	token, err := p.exchange(context.Background(), code)
	if err != nil || token.RefreshToken != "rt" {
		t.Fatal(token, err)
	}
}
