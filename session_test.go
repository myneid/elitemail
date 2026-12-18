package main

import (
	"context"
	"golang.org/x/oauth2"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type fakeRefresh struct {
	status int
	body   string
}

func (f fakeRefresh) RoundTrip(r *http.Request) (*http.Response, error) {
	return &http.Response{StatusCode: f.status, Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(strings.NewReader(f.body))}, nil
}
func TestRememberLogin(t *testing.T) {
	p := filepath.Join(t.TempDir(), "sessions", "test")
	cfg := oauth2.Config{ClientID: "test", Scopes: []string{readScope}, Endpoint: oauth2.Endpoint{TokenURL: "https://example.invalid/token", AuthStyle: oauth2.AuthStyleInParams}}
	a, _ := sessionPath(cfg, "desktop")
	cfg.Scopes[0] = "write"
	b, _ := sessionPath(cfg, "desktop")
	if a == b {
		t.Fatal("scope collision")
	}
	if err := saveRefresh(p, "old"); err != nil {
		t.Fatal(err)
	}
	check := func(status int, body string) (*oauth2.Token, error) {
		ctx := context.WithValue(context.Background(), oauth2.HTTPClient, &http.Client{Transport: fakeRefresh{status, body}})
		return resume(ctx, cfg, p)
	}
	tok, err := check(200, `{"access_token":"ok","refresh_token":"new","expires_in":3600}`)
	if err != nil || tok == nil || tok.AccessToken != "ok" {
		t.Fatal(err)
	}
	if tok, err = check(503, `{"error":"temporarily_unavailable"}`); err == nil {
		t.Fatal("outage triggered sign-in")
	}
	if tok, err = check(400, `{"error":"invalid_grant"}`); err != nil || tok != nil {
		t.Fatal("expected new login")
	}
	data, err := os.ReadFile(p)
	if err != nil || string(data) != "new" {
		t.Fatal("rotation failed")
	}
	info, err := os.Stat(p)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("unsafe permissions")
	}
}
