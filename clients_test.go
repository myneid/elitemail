package main

import (
	tea "charm.land/bubbletea/v2"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testClientID = "123456789-abcdefghijk.apps.googleusercontent.com"

func clientJSON(t *testing.T, id string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "client.json")
	body := `{"installed":{"client_id":"` + id + `","client_secret":"sec","redirect_uris":["http://localhost"]}}`
	if err := os.WriteFile(path, []byte(body), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

// noBrowser stops a test launching a real browser during sign-in.
func noBrowser(t *testing.T) *string {
	t.Helper()
	var opened string
	real := openBrowser
	openBrowser = func(_ context.Context, link string) { opened = link }
	t.Cleanup(func() { openBrowser = real })
	return &opened
}

// TestClientStore covers remembering the OAuth client privately and
// finding it again by ID.
func TestClientStore(t *testing.T) {
	settingsHome(t)
	if list, err := loadClients(); err != nil || len(list) != 0 {
		t.Fatal("expected no saved clients", err, list)
	}
	if _, ok := knownClient(); ok {
		t.Fatal("found a client before any was saved")
	}
	c, err := desktopClient(clientJSON(t, testClientID))
	if err != nil {
		t.Fatal(err)
	}
	if c.ID != testClientID || c.Secret != "sec" || c.Source == "" {
		t.Fatal("client not parsed", c)
	}
	if err := rememberClient(c); err != nil {
		t.Fatal(err)
	}
	// Saving twice updates rather than duplicating.
	if err := rememberClient(c); err != nil {
		t.Fatal(err)
	}
	list, err := loadClients()
	if err != nil || len(list) != 1 {
		t.Fatal("client not stored once", err, list)
	}
	path, _ := clientsPath()
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("client secret must stay private")
	}
	got, ok := clientByID(testClientID)
	if !ok || got.Secret != "sec" {
		t.Fatal("client not found by id", got)
	}
	if _, ok := clientByID("other"); ok {
		t.Fatal("found a client that was never saved")
	}
	if found, ok := knownClient(); !ok || found.ID != testClientID {
		t.Fatal("knownClient missed it", found)
	}
	if c.short() != "abcdefghijk" {
		t.Fatalf("short id %q", c.short())
	}
	if cfg := c.config(true); cfg.ClientID != testClientID || cfg.Scopes[0] != scopeFor(true) {
		t.Fatal("config", cfg)
	}
	if _, err := desktopClient(filepath.Join(t.TempDir(), "nope.json")); err == nil {
		t.Fatal("accepted a missing file")
	}
	web := filepath.Join(t.TempDir(), "web.json")
	if err := os.WriteFile(web, []byte(`{"web":{"client_id":"x","client_secret":"y"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := desktopClient(web); err == nil {
		t.Fatal("accepted a web client")
	}
}

// TestClientSurvivesMissingFile is the bug this store fixes: a saved login
// used to read the downloaded client JSON on every start, so moving that
// file broke every account.
func TestClientSurvivesMissingFile(t *testing.T) {
	settingsHome(t)
	path := clientJSON(t, testClientID)
	c, err := desktopClient(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := rememberClient(c); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	r := accountRecord{Email: "me@example.org", Client: path, ClientID: testClientID, Scope: scopeFor(true), File: "me.refresh"}
	got, err := resolveClient(r)
	if err != nil || got.Secret != "sec" {
		t.Fatal("login did not survive the client file going away", err, got)
	}
}

// TestClientFallsBackToFile covers an account list written before the
// client store existed: the file is read once and remembered.
func TestClientFallsBackToFile(t *testing.T) {
	settingsHome(t)
	path := clientJSON(t, testClientID)
	r := accountRecord{Email: "me@example.org", Client: path, ClientID: testClientID, Scope: scopeFor(true), File: "me.refresh"}
	got, err := resolveClient(r)
	if err != nil || got.ID != testClientID {
		t.Fatal("could not read the original client file", err, got)
	}
	if _, ok := clientByID(testClientID); !ok {
		t.Fatal("client was not remembered for next time")
	}
	// A record whose file now holds a different client is refused rather
	// than silently signing in as something else.
	swapped := accountRecord{Email: "me@example.org", Client: clientJSON(t, "other.apps.googleusercontent.com"), ClientID: "stale", File: "me.refresh", Scope: readScope}
	if _, err := resolveClient(swapped); err == nil {
		t.Fatal("accepted a swapped OAuth client")
	}
	// With neither a stored client nor a path there is nothing to use.
	if _, err := resolveClient(accountRecord{Email: "me@example.org", ClientID: "unknown"}); err == nil {
		t.Fatal("resolved an account with no client at all")
	}
}

// TestSettingsAddReusesSavedClient is the point of the change: once
// EliteMail knows a client, adding an account is a Google sign-in with no
// file to find.
func TestSettingsAddReusesSavedClient(t *testing.T) {
	settingsHome(t)
	if err := rememberClient(oauthClient{ID: testClientID, Secret: "sec", Source: "/tmp/client.json"}); err != nil {
		t.Fatal(err)
	}
	opened := noBrowser(t)
	s := twoAccounts(t, quiet)
	s.Update(actionKey(','))
	s.Update(actionKey('a'))
	if s.panel.mode != panelAdd {
		t.Fatal("add form did not open")
	}
	if s.panel.needClient {
		t.Fatal("still asking for a client JSON file")
	}
	if s.panel.field != fieldAccess {
		t.Fatal("focus should start on the access choice", s.panel.field)
	}
	view := s.panelView(100, 30)
	if !strings.Contains(view, "Sign in with Google") {
		t.Fatal("add form does not offer a plain sign-in\n" + view)
	}
	if strings.Contains(view, "OAuth client JSON:") {
		t.Fatal("add form still asks for a path\n" + view)
	}
	if !strings.Contains(view, "abcdefghijk") {
		t.Fatal("add form does not name the client it will use\n" + view)
	}
	// Enter goes straight to Google.
	_, cmd := s.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil {
		t.Fatal("Enter did not start the sign-in")
	}
	if s.panel.mode != panelAuth || s.panel.link == "" {
		t.Fatal("no consent in progress", s.panel.mode)
	}
	if *opened != s.panel.link {
		t.Fatal("browser was not pointed at the sign-in", *opened)
	}
	if !strings.Contains(s.panel.link, testClientID) {
		t.Fatal("signed in with the wrong client", s.panel.link)
	}
	if !strings.Contains(s.panelView(100, 30), "open this link") {
		t.Fatal("link not offered as a fallback")
	}
	// Esc abandons it and leaves nothing behind.
	s.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if s.panel.mode != panelList || s.panel.auth != nil || s.panel.link != "" {
		t.Fatal("cancel left a sign-in in progress", s.panel.mode)
	}
	if len(s.boxes) != 2 {
		t.Fatal("cancelled sign-in added an account", s.boxes)
	}
}

// TestSettingsAddFirstClient covers a first run, where there is no saved
// client and the form has to ask for one.
func TestSettingsAddFirstClient(t *testing.T) {
	settingsHome(t)
	noBrowser(t)
	s := twoAccounts(t, quiet)
	s.Update(actionKey(','))
	s.Update(actionKey('a'))
	if !s.panel.needClient || s.panel.field != fieldClient {
		t.Fatal("first run should ask for a client file", s.panel.needClient, s.panel.field)
	}
	view := s.panelView(100, 30)
	if !strings.Contains(view, "OAuth client JSON:") {
		t.Fatal("no path field\n" + view)
	}
	if !strings.Contains(view, "remembered for later accounts") {
		t.Fatal("does not say it only has to be done once\n" + view)
	}
	// Signing in with a file remembers the client for next time.
	path := clientJSON(t, testClientID)
	typeText(s, path)
	_, cmd := s.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil || s.panel.mode != panelAuth {
		t.Fatal("sign-in did not start", s.panel.status)
	}
	if !strings.Contains(s.panel.link, testClientID) {
		t.Fatal("wrong client", s.panel.link)
	}
	s.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	// Ctrl+O reaches the path field again when a client is already known.
	if err := rememberClient(oauthClient{ID: testClientID, Secret: "sec"}); err != nil {
		t.Fatal(err)
	}
	s.Update(actionKey('a'))
	if s.panel.needClient {
		t.Fatal("asked for a file although one is saved")
	}
	s.Update(tea.KeyPressMsg{Code: 'o', Mod: tea.ModCtrl})
	if !s.panel.needClient || s.panel.field != fieldClient {
		t.Fatal("Ctrl+O did not offer another client")
	}
}

// TestAddClientChoice covers which client a new account signs in with.
func TestAddClientChoice(t *testing.T) {
	settingsHome(t)
	if _, err := addClient(""); err == nil {
		t.Fatal("agreed to sign in with no client at all")
	}
	path := clientJSON(t, testClientID)
	c, err := addClient(path)
	if err != nil || c.ID != testClientID {
		t.Fatal(err, c)
	}
	if err := rememberClient(c); err != nil {
		t.Fatal(err)
	}
	reused, err := addClient("")
	if err != nil || reused.ID != testClientID {
		t.Fatal("did not reuse the saved client", err, reused)
	}
	// A named file still wins, so another client can be used on purpose.
	other := clientJSON(t, "other-zzz.apps.googleusercontent.com")
	picked, err := addClient(other)
	if err != nil || picked.ID != "other-zzz.apps.googleusercontent.com" {
		t.Fatal("named client ignored", err, picked)
	}
}
