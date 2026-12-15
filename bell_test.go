package main

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestBell(t *testing.T) {
	direct := mailBell(false)
	if direct != "\x1b]7501;state=done:id=elitemail:app=EliteMail:msg=TmV3IG1haWw=\x1b\\\x1b]7501;state=clear:id=elitemail\x1b\\" {
		t.Fatal("unexpected status")
	}
	wrapped := mailBell(true)
	if strings.Count(wrapped, "\x1bPtmux;\x1b\x1b]7501;") != 2 || strings.Count(wrapped, "state=done") != 1 || strings.Contains(wrapped, "\a") {
		t.Fatal("tmux envelope")
	}
}
func TestMailHistory(t *testing.T) {
	g := newGmail("test")
	g.client.Transport = fake(func(r *http.Request) (*http.Response, error) {
		if r.Method != "GET" {
			t.Fatal("write")
		}
		body := `{"historyId":"1"}`
		code := 200
		q := r.URL.Query()
		if strings.HasSuffix(r.URL.Path, "/history") {
			if q.Get("historyTypes") != "messageAdded" || q.Get("labelId") != "INBOX" {
				t.Fatal("filter")
			}
			switch q.Get("startHistoryId") {
			case "1":
				body = `{"historyId":"2","history":[{"messagesAdded":[{"message":{"labelIds":["SENT","INBOX"]}}]}]}`
			case "2":
				body = `{"historyId":"3","history":[{"messagesAdded":[{"message":{"labelIds":["INBOX"]}},{"message":{"labelIds":["INBOX"]}}]}]}`
			case "3":
				body = `{"historyId":"3"}`
			case "4":
				code = 404
			case "5":
				code = 429
			}
		}
		return &http.Response{StatusCode: code, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	for _, tc := range []struct {
		start, end string
		ring, fail bool
	}{{"", "1", false, false}, {"1", "2", false, false}, {"2", "3", true, false}, {"3", "3", false, false}, {"4", "1", false, false}, {"5", "5", false, true}} {
		result := g.changes(context.Background(), tc.start)
		if result.cursor != tc.end || result.arrived != tc.ring || (result.err != nil) != tc.fail {
			t.Fatal(tc, result)
		}
	}
}
