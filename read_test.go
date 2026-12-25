package main

import (
	tea "charm.land/bubbletea/v2"
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestHeaderToggle(t *testing.T) {
	var l letter
	l.Payload.Headers = []struct{ Name, Value string }{{"Received", "first"}, {"Received", "second"}, {"X-Test", "safe\x1b[2J"}}
	m := l.parse(0, "me@example.org")
	m.Body = "original body"
	s := &screen{w: 100, h: 22, model: model{mail: []message{m}}}
	s.Update(actionKey('H'))
	got := s.View().Content
	if !strings.Contains(got, "Received: first") || !strings.Contains(got, "Received: second") || !strings.Contains(got, "X-Test: safe [2J") || strings.Contains(got, "original body") {
		t.Fatal(got)
	}
	s.Update(actionKey('H'))
	if !strings.Contains(s.View().Content, "original body") {
		t.Fatal("body not restored")
	}
}
func TestReadSelection(t *testing.T) {
	for _, status := range []int{200, 403} {
		s := &screen{w: 110, h: 25, ctx: context.Background(), model: model{live: true, writable: true, mail: []message{{ID: "one", Unread: true}, {ID: "two", Unread: true}}}}
		box := s.use("fake", "me@example.org")
		box.pages = map[int]folderPage{2: {mail: []message{s.mail[1]}, busy: true}}
		box.g.client.Transport = fake(func(r *http.Request) (*http.Response, error) {
			b, _ := io.ReadAll(r.Body)
			if r.Method != "POST" || r.URL.Path != "/gmail/v1/users/me/messages/two/modify" || string(b) != `{"removeLabelIds":["UNREAD"]}` {
				t.Fatal("wrong action")
			}
			return &http.Response{StatusCode: status, Body: io.NopCloser(strings.NewReader(`{"id":"two"}`))}, nil
		})
		s.Update(tea.WindowSizeMsg{Width: 110, Height: 25})
		if len(s.readingIDs) > 0 {
			t.Fatal("passive selection")
		}
		_, cmd := s.Update(actionKey('j'))
		if cmd == nil || s.markRead() != nil || !s.mail[1].Unread {
			t.Fatal("duplicate or premature change")
		}
		s.pos = 0
		s.Update(cmd())
		s.Update(folderResult{account: box.email, index: 2, page: folderPage{mail: []message{{ID: "two", Unread: true}}}})
		if !s.mail[0].Unread || s.mail[1].Unread != (status != 200) || box.pages[2].mail[0].Unread != (status != 200) {
			t.Fatal("wrong read state")
		}
	}
}
func TestClickAndReplyRead(t *testing.T) {
	s := &screen{w: 110, h: 25, model: model{live: true, mail: []message{{threadMeta: threadMeta{ThreadID: "t", Timestamp: 1}, ID: "old", Unread: true}, {threadMeta: threadMeta{ThreadID: "t", Timestamp: 2}, ID: "new", Unread: true}}}}
	s.use("mock", "me@example.org")
	click := tea.MouseClickMsg{Button: tea.MouseLeft, X: 20, Y: 3}
	s.Update(click)
	if len(s.readingIDs) != 0 {
		t.Fatal("read-only")
	}
	s.writable = true
	s.Update(click)
	if !s.marking("new") || s.marking("old") {
		t.Fatal("click must target only newest")
	}
	s.Update(actionKey('['))
	if !s.marking("old") {
		t.Fatal("reply not selected")
	}
}
