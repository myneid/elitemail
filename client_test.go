package main

import (
	"context"
	"github.com/rivo/uniseg"
	"io"
	"net/http"
	"regexp"
	"strings"
	"testing"
)

func TestUserFlow(t *testing.T) {
	m := demo()
	for _, r := range "2j" {
		m.key(r)
	}
	if m.visible()[m.pos].From != "Riders" {
		t.Fatal(m)
	}
	for _, r := range "1/trail\r\r" {
		m.key(r)
	}
	if !m.reading || len(m.visible()) != 1 || !strings.Contains(m.view(52, 20), "north trailhead") {
		t.Fatal("read")
	}
	m.key(27)
	m.key(27)
	m.key('f')
	if len(m.visible()) != 3 {
		t.Fatal("stars")
	}
	m.key('f')
	if len(m.visible()) != 5 {
		t.Fatal("unread")
	}
}
func TestLayout(t *testing.T) {
	m := demo()
	m.mail[0].Subject = "世界 ☀️" + strings.Repeat("語", 100)
	ansi := regexp.MustCompile("\x1b\\[[0-9;]*[mH]")
	for _, w := range []int{32, 52, 69, 80, 100, 120, 188} {
		for _, read := range []bool{true, false} {
			m.reading = read
			lines := strings.Split(ansi.ReplaceAllString(m.view(w, 24), ""), "\r\n")
			if len(lines) != 24 {
				t.Fatal(len(lines))
			}
			for _, l := range lines {
				if uniseg.StringWidth(l) != w {
					t.Fatalf("width %d: %q", w, l)
				}
			}
		}
	}
}
func TestControlCodes(t *testing.T) {
	if strings.ContainsAny(clean("\x1b]52;c;abc\a\n\r"), "\x1b\a\n\r") {
		t.Fatal("unsafe")
	}
}

type fake func(*http.Request) (*http.Response, error)

func (f fake) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
func TestReadOnly(t *testing.T) {
	g := newGmail("test")
	n := 0
	g.client.Transport = fake(func(r *http.Request) (*http.Response, error) {
		n++
		if r.Method != "GET" || r.URL.Host != "gmail.googleapis.com" || r.Header.Get("Authorization") != "Bearer test" {
			t.Fatal("bad request")
		}
		body := `{"threads":[{"id":"42"}]}`
		if strings.HasSuffix(r.URL.Path, "/42") {
			body = `{"messages":[{"id":"42","labelIds":["UNREAD"],"payload":{"parts":[{"mimeType":"text/plain","filename":"skip","body":{"data":"WA"}},{"mimeType":"text/plain","body":{"data":"SGVsbG8"}}]}}]}`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	updates := make(chan batch, 4)
	g.load(context.Background(), "me@example.org", updates)
	if n != 8 {
		t.Fatal(n)
	}
	for i := range 4 {
		b := <-updates
		if b.err != nil || len(b.mail) != 1 || b.mail[0].Tab != i || b.mail[0].Body != "Hello" || !b.mail[0].Unread || b.mail[0].Account != "me@example.org" {
			t.Fatal(b)
		}
	}
}
