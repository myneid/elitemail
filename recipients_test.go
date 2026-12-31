package main

import (
	"bytes"
	"encoding/base64"
	"net/mail"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestRecipientSuggestions(t *testing.T) {
	b := &mailbox{email: "me@example.com"}
	other := &mailbox{email: "work@example.com"}
	s := &screen{model: model{boxes: []*mailbox{b, other}}, draft: &editor{account: b.email}}
	incoming := sampleReply()
	incoming.Account = b.email
	incoming.Sender = "Alice Jones <alice@example.org>"
	spam := incoming
	spam.Spam = true
	spam.Sender = "ali-spam@example.org"
	sent := message{threadMeta: threadMeta{Sent: true, replyHeaders: replyHeaders{To: "ali@example.org", Cc: "ALICE@example.org, me@example.com"}}}
	s.apply(batch{account: b.email, mail: []message{incoming, spam, sent}})
	if len(b.contacts) != 2 {
		t.Fatal(b.contacts)
	}
	d := s.draft
	key := func(code rune) { s.composeInput(tea.KeyPressMsg{Code: code}) }
	paste := func(v string) { s.composeInput(tea.PasteMsg{Content: v}) }
	paste("jon")
	if len(d.menu.items) != 1 || !strings.Contains(d.view(70, 6, true), "Alice Jones") {
		t.Fatal(d.menu)
	}
	key(tea.KeyEsc)
	if d.discard || len(d.menu.items) != 0 {
		t.Fatal("escape should only hide menu")
	}
	s.composeInput(tea.KeyPressMsg{Code: 'f', Mod: tea.ModCtrl})
	if len(d.menu.items) != 0 || d.account != other.email {
		t.Fatal("cross-account suggestion")
	}
	s.composeInput(tea.KeyPressMsg{Code: 'f', Mod: tea.ModCtrl})
	key(tea.KeyEnter)
	if d.fields[0] != "\"Alice Jones\" <ALICE@example.org>" || d.field != 0 {
		t.Fatal(d.fields)
	}
	key(tea.KeyTab)
	paste("ali")
	if len(d.menu.items) != 1 || d.menu.items[0].address != "ali@example.org" {
		t.Fatal(d.menu)
	}
	key(tea.KeyTab)
	if d.fields[1] != "<ali@example.org>" {
		t.Fatal(d.fields)
	}
}

func TestRecipientCursorAndSelection(t *testing.T) {
	b := &mailbox{email: "me@example.org"}
	d := &editor{account: b.email}
	s := &screen{model: model{boxes: []*mailbox{b}}, draft: d}
	for i, a := range []string{"amy@example.org", "anna@example.org"} {
		s.composeInput(tea.PasteMsg{Content: a})
		s.composeInput(sentResult{})
		if len(b.contacts) != i+1 {
			t.Fatal(b.contacts)
		}
		d = &editor{account: b.email}
		s.draft = d
	}
	prefix := "\"A, B\" <ab@example.org>, "
	suffix := ", end@example.org"
	d.fields[0] = prefix + suffix
	d.pos = len(prefix)
	s.composeInput(tea.KeyPressMsg{Code: 'a', Text: "a"})
	if len(d.menu.items) != 2 {
		t.Fatal(d.menu)
	}
	second := d.menu.items[1].address
	s.composeInput(tea.KeyPressMsg{Code: tea.KeyDown})
	s.composeInput(tea.KeyPressMsg{Code: tea.KeyEnter})
	if d.fields[0] != prefix+"<"+second+">"+suffix {
		t.Fatal(d.fields)
	}
}

func TestContactCache(t *testing.T) {
	root := t.TempDir()
	m := sampleReply()
	store, err := openStore(root, m.Account)
	if err != nil {
		t.Fatal(err)
	}
	if err = store.save(batch{mail: []message{m}}); err != nil {
		t.Fatal(err)
	}
	b := &mailbox{email: m.Account, store: store}
	model := model{boxes: []*mailbox{b}}
	if err = store.restore(&model, b.email); err != nil {
		t.Fatal(err)
	}
	store.db.Close()
	store, err = openStore(root, b.email)
	if err != nil {
		t.Fatal(err)
	}
	defer store.db.Close()
	b = &mailbox{email: m.Account, store: store}
	if err = b.loadContacts(); err != nil || b.contacts["alice@example.org"].name != "Alice" {
		t.Fatal(err, b.contacts)
	}
}

func TestCompleteAddressIsNotReplaced(t *testing.T) {
	b := &mailbox{email: "me@example.org"}
	b.contacts = map[string]contact{"amy@example.org.uk": {address: "amy@example.org.uk"}}
	s := &screen{model: model{boxes: []*mailbox{b}}, draft: &editor{account: b.email}}
	s.composeInput(tea.PasteMsg{Content: "amy@example.org"})
	s.composeInput(tea.KeyPressMsg{Code: tea.KeyTab})
	if s.draft.field != 1 || s.draft.fields[0] != "amy@example.org" {
		t.Fatal(s.draft.fields)
	}
}

func TestNamedSuggestionRoundTrip(t *testing.T) {
	d := &editor{field: 1}
	d.fields[0] = "first@example.org, Alice Jones <alice@example.org>"
	d.fields[3] = "hello"
	c := contact{name: "García, \"Ana\"", address: "ana@example.org"}
	d.menu = suggestions{items: []contact{c}}
	d.menuKey("tab")
	if !strings.Contains(d.fields[1], "García") {
		t.Fatal(d.fields)
	}
	out, err := d.encode("me@example.org")
	if err != nil {
		t.Fatal(err)
	}
	raw, err := base64.RawURLEncoding.DecodeString(out.Raw)
	if err != nil {
		t.Fatal(err)
	}
	msg, err := mail.ReadMessage(bytes.NewReader(raw))
	if err != nil {
		t.Fatal(err)
	}
	cc, err := msg.Header.AddressList("Cc")
	if err != nil || len(cc) != 1 || cc[0].Name != c.name || cc[0].Address != c.address {
		t.Fatal(cc, err)
	}
	to, err := msg.Header.AddressList("To")
	if err != nil || len(to) != 2 || to[1].Name != "Alice Jones" {
		t.Fatal(to, err)
	}
}
