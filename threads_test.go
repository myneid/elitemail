package main

import (
	tea "charm.land/bubbletea/v2"
	"context"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
)

func TestConversation(t *testing.T) {
	m := demo()
	m.mail[2], m.mail[4] = m.mail[4], m.mail[2]
	m.mail[2].Unread = true
	m.mail[4].Unread = true
	v := m.visible()
	if len(v) != 3 || m.focused(v[2]).ID != "review3" || len(v[2].Members) != 3 || m.unreadCounts()[0] != 3 {
		t.Fatal("order or counts")
	}
	m.mail = append(m.mail, message{Subject: v[2].Subject, threadMeta: threadMeta{ThreadID: "other"}})
	if len(m.visible()) != 4 {
		t.Fatal("different thread IDs merged")
	}
	m.query = "first paragraph"
	v = m.visible()
	if len(v) != 1 || m.focused(v[0]).ID != "review2" {
		t.Fatal("search missed sent reply")
	}
}
func TestReplySelection(t *testing.T) {
	s := &screen{model: demo(), w: 120, h: 32, ctx: context.Background()}
	s.pos = 2
	s.live = true
	s.writable = true
	s.Update(actionKey('['))
	if s.replyID != "review2" {
		t.Fatal("older")
	}
	s.Update(actionKey(']'))
	if s.replyID != "review3" {
		t.Fatal("newer")
	}
	s.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: 80, Y: 3})
	if s.replyID != "review1" {
		t.Fatal("click")
	}
	s.mock(fake(func(r *http.Request) (*http.Response, error) {
		if !strings.HasSuffix(r.URL.Path, "/messages/review1/trash") {
			t.Fatal("wrong target")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"id":"review1"}`))}, nil
	}))
	s.Update(actionKey('d'))
	_, cmd := s.Update(actionKey('y'))
	if cmd == nil {
		t.Fatal("no action")
	}
	s.Update(cmd())
	if len(s.visible()[2].Members) != 2 || s.visible()[2].ID != "review3" {
		t.Fatal("lost another reply")
	}
}
func TestConversationHTML(t *testing.T) {
	path := os.Getenv("ELITEMAIL_TEST_RENDERER")
	if path == "" {
		t.Skip("optional helper")
	}
	s := &screen{model: demo(), w: 120, h: 32, ctx: context.Background()}
	s.helper = path
	s.pos = 2
	s.mail[2].HTML = s.mail[0].HTML
	_, cmd := s.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: 80, Y: 3})
	if cmd == nil {
		t.Fatal("missing render")
	}
	s.Update(cmd())
	v := s.View()
	if len(v.Images) != 1 || v.Images[0].Y != 8 {
		t.Fatal("overlap")
	}
	box := s.current.links[0].Boxes[0]
	s.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: 58 + int(box[0]), Y: 8 + int(box[1])})
	if s.selected != 1 {
		t.Fatal("link offset")
	}
}
func TestThreadAPI(t *testing.T) {
	g := newGmail("fake")
	g.client.Transport = fake(func(r *http.Request) (*http.Response, error) {
		if r.Method != "GET" {
			t.Fatal("non-read call")
		}
		body := `{"threads":[{"id":"th"}]}`
		if strings.HasSuffix(r.URL.Path, "/threads/th") {
			body = `{"messages":[{"id":"first","internalDate":"90","snippet":"one"},{"id":"second","internalDate":"100","snippet":"two","labelIds":["SENT"]},{"id":"gone","labelIds":["TRASH"]}]}`
		} else if !strings.HasSuffix(r.URL.Path, "/threads") {
			t.Fatal("wrong endpoint")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	p := g.getFolder(context.Background(), system[3], "", "me@example.org")
	s := model{live: true, boxes: []*mailbox{{email: "me@example.org", pages: map[int]folderPage{3: p}}}}
	s.folder = 3
	a := s.visible()
	if len(a) != 1 || a[0].ID != "second" || len(a[0].Members) != 2 || !a[0].Sent {
		t.Fatal("thread response")
	}
}
