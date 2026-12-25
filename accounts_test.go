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

	"golang.org/x/oauth2"
)

// TestAccountRegistry covers adding, listing and signing out of accounts.
func TestAccountRegistry(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	list, err := loadRegistry()
	if err != nil || len(list) != 0 {
		t.Fatal("expected an empty registry", err)
	}
	dir, err := sessionDir()
	if err != nil {
		t.Fatal(err)
	}
	for _, email := range []string{"one@example.org", "two@example.org"} {
		if err := saveRefresh(filepath.Join(dir, email+".refresh"), "token-"+email); err != nil {
			t.Fatal(err)
		}
		r := accountRecord{Email: email, Client: "/tmp/client.json", ClientID: "cid", Scope: readScope, File: email + ".refresh"}
		if err := rememberAccount(r); err != nil {
			t.Fatal(err)
		}
	}
	if list, err = loadRegistry(); err != nil || len(list) != 2 {
		t.Fatal("accounts not stored", err, list)
	}
	// Re-registering the same address updates it instead of duplicating.
	if err := rememberAccount(list[0]); err != nil {
		t.Fatal(err)
	}
	if list, _ = loadRegistry(); len(list) != 2 {
		t.Fatal("duplicate account")
	}
	path, _ := registryPath()
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("account list must stay private")
	}
	if text := describeAccounts(list); !strings.Contains(text, "one@example.org") || !strings.Contains(text, "read-only") {
		t.Fatal(text)
	}
	gone, err := forgetAccount("ONE@example.org")
	if err != nil || !gone {
		t.Fatal("sign-out failed", err)
	}
	if list, _ = loadRegistry(); len(list) != 1 || list[0].Email != "two@example.org" {
		t.Fatal("wrong account removed", list)
	}
	if _, err := os.Stat(filepath.Join(dir, "one@example.org.refresh")); !os.IsNotExist(err) {
		t.Fatal("refresh token left behind")
	}
	if gone, _ = forgetAccount("missing@example.org"); gone {
		t.Fatal("removed an unknown account")
	}
}

// Two accounts sharing one OAuth client must not share a token file.
func TestAccountSessionFiles(t *testing.T) {
	cfg := oauth2.Config{ClientID: "cid", Scopes: []string{readScope}}
	a := accountSessionFile(cfg, "one@example.org")
	b := accountSessionFile(cfg, "two@example.org")
	if a == b {
		t.Fatal("account collision")
	}
	if a != accountSessionFile(cfg, "ONE@example.org") {
		t.Fatal("address case changed the token file")
	}
	cfg.Scopes = []string{scopeFor(true)}
	if a == accountSessionFile(cfg, "one@example.org") {
		t.Fatal("scope collision")
	}
}

func TestAccountLabels(t *testing.T) {
	boxes := []*mailbox{{email: "tanguy@example.org"}, {email: "work@example.net"}}
	labelAccounts(boxes)
	if boxes[0].label != "tanguy" || boxes[1].label != "work" {
		t.Fatal("short labels", boxes[0].label, boxes[1].label)
	}
	same := []*mailbox{{email: "info@example.org"}, {email: "info@example.net"}}
	labelAccounts(same)
	if same[0].label != "info@example.org" || same[1].label != "info@example.net" {
		t.Fatal("ambiguous labels not expanded")
	}
}

// twoAccounts builds a live screen with two signed-in accounts.
func twoAccounts(t *testing.T, rt func(string) http.RoundTripper) *screen {
	t.Helper()
	s := &screen{ctx: context.Background(), w: 120, h: 32}
	s.live = true
	s.writable = true
	var boxes []*mailbox
	for _, email := range []string{"first@example.org", "second@example.org"} {
		b := &mailbox{email: email, g: newGmail("tok-" + email), write: true, signature: "Sent from " + email}
		b.g.client.Transport = rt(email)
		boxes = append(boxes, b)
	}
	labelAccounts(boxes)
	s.boxes = boxes
	return s
}

// TestMergedInbox checks that accounts merge, separate and stay labelled.
func TestMergedInbox(t *testing.T) {
	s := twoAccounts(t, func(string) http.RoundTripper { return nil })
	s.mail = []message{
		{ID: "a1", From: "Ann", Subject: "First account mail", Inbox: true, Account: "first@example.org", threadMeta: threadMeta{Timestamp: 10}},
		{ID: "b1", From: "Bob", Subject: "Second account mail", Inbox: true, Account: "second@example.org", threadMeta: threadMeta{Timestamp: 20}},
	}
	s.sortMail()
	if rows := s.visible(); len(rows) != 2 || rows[0].ID != "b1" {
		t.Fatal("merged inbox is not newest first", rows)
	}
	view := s.View().Content
	if !strings.Contains(view, "first") || !strings.Contains(view, "second") || !strings.Contains(view, "All accounts") {
		t.Fatal("account labels missing from the merged view")
	}
	s.selectAccount(1)
	if rows := s.visible(); len(rows) != 1 || rows[0].ID != "a1" {
		t.Fatal("single account view", rows)
	}
	if v := s.View().Content; !strings.Contains(v, "first@example.org") {
		t.Fatal("selected account not shown")
	}
	s.cycleAccount()
	if s.box != 2 {
		t.Fatal("cycle", s.box)
	}
	if rows := s.visible(); len(rows) != 1 || rows[0].ID != "b1" {
		t.Fatal("second account view", rows)
	}
	s.cycleAccount()
	if s.box != allAccounts || len(s.visible()) != 2 {
		t.Fatal("cycle back to merged")
	}
	s.Update(tea.KeyPressMsg{Code: 'm', Text: "m"})
	if s.box != 1 || len(s.visible()) != 1 {
		t.Fatal("m did not switch accounts", s.box)
	}
}

// Identical Gmail thread IDs in two accounts must stay separate rows, and an
// action on one account must not touch the other.
func TestThreadIDsDoNotCollide(t *testing.T) {
	var hit string
	s := twoAccounts(t, func(email string) http.RoundTripper {
		return fake(func(r *http.Request) (*http.Response, error) {
			hit = email
			if !strings.HasSuffix(r.URL.Path, "/threads/shared/modify") {
				t.Fatal(r.URL)
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"id":"shared"}`))}, nil
		})
	})
	s.mail = []message{
		{ID: "a1", From: "Ann", Inbox: true, Account: "first@example.org", threadMeta: threadMeta{ThreadID: "shared", Timestamp: 10}},
		{ID: "b1", From: "Bob", Inbox: true, Account: "second@example.org", threadMeta: threadMeta{ThreadID: "shared", Timestamp: 20}},
	}
	s.sortMail()
	if len(s.visible()) != 2 {
		t.Fatal("same thread ID merged across accounts")
	}
	s.pos = 1 // the first account's copy, after newest-first ordering
	_, cmd := s.Update(actionKey('a'))
	if cmd == nil {
		t.Fatal("no archive")
	}
	s.Update(cmd())
	if hit != "first@example.org" {
		t.Fatal("archive went to the wrong account", hit)
	}
	rows := s.visible()
	if len(rows) != 1 || rows[0].Account != "second@example.org" {
		t.Fatal("wrong copy archived", rows)
	}
}

// A reply must leave from the receiving account with that account's
// signature, and reach Gmail through that account's client.
func TestReplyUsesReceivingAccount(t *testing.T) {
	sent := map[string]string{}
	s := twoAccounts(t, func(email string) http.RoundTripper {
		return fake(func(r *http.Request) (*http.Response, error) {
			body, _ := io.ReadAll(r.Body)
			sent[email] = string(body)
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"id":"ok"}`))}, nil
		})
	})
	s.mail = []message{{ID: "b1", From: "Bob", Subject: "Hello", Inbox: true, Account: "second@example.org",
		threadMeta: threadMeta{ThreadID: "t2", Timestamp: 20, replyHeaders: replyHeaders{Sender: "bob@example.net", MessageID: "<parent@example.net>"}}}}
	s.Update(actionKey('r'))
	d := s.draft
	if d == nil {
		t.Fatal("no draft", s.feedback)
	}
	if d.account != "second@example.org" || !d.fixedFrom {
		t.Fatal("reply left from the wrong account", d.account)
	}
	if !strings.HasSuffix(d.fields[3], "Sent from second@example.org") {
		t.Fatal("wrong signature", d.fields[3])
	}
	// A reply keeps its account even if Ctrl+F is pressed.
	s.Update(tea.KeyPressMsg{Code: 'f', Mod: tea.ModCtrl})
	if d.account != "second@example.org" {
		t.Fatal("reply account changed")
	}
	s.Update(tea.PasteMsg{Content: "Thanks Bob"})
	s.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	if d.review == nil {
		t.Fatal("no review", d.status)
	}
	_, cmd := s.Update(actionKey('y'))
	if cmd == nil {
		t.Fatal("send not started")
	}
	s.Update(cmd())
	if s.draft != nil || s.feedback != "Sent" {
		t.Fatal("draft not completed", s.feedback)
	}
	if _, ok := sent["first@example.org"]; ok {
		t.Fatal("sent through the wrong account")
	}
	body, ok := sent["second@example.org"]
	if !ok {
		t.Fatal("nothing sent")
	}
	var out outgoing
	if json.Unmarshal([]byte(body), &out) != nil || out.Thread != "t2" {
		t.Fatal("threading lost", body)
	}
	raw, err := base64.RawURLEncoding.DecodeString(out.Raw)
	if err != nil {
		t.Fatal(err)
	}
	letter, err := mail.ReadMessage(strings.NewReader(string(raw)))
	if err != nil {
		t.Fatal(err)
	}
	if got := letter.Header.Get("From"); got != "<second@example.org>" {
		t.Fatalf("From header does not name the account: %q", got)
	}
	// The text part is base64 encoded, so decode it before looking for the signature.
	text, err := io.ReadAll(base64.NewDecoder(base64.StdEncoding, letter.Body))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(text), "Sent from second@example.org") {
		t.Fatalf("account signature missing from the sent mail: %q", text)
	}
}

// New mail can pick its From address, and the signature follows the choice.
func TestComposeSwitchesFromAccount(t *testing.T) {
	s := twoAccounts(t, func(string) http.RoundTripper { return nil })
	s.Update(actionKey('c'))
	d := s.draft
	if d == nil || d.account != "first@example.org" || d.fixedFrom {
		t.Fatal("compose defaults to the first account")
	}
	if !strings.HasSuffix(d.fields[3], "Sent from first@example.org") {
		t.Fatal("missing signature", d.fields[3])
	}
	s.Update(tea.KeyPressMsg{Code: 'f', Mod: tea.ModCtrl})
	if d.account != "second@example.org" {
		t.Fatal("Ctrl+F did not change the account")
	}
	if !strings.HasSuffix(d.fields[3], "Sent from second@example.org") || strings.Contains(d.fields[3], "first@example.org") {
		t.Fatal("signature did not follow the account", d.fields[3])
	}
	if !strings.Contains(d.view(100, 20, true), "second@example.org") {
		t.Fatal("editor does not show the sending account")
	}
	// Selecting one account makes it the default for new mail.
	s.draft = nil
	s.selectAccount(2)
	s.Update(actionKey('c'))
	if s.draft.account != "second@example.org" {
		t.Fatal("compose ignored the selected account")
	}
}

// A read-only account must refuse writes even when others can send.
func TestReadOnlyAccountRefusesWrites(t *testing.T) {
	s := twoAccounts(t, func(string) http.RoundTripper { return nil })
	s.boxes[0].write = false
	s.mail = []message{{ID: "a1", From: "Ann", Inbox: true, Unread: true, Account: "first@example.org"}}
	if _, cmd := s.Update(actionKey('a')); cmd != nil {
		t.Fatal("archived on a read-only account")
	}
	if !strings.Contains(s.feedback, "Read-only account") {
		t.Fatal(s.feedback)
	}
	if s.markRead() != nil {
		t.Fatal("marked read on a read-only account")
	}
}

// Each account keeps its own paging, labels and folder pages.
func TestPerAccountFolders(t *testing.T) {
	s := twoAccounts(t, func(string) http.RoundTripper { return nil })
	s.boxes[0].custom = []folderSpec{{name: "Receipts", id: "L1"}, {name: "Only First", id: "L2"}}
	s.boxes[1].custom = []folderSpec{{name: "receipts", id: "L9"}}
	merged := s.customLabels()
	if len(merged) != 2 || merged[0].name != "Only First" && merged[1].name != "Only First" {
		t.Fatal("labels not unioned", merged)
	}
	for _, l := range merged {
		if l.id != "" {
			t.Fatal("merged labels must resolve per account")
		}
	}
	shared, ok := s.boxes[1].resolve(len(system), folderSpec{name: "Receipts"})
	if !ok || shared.id != "L9" {
		t.Fatal("label not resolved for the second account", shared)
	}
	if _, ok := s.boxes[1].resolve(len(system), folderSpec{name: "Only First"}); ok {
		t.Fatal("second account matched a label it does not have")
	}
	s.boxes[0].tokens[0] = "more"
	if !s.moreInbox(0) {
		t.Fatal("paging token ignored")
	}
	s.selectAccount(2)
	if s.moreInbox(0) {
		t.Fatal("other account's paging token leaked")
	}
}
