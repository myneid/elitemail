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
		s := &screen{ctx: context.Background(), reader: newGmail("fake"), model: model{live: true, writable: true, mail: []message{{ID: "abc", Inbox: true}, {ID: "def", Inbox: true}}}}
		n := 0
		s.reader.client.Transport = fake(func(r *http.Request) (*http.Response, error) {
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
