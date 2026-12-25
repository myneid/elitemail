package main

import (
	tea "charm.land/bubbletea/v2"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"io"
	"net/http"
	"net/mail"
	"strings"
	"testing"
)

func sampleReply() message {
	var l letter
	l.ThreadID = "thread1"
	l.ID = "first"
	l.Payload.Headers = []struct{ Name, Value string }{
		{"From", "Alice <alice@example.org>"}, {"Reply-To", "team@example.org"}, {"To", "Me <me@example.org>, bob@example.org"}, {"Cc", "BOB@example.org, ann@example.org"}, {"Bcc", "hidden@example.org"}, {"Message-ID", "<parent@example.org>"}, {"References", "<root@example.org>"}, {"Subject", "Re: Hello"},
	}
	return l.parse(0, "me@example.org")
}

func TestReplyAllAndSend(t *testing.T) {
	m := sampleReply()
	newer := m
	newer.ID = "second"
	newer.ReplyTo = "wrong@example.org"
	newer.Timestamp = 2
	s := &screen{ctx: context.Background(), w: 80, h: 16, model: model{live: true, writable: true, reading: true, replyID: m.ID, mail: []message{m, newer}}}
	box := s.use("mock", "ME@example.org")
	calls := 0
	box.g.client.Transport = fake(func(r *http.Request) (*http.Response, error) {
		calls++
		if r.Method != "POST" || r.URL.Path != "/gmail/v1/users/me/messages/send" || r.Header.Get("Authorization") != "Bearer mock" {
			t.Fatal("send request")
		}
		var out outgoing
		if json.NewDecoder(r.Body).Decode(&out) != nil || out.Thread != "thread1" {
			t.Fatal("thread")
		}
		raw, err := base64.RawURLEncoding.DecodeString(out.Raw)
		if err != nil {
			t.Fatal(err)
		}
		letter, err := mail.ReadMessage(strings.NewReader(string(raw)))
		if err != nil {
			t.Fatal(err)
		}
		for name, want := range map[string]string{"To": "<team@example.org>", "Cc": "<bob@example.org>, <ann@example.org>", "Subject": "Re: Hello", "In-Reply-To": "<parent@example.org>", "References": "<root@example.org> <parent@example.org>", "Bcc": ""} {
			if got := letter.Header.Get(name); got != want {
				t.Fatalf("%s: %q", name, got)
			}
		}
		b, _ := io.ReadAll(base64.NewDecoder(base64.StdEncoding, letter.Body))
		if string(b) != "Hi 🌲\r\nqad" {
			t.Fatalf("body %q", b)
		}
		status := 200
		if calls == 1 {
			status = 403
		}
		return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(`{"id":"sent"}`))}, nil
	})
	s.Update(actionKey('r'))
	if s.draft == nil || s.draft.fields[1] != "<bob@example.org>, <ann@example.org>" || s.draft.fields[0] != "<team@example.org>" {
		t.Fatal("reply")
	}
	s.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	s.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if s.draft == nil || s.draft.title != "Reply All" {
		t.Fatal("all")
	}
	s.Update(tea.PasteMsg{Content: "Hi 🌲\r\n"})
	for _, k := range "qad" {
		s.Update(actionKey(k))
	}
	for i := 1; i <= 2; i++ {
		s.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
		if !strings.Contains(s.View().Content, "Send?") || calls != i-1 {
			t.Fatal("review")
		}
		_, cmd := s.Update(actionKey('y'))
		if cmd == nil {
			t.Fatal("send")
		}
		if _, extra := s.Update(actionKey('y')); extra != nil {
			t.Fatal("duplicate")
		}
		s.Update(cmd())
		if i == 1 && (s.draft == nil || s.draft.fields[3] == "") {
			t.Fatal("lost draft")
		}
	}
	if calls != 2 || s.draft != nil || s.feedback != "Sent" {
		t.Fatal("ack")
	}
}

func TestComposeGuards(t *testing.T) {
	s := &screen{model: model{live: true}}
	s.use("mock", "me@example.org")
	s.Update(actionKey('c'))
	s.Update(tea.PasteMsg{Content: "test@example.org\r\nBcc: bad@example.org"})
	if s.draft.fields[0] != "" {
		t.Fatal("header injection")
	}
	s.Update(tea.PasteMsg{Content: "test@example.org"})
	for range 3 {
		s.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	}
	s.Update(actionKey('q'))
	s.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	if s.draft.review != nil {
		t.Fatal("read only")
	}
	out, err := s.draft.encode(s.draft.account)
	if err != nil || out.Thread != "" {
		t.Fatal("compose")
	}
	s.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if !s.draft.discard {
		t.Fatal("discard")
	}
	s.Update(actionKey('y'))
	s.search = true
	s.Update(actionKey('c'))
	if s.draft != nil || s.query != "c" {
		t.Fatal("search")
	}
}

func TestEditorKeepsKittyPicture(t *testing.T) {
	m := sampleReply()
	m.HTML = "<p>hello</p>"
	s := &screen{w: 120, h: 32, model: model{mail: []message{m}, reading: true}}
	s.use("mock", "me@example.org")
	s.helper = "unused"
	left, mid := s.columns(s.w)
	s.wanted = renderKey{html: m.HTML, w: s.w - left - mid, h: s.h - s.bodyY(s.h) - 1}
	s.current = &preview{key: s.wanted, pic: tea.Image{Image: image.NewRGBA(image.Rect(0, 0, 320, 800)), Width: s.wanted.w, Height: 60}}
	s.top = 3
	before := s.View().Images[0]
	for _, key := range []rune{'r', 'A', 'c'} {
		s.Update(actionKey(key))
		hidden := s.View().Images
		if s.draft == nil || len(hidden) != 1 || hidden[0].Clip == nil || !hidden[0].Clip.Empty() || hidden[0].Image != before.Image || hidden[0].Height != before.Height || hidden[0].Width != before.Width {
			t.Fatalf("%c: image not retained and hidden", key)
		}
		_, cmd := s.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
		after := s.View().Images
		if cmd != nil || len(after) != 1 || after[0].Image != before.Image || after[0].Y != before.Y || *after[0].Clip != *before.Clip {
			t.Fatalf("%c: lost preview or scroll", key)
		}
	}
}

func TestReplyKeys(t *testing.T) {
	s := &screen{model: model{live: true, mail: []message{sampleReply()}}}
	box := s.use("mock", "me@example.org")
	s.Update(actionKey('r'))
	d := s.draft
	if d == nil || !d.all || d.fields[1] == "" {
		t.Fatal("reply all")
	}
	d.fields[1] = "custom@example.org"
	s.Update(actionKey('r'))
	toggle := tea.KeyPressMsg{Code: 'r', Mod: tea.ModCtrl}
	s.Update(toggle)
	if d.all || d.fields[1] != "" || d.fields[0] != "<team@example.org>" || d.fields[3] != "r" || d.pos != 1 {
		t.Fatal("single")
	}
	s.Update(toggle)
	if !d.all || d.fields[1] != "custom@example.org" || d.fields[3] != "r" {
		t.Fatal("restore")
	}
	if s.autoRefresh() != nil {
		t.Fatal("editing")
	}
	s.draft = nil
	s.folder = 1
	_, cmd := s.Update(tea.KeyPressMsg{Code: 'r', Text: "R", Mod: tea.ModShift})
	if cmd == nil || !box.pages[1].busy || s.draft != nil {
		t.Fatal("manual refresh")
	}
	s.folder = 2
	s.reading = true
	if s.autoRefresh() != nil {
		t.Fatal("reading")
	}
	s.reading = false
	if s.autoRefresh() == nil || !box.pages[2].busy {
		t.Fatal("auto refresh")
	}
}
