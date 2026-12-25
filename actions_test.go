package main

import (
	tea "charm.land/bubbletea/v2"
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

func actionKey(k rune) tea.KeyPressMsg { return tea.KeyPressMsg{Code: k, Text: string(k)} }
func TestMailActions(t *testing.T) {
	for _, tc := range []struct {
		key            rune
		endpoint, body string
		status         int
	}{
		{'a', "modify", `{"removeLabelIds":["INBOX"]}`, 200},
		{'d', "trash", "", 200}, {'d', "trash", "", 403},
	} {
		s := &screen{ctx: context.Background(), model: model{live: true, writable: true, mail: []message{{ID: "abc", Inbox: true}, {ID: "def", Inbox: true}}}}
		box := s.use("fake", "me@example.org")
		n := 0
		box.g.client.Transport = fake(func(r *http.Request) (*http.Response, error) {
			n++
			b, _ := io.ReadAll(r.Body)
			if r.Method != "POST" || r.URL.Path != "/gmail/v1/users/me/messages/abc/"+tc.endpoint || string(b) != tc.body {
				t.Fatal("wrong target or action")
			}
			return &http.Response{StatusCode: tc.status, Body: io.NopCloser(strings.NewReader(`{"id":"abc"}`))}, nil
		})
		_, cmd := s.Update(actionKey(tc.key))
		if tc.key == 'd' {
			if cmd != nil || s.confirmID != "abc" {
				t.Fatal("no confirmation")
			}
			s.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
			if s.confirmID != "" || n != 0 {
				t.Fatal("cancel")
			}
			s.Update(actionKey('d'))
			_, cmd = s.Update(actionKey('y'))
		}
		if cmd == nil || len(s.mail) != 2 {
			t.Fatal("premature change")
		}
		s.Update(cmd())
		if n != 1 {
			t.Fatal("request count")
		}
		if tc.status == 200 {
			if len(s.mail) != 1 || s.mail[0].ID != "def" {
				t.Fatal("selection")
			}
		} else if len(s.mail) != 2 {
			t.Fatal("lost mail on error")
		}
	}
}
func TestActionGuards(t *testing.T) {
	s := &screen{model: model{live: true, mail: []message{{ID: "abc", Inbox: true}}}}
	s.use("fake", "me@example.org")
	for _, k := range "ad" {
		if _, cmd := s.Update(actionKey(k)); cmd != nil || s.confirmID != "" {
			t.Fatal("read-only")
		}
	}
	s.writable = true
	s.search = true
	for _, k := range "ad" {
		s.Update(actionKey(k))
	}
	if s.query != "ad" || s.confirmID != "" || s.busyAction {
		t.Fatal("search")
	}
	s.search = false
	s.query = ""
	s.Update(actionKey('d'))
	s.mail[0].ID = "other"
	if _, cmd := s.Update(actionKey('y')); cmd != nil || s.busyAction {
		t.Fatal("changed selection")
	}
}

func TestThreadButtons(t *testing.T) {
	for _, op := range []string{"modify", "trash"} {
		s := &screen{model: demo(), w: 120, h: 32, ctx: context.Background()}
		s.live = true
		s.writable = true
		s.mail = s.mail[:5]
		s.mail[4].Inbox = false
		s.mail[4].Sent = true
		s.replyID = "review1"
		combined := len(system) - 1
		// The review thread belongs to the second demo account.
		work := s.boxFor(demoWork)
		work.pages = map[int]folderPage{3: {mail: append([]message{}, s.mail...)}, combined: {mail: append([]message{}, s.mail...)}}
		click := func(x, y int) tea.Cmd {
			_, cmd := s.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: x, Y: y})
			return cmd
		}
		click(21, 7)
		if s.pos != 2 || s.replyID != "" || !strings.Contains(s.View().Content, "[a Archive] [d Trash] Thread") {
			t.Fatal("selection", s.pos, s.replyID)
		}
		calls := 0
		s.mock(fake(func(r *http.Request) (*http.Response, error) {
			calls++
			if r.Method != "POST" || r.URL.Path != "/gmail/v1/users/me/threads/review/"+op {
				t.Fatal(r.URL)
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"id":"review"}`))}, nil
		}))
		var cmd tea.Cmd
		if op == "trash" {
			if click(30, 0) != nil || !s.confirmThread || !strings.Contains(s.feedback, "whole thread") {
				t.Fatal("scope")
			}
			s.pos = 0
			if _, cancel := s.Update(actionKey('y')); cancel != nil || s.busyAction {
				t.Fatal("selection changed")
			}
			click(21, 7)
			click(30, 0)
			_, cmd = s.Update(actionKey('y'))
		} else {
			cmd = click(19, 0)
		}
		if cmd == nil || calls != 0 || len(s.mail) != 5 {
			t.Fatal("premature change", s.feedback)
		}
		s.Update(cmd())
		if calls != 1 || len(s.mail) != 2 || len(work.pages[combined].mail) != 2 {
			t.Fatal("inbox stale")
		}
		for _, rows := range [][]message{s.mail, work.pages[combined].mail} {
			if rows[0].From != "Maya Chen" || rows[1].From != "Lou Martin" {
				t.Fatal("wrong conversations retained")
			}
		}
		for _, v := range work.pages[3].mail {
			if v.ThreadID == "review" && (v.Inbox || op == "trash") {
				t.Fatal("all mail stale")
			}
		}
		if op == "modify" && len(work.pages[3].mail) != 5 {
			t.Fatal("lost archive")
		}
	}
}
func TestNarrowThreadBar(t *testing.T) {
	s := &screen{model: demo(), w: 32, h: 20}
	s.live = true
	s.writable = true
	s.pos = 2
	if !strings.Contains(s.View().Content, "[a Archive] [d Trash] Thread") {
		t.Fatal("narrow header")
	}
	s.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: 18, Y: 0})
	if s.confirmID != "review" || !s.confirmThread {
		t.Fatal("wrong target")
	}
}
