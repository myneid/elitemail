package main

import (
	tea "charm.land/bubbletea/v2"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/mail"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/rivo/uniseg"
)

// settingsHome points the account registry at a temporary config directory
// and registers the two accounts twoAccounts opens.
func settingsHome(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	dir, err := sessionDir()
	if err != nil {
		t.Fatal(err)
	}
	for _, email := range []string{"first@example.org", "second@example.org"} {
		file := email + ".refresh"
		if err := saveRefresh(filepath.Join(dir, file), "tok"); err != nil {
			t.Fatal(err)
		}
		r := accountRecord{Email: email, Client: "/tmp/client.json", ClientID: "cid", Scope: scopeFor(true), File: file}
		if err := rememberAccount(r); err != nil {
			t.Fatal(err)
		}
	}
}

func quiet(string) http.RoundTripper {
	return fake(func(r *http.Request) (*http.Response, error) {
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{}`))}, nil
	})
}

func typeText(s *screen, text string) {
	for _, r := range text {
		s.Update(tea.KeyPressMsg{Code: r, Text: string(r)})
	}
}

// TestSettingsModalOpensAndCloses covers reaching the modal and that it
// takes keys away from the mail list underneath.
func TestSettingsModalOpensAndCloses(t *testing.T) {
	settingsHome(t)
	s := twoAccounts(t, quiet)
	s.mail = []message{
		{ID: "a", From: "Ann", Subject: "One", Inbox: true, Account: "first@example.org"},
		{ID: "b", From: "Bob", Subject: "Two", Inbox: true, Account: "second@example.org"},
	}
	if s.panelActive() {
		t.Fatal("modal should start closed")
	}
	s.Update(actionKey(','))
	if !s.panelActive() || s.panel.mode != panelList {
		t.Fatal("comma did not open the modal")
	}
	if len(s.panel.records) != 2 {
		t.Fatal("saved accounts not listed", s.panel.records)
	}
	view := s.View().Content
	for _, want := range []string{"Accounts", "first@example.org", "second@example.org", "read+write"} {
		if !strings.Contains(view, want) {
			t.Fatalf("modal is missing %q", want)
		}
	}
	// The mail view stays visible behind the modal.
	if !strings.Contains(view, "EliteMail") {
		t.Fatal("modal replaced the mail view instead of floating over it")
	}
	// Keys belong to the modal while it is open.
	before := s.pos
	s.Update(actionKey('j'))
	if s.pos != before {
		t.Fatal("j moved the mail selection through the modal")
	}
	if s.panel.pos != 1 {
		t.Fatal("j did not move the modal selection")
	}
	s.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if s.panelActive() {
		t.Fatal("Esc did not close the modal")
	}
	// Esc reaching the mail view again proves input was handed back.
	s.Update(actionKey(','))
	s.Update(actionKey(','))
	if s.panelActive() {
		t.Fatal("comma did not toggle the modal shut")
	}
}

// TestSettingsRenamesAccount checks a saved label reaches both the registry
// and the running sidebar.
func TestSettingsRenamesAccount(t *testing.T) {
	settingsHome(t)
	s := twoAccounts(t, quiet)
	s.Update(actionKey(','))
	s.panel.pos = 0
	s.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if s.panel.mode != panelEdit || s.panel.target != "first@example.org" {
		t.Fatal("edit did not open", s.panel.mode, s.panel.target)
	}
	typeText(s, "Personal")
	if s.panel.values[fieldName] != "Personal" {
		t.Fatal("typing did not reach the name", s.panel.values)
	}
	_, cmd := s.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	if cmd == nil {
		t.Fatal("save not started")
	}
	s.Update(cmd())
	if s.panel.mode != panelList {
		t.Fatal("did not return to the list", s.panel.status)
	}
	rec, err := findAccount("first@example.org")
	if err != nil || rec == nil || rec.Label != "Personal" {
		t.Fatal("label not saved", err, rec)
	}
	if s.boxes[0].label != "Personal" {
		t.Fatal("sidebar label not updated", s.boxes[0].label)
	}
	// The rename shows up where accounts are listed.
	s.closePanel()
	if !strings.Contains(s.view(120, 32), "Personal") {
		t.Fatal("renamed account missing from the sidebar")
	}
	// Renaming one of two accounts that share a local part settles the
	// clash: the renamed one keeps its name and the other no longer needs
	// its full address to stay distinct.
	boxes := []*mailbox{{email: "first@example.org", nameOverride: "Personal"}, {email: "first@other.org"}}
	labelAccounts(boxes)
	if boxes[0].label != "Personal" || boxes[1].label != "first" {
		t.Fatal("unexpected labels", boxes[0].label, boxes[1].label)
	}
	// Without a rename, two matching local parts still fall back to the
	// full address so the two can be told apart.
	plain := []*mailbox{{email: "first@example.org"}, {email: "first@other.org"}}
	labelAccounts(plain)
	if plain[0].label != "first@example.org" || plain[1].label != "first@other.org" {
		t.Fatal("collision not resolved", plain[0].label, plain[1].label)
	}
}

// TestSettingsSignatureOverride proves a signature set here is the one that
// actually leaves with the mail.
func TestSettingsSignatureOverride(t *testing.T) {
	settingsHome(t)
	sent := map[string]string{}
	s := twoAccounts(t, func(email string) http.RoundTripper {
		return fake(func(r *http.Request) (*http.Response, error) {
			body, _ := io.ReadAll(r.Body)
			sent[email] = string(body)
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"id":"ok"}`))}, nil
		})
	})
	s.Update(actionKey(','))
	s.panel.pos = 1
	s.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	s.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	if s.panel.field != fieldSignature {
		t.Fatal("Tab did not reach the signature")
	}
	typeText(s, "Tanguy")
	// Enter adds a line only in the signature field.
	s.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	typeText(s, "EliteMail")
	if s.panel.values[fieldSignature] != "Tanguy\nEliteMail" {
		t.Fatalf("signature %q", s.panel.values[fieldSignature])
	}
	_, cmd := s.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	s.Update(cmd())
	if s.boxes[1].sig() != "Tanguy\nEliteMail" {
		t.Fatal("override not applied to the mailbox", s.boxes[1].sig())
	}
	if s.boxes[0].sig() != "Sent from first@example.org" {
		t.Fatal("override leaked to the other account", s.boxes[0].sig())
	}
	s.closePanel()
	// Replying from that account must use the override, not Gmail's copy.
	s.mail = []message{{ID: "b1", From: "Bob", Subject: "Hello", Inbox: true, Account: "second@example.org",
		threadMeta: threadMeta{ThreadID: "t2", Timestamp: 20, replyHeaders: replyHeaders{Sender: "bob@example.net", MessageID: "<parent@example.net>"}}}}
	s.Update(actionKey('r'))
	if s.draft == nil || !strings.HasSuffix(s.draft.fields[3], "Tanguy\nEliteMail") {
		t.Fatal("reply did not use the override", s.draft)
	}
	s.Update(tea.PasteMsg{Content: "Thanks"})
	s.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	_, send := s.Update(actionKey('y'))
	if send == nil {
		t.Fatal("send not started")
	}
	s.Update(send())
	var out outgoing
	if json.Unmarshal([]byte(sent["second@example.org"]), &out) != nil {
		t.Fatal("nothing sent", sent)
	}
	raw, err := base64.RawURLEncoding.DecodeString(out.Raw)
	if err != nil {
		t.Fatal(err)
	}
	letter, err := mail.ReadMessage(strings.NewReader(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	text, err := io.ReadAll(base64.NewDecoder(base64.StdEncoding, letter.Body))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(text), "Tanguy\r\nEliteMail") {
		t.Fatalf("sent mail did not carry the override: %q", text)
	}
	if strings.Contains(string(text), "Sent from second@example.org") {
		t.Fatal("Gmail signature sent alongside the override")
	}
}

// TestSettingsSignOut covers the confirmation, the refusal to strand the
// app with no account, and cleanup of the signed-out account's mail.
func TestSettingsSignOut(t *testing.T) {
	settingsHome(t)
	s := twoAccounts(t, quiet)
	s.mail = []message{
		{ID: "a", Subject: "Keep", Inbox: true, Account: "first@example.org"},
		{ID: "b", Subject: "Drop", Inbox: true, Account: "second@example.org"},
	}
	s.selectAccount(2)
	s.Update(actionKey(','))
	s.panel.pos = 1
	s.Update(actionKey('x'))
	if s.panel.mode != panelRemove || s.panel.target != "second@example.org" {
		t.Fatal("no confirmation", s.panel.mode)
	}
	// Anything but y keeps the account.
	s.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if s.panel.mode != panelList || len(s.boxes) != 2 {
		t.Fatal("Esc signed the account out anyway")
	}
	s.Update(actionKey('x'))
	_, cmd := s.Update(actionKey('y'))
	if cmd == nil {
		t.Fatal("sign-out not started")
	}
	s.Update(cmd())
	if len(s.boxes) != 1 || s.boxes[0].email != "first@example.org" {
		t.Fatal("account still open", s.boxes)
	}
	if rec, _ := findAccount("second@example.org"); rec != nil {
		t.Fatal("account still registered")
	}
	for _, v := range s.mail {
		if v.Subject == "Drop" {
			t.Fatal("mail from the signed-out account stayed")
		}
	}
	if s.box > len(s.boxes) {
		t.Fatal("selection points at a missing account", s.box)
	}
	// The last account cannot be signed out from inside the app.
	s.panel.pos = 0
	s.Update(actionKey('x'))
	if s.panel.mode == panelRemove {
		t.Fatal("offered to sign out the only account")
	}
	if !strings.Contains(s.panel.status, "only open account") {
		t.Fatal("no explanation", s.panel.status)
	}
}

// TestSettingsAddValidation covers the add form refusing to start a Google
// sign-in it cannot complete.
func TestSettingsAddValidation(t *testing.T) {
	settingsHome(t)
	s := twoAccounts(t, quiet)
	s.Update(actionKey(','))
	s.Update(actionKey('a'))
	if s.panel.mode != panelAdd {
		t.Fatal("add form did not open")
	}
	if cmd := s.startAuth("", true); cmd != nil || !strings.Contains(s.panel.status, "Desktop OAuth") {
		t.Fatal("empty path accepted", s.panel.status)
	}
	if cmd := s.startAuth(filepath.Join(t.TempDir(), "missing.json"), true); cmd != nil || !strings.Contains(s.panel.status, "Cannot read") {
		t.Fatal("missing file accepted", s.panel.status)
	}
	bad := filepath.Join(t.TempDir(), "bad.json")
	if err := os.WriteFile(bad, []byte(`{"web":{}}`), 0600); err != nil {
		t.Fatal(err)
	}
	if cmd := s.startAuth(bad, true); cmd != nil || !strings.Contains(s.panel.status, "Desktop OAuth client JSON") {
		t.Fatal("non-desktop client accepted", s.panel.status)
	}
	// A remote session cannot finish a loopback sign-in, so the modal says
	// so rather than offering a link that cannot work.
	good := filepath.Join(t.TempDir(), "client.json")
	if err := os.WriteFile(good, []byte(`{"installed":{"client_id":"cid","client_secret":"sec"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	s.manualAuth = true
	if cmd := s.startAuth(good, true); cmd != nil || !strings.Contains(s.panel.status, "-add-account") {
		t.Fatal("started a sign-in it cannot finish", s.panel.status)
	}
	s.manualAuth = false
	// Access is explicit, and Space flips it.
	s.panel.field = fieldAccess
	s.panel.write = true
	s.Update(tea.KeyPressMsg{Code: ' ', Text: " "})
	if s.panel.write {
		t.Fatal("Space did not toggle access")
	}
	if !strings.Contains(s.panelView(100, 30), "read-only") {
		t.Fatal("access not shown")
	}
}

// TestSettingsRegistryRoundTrip checks the new fields survive a save and
// that an older registry without them still loads.
func TestSettingsRegistryRoundTrip(t *testing.T) {
	settingsHome(t)
	if _, err := editAccount("first@example.org", func(l, sg *string) { *l, *sg = "  Personal  ", "Line one\nLine two" }); err != nil {
		t.Fatal(err)
	}
	rec, err := findAccount("first@example.org")
	if err != nil || rec == nil {
		t.Fatal(err)
	}
	if rec.Label != "Personal" {
		t.Fatalf("label not trimmed: %q", rec.Label)
	}
	if rec.Signature != "Line one\nLine two" {
		t.Fatalf("signature %q", rec.Signature)
	}
	// Editing must not disturb the fields a login depends on.
	if rec.ClientID != "cid" || rec.File != "first@example.org.refresh" || rec.Scope != scopeFor(true) {
		t.Fatal("edit damaged the login", rec)
	}
	if _, err := editAccount("nobody@example.org", func(l, sg *string) {}); err == nil {
		t.Fatal("edited an account that is not signed in")
	}
	// A registry written by an older build has no label or signature.
	path, _ := registryPath()
	old := `[{"email":"old@example.org","client":"/tmp/c.json","client_id":"cid","scope":"` + readScope + `","file":"old.refresh"}]`
	if err := os.WriteFile(path, []byte(old), 0600); err != nil {
		t.Fatal(err)
	}
	list, err := loadRegistry()
	if err != nil || len(list) != 1 {
		t.Fatal("old registry rejected", err, list)
	}
	if list[0].Label != "" || list[0].Signature != "" || list[0].access() != "read-only" {
		t.Fatal("unexpected defaults", list[0])
	}
	if list[0].name() != "old" {
		t.Fatal("fell back to the wrong name", list[0].name())
	}
}

// TestSettingsFitsTerminal keeps the modal inside the screen at the sizes
// EliteMail supports.
func TestSettingsFitsTerminal(t *testing.T) {
	settingsHome(t)
	s := twoAccounts(t, quiet)
	s.Update(actionKey(','))
	s.panel.status = strings.Repeat("a very long status message ", 6)
	for _, size := range [][2]int{{32, 9}, {40, 16}, {80, 24}, {120, 40}, {200, 60}} {
		w, h := size[0], size[1]
		s.w, s.h = w, h
		box := s.panelView(w, h)
		lines := strings.Split(box, "\n")
		for i, line := range lines {
			if got := uniseg.StringWidth(ansiless(line)); got > w {
				t.Fatalf("%dx%d line %d is %d columns wide", w, h, i, got)
			}
		}
		if len(lines) > h {
			t.Fatalf("%dx%d modal is %d lines tall", w, h, len(lines))
		}
		// Every row must be the same width, or the border breaks up.
		first := uniseg.StringWidth(ansiless(lines[0]))
		for i, line := range lines {
			if got := uniseg.StringWidth(ansiless(line)); got != first {
				t.Fatalf("%dx%d row %d is %d wide, border is %d", w, h, i, got, first)
			}
		}
		full := s.View().Content
		for i, line := range strings.Split(full, "\n") {
			if got := uniseg.StringWidth(ansiless(line)); got > w {
				t.Fatalf("%dx%d composed line %d is %d columns wide", w, h, i, got)
			}
		}
	}
}

// TestSettingsOfflineDemo keeps the demo from pretending it can manage
// real accounts.
func TestSettingsOfflineDemo(t *testing.T) {
	settingsHome(t)
	s := &screen{ctx: context.Background(), model: demo(), w: 100, h: 30}
	s.openPanel()
	for _, k := range []rune{'a', 'x'} {
		s.panel.status = ""
		s.Update(actionKey(k))
		if s.panel.mode != panelList {
			t.Fatalf("%c acted offline", k)
		}
		if !strings.Contains(s.panel.status, "-login") {
			t.Fatalf("%c gave no explanation: %q", k, s.panel.status)
		}
	}
	s.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if s.panel.mode != panelList {
		t.Fatal("opened an editor for a demo account")
	}
}
