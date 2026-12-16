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
	s := &screen{ctx: context.Background(), reader: newGmail(""), account: "me@example.com"}
	s.live = true
	s.reader.client.Transport = fake(func(r *http.Request) (*http.Response, error) {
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
	sig, err := s.reader.signature(s.ctx, s.account)
	if err != nil || sig != "A & B\nTeam" {
		t.Fatal(sig, err)
	}
	s.signature = sig
	s.apply(batch{next: "next", mail: []message{{ID: "def"}}})
	_, cmd := s.Update(tea.KeyPressMsg{Code: 'n', Text: "n"})
	if cmd == nil {
		t.Fatal("no paging")
	}
	s.Update(cmd())
	if len(s.visible()) != 2 || s.tokens[0] != "" {
		t.Fatal("paging")
	}
	s.Update(tea.KeyPressMsg{Code: 'c', Text: "c"})
	if s.draft.fields[3] != "\n\n"+sig {
		t.Fatal("missing footer")
	}
	s.draft.fields[0] = "you@example.com"
	if _, err := s.draft.encode(s.account); err == nil {
		t.Fatal("signature-only message")
	}
}
