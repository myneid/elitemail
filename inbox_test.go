package main

import (
	tea "charm.land/bubbletea/v2"
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestSignatureAndInboxPaging(t *testing.T) {
	s := &screen{ctx: context.Background()}
	s.live = true
	box := s.use("", "me@example.com")
	box.g.client.Transport = fake(func(r *http.Request) (*http.Response, error) {
		if r.Method != "GET" {
			t.Fatal("unexpected write")
		}
		body := ""
		switch {
		case strings.HasSuffix(r.URL.Path, "/settings/sendAs"):
			body = `{"sendAs":[{"sendAsEmail":"other@example.com","signature":"wrong"},{"sendAsEmail":"ME@example.com","signature":"<div>A &amp; B<br>Team</div>"}]}`
		case r.URL.Query().Get("q") == "in:inbox category:primary" && r.URL.Query().Get("pageToken") == "next":
			body = `{"threads":[{"id":"abc"}]}`
		case strings.HasSuffix(r.URL.Path, "/abc"):
			body = `{"messages":[{"id":"abc","snippet":"older"}]}`
		default:
			t.Fatal(r.URL)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	sig, err := box.g.signature(s.ctx, box.email)
	if err != nil || sig != "A & B\nTeam" {
		t.Fatal(sig, err)
	}
	box.signature = sig
	s.apply(batch{account: box.email, next: "next", mail: []message{{ID: "def", Account: box.email}}})
	_, cmd := s.Update(tea.KeyPressMsg{Code: 'n', Text: "n"})
	if cmd == nil {
		t.Fatal("no paging")
	}
	s.Update(cmd())
	if len(s.visible()) != 2 || box.tokens[0] != "" {
		t.Fatal("paging")
	}
	s.Update(tea.KeyPressMsg{Code: 'c', Text: "c"})
	if s.draft.fields[3] != "\n\n"+sig {
		t.Fatal("missing footer")
	}
	s.draft.fields[0] = "you@example.com"
	if _, err := s.draft.encode(s.draft.account); err == nil {
		t.Fatal("signature-only message")
	}
}

func TestAutoPaging(t *testing.T) {
	for _, folder := range []int{0, len(system) - 1} {
		s := &screen{ctx: context.Background(), w: 120, h: 32}
		s.live = true
		s.folder = folder
		box := s.use("test", "me@example.com")
		rows := make([]message, 9)
		if folder == 0 {
			s.apply(batch{account: box.email, next: "next", mail: rows})
		} else {
			box.pages = map[int]folderPage{folder: {next: "next", mail: rows}}
		}
		box.g.client.Transport = fake(func(r *http.Request) (*http.Response, error) {
			q := r.URL.Query()
			if q.Get("maxResults") != "50" || q.Get("pageToken") != "next" {
				t.Fatal(q)
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"threads":[]}`))}, nil
		})
		down := tea.KeyPressMsg{Code: tea.KeyDown}
		for range 2 {
			if _, c := s.Update(down); c != nil {
				t.Fatal("too soon")
			}
		}
		if _, c := s.Update(tea.MouseWheelMsg{X: 90, Y: 8, Button: tea.MouseWheelDown}); c != nil || s.pos != 2 {
			t.Fatal("reader scroll")
		}
		var input tea.Msg = down
		if folder != 0 {
			input = tea.MouseWheelMsg{X: 30, Y: 8, Button: tea.MouseWheelDown}
		}
		_, cmd := s.Update(input)
		if cmd == nil || s.pos != 3 {
			t.Fatal("missing prefetch", folder, s.pos)
		}
		if _, c := s.Update(down); c != nil {
			t.Fatal("duplicate request")
		}
		s.Update(cmd())
		if _, c := s.Update(down); c != nil || s.pos != 5 {
			t.Fatal("past end")
		}
	}
}
