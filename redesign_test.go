package main

import (
	"github.com/charmbracelet/x/ansi"
	"github.com/emersion/go-imap/v2/imapclient"
	"strings"
	"testing"
	"time"
)

func TestLocalOperators(t *testing.T) {
	m := demo()
	r := &m.mail[2]
	r.Files = []mailFile{{"budget.pdf", 1024}}
	r.Unread = true
	m.query = "from:nina subject:notes account:work has:attachment is:unread"
	a := m.visible()
	if len(a) != 1 || m.focused(a[0]).ID != "review1" {
		t.Fatal("wrong matching reply")
	}
	m.query = "from:me has:attachment"
	if len(m.visible()) != 0 {
		t.Fatal("combined different replies")
	}
	if !r.matches("after:1970-01-01") && r.when().Year() == 1970 || r.matches("after:invalid") || r.matches("after:2026-01-01") {
		t.Fatal("dates")
	}
	if !strings.Contains(queryBar("is:unread▏", 30), paint("key", "is:")) {
		t.Fatal("operator style")
	}
}
func TestRichLayout(t *testing.T) {
	m := demo()
	now := time.Now()
	m.mail[0].Timestamp = now.UnixMilli()
	m.mail[1].Timestamp = now.AddDate(0, 0, -1).UnixMilli()
	m.mail[0].Files = []mailFile{{"海.pdf", 100}}
	m.mail[0].To = "me@example.com"
	for _, w := range []int{32, 60, 69, 99, 100, 120, 170} {
		for _, h := range []int{9, 16, 32, 45} {
			for _, line := range strings.Split(m.view(w, h), "\r\n") {
				if ansi.StringWidth(line) != w {
					t.Fatalf("width %d: %s", w, ansi.Strip(line))
				}
			}
		}
	}
	if m.click(25, 3, 120, 40) || !m.click(25, 10, 120, 40) || m.pos != 1 {
		t.Fatal("date or snippet click")
	}
	m.key('D')
	if !m.click(25, 5, 120, 40) || m.pos != 0 {
		t.Fatal("compact click")
	}
	if !strings.Contains(m.view(120, 40), "海.pdf") {
		t.Fatal("file label")
	}
}
func TestQuoteToggle(t *testing.T) {
	m := model{mail: []message{{Body: "new\n> old\n> older\nend"}}}
	m.key('Z')
	v := m.view(120, 24)
	if strings.Contains(v, "older") || !strings.Contains(v, "Z expand") {
		t.Fatal("fold")
	}
	m.key('Z')
	if !strings.Contains(m.view(120, 24), "older") {
		t.Fatal("expand")
	}
}

func TestFileMetadata(t *testing.T) {
	var file, inline part
	file.Filename = "notes.pdf"
	file.Body.Size = 2048
	inline.Filename = "logo.png"
	inline.Headers = append(inline.Headers, struct{ Name, Value string }{"Content-Disposition", "inline"})
	l := letter{Payload: part{Parts: []part{{Parts: []part{file, inline}}}}}
	v := l.parse(0, "me")
	if len(v.Files) != 1 || !strings.Contains(v.fileLabel(), "2.0 KiB") {
		t.Fatal(v.Files)
	}
	raw := "Content-Type: multipart/mixed; boundary=b\r\n\r\n--b\r\nContent-Type: text/plain\r\n\r\nhello\r\n--b\r\nContent-Type: application/pdf\r\nContent-Disposition: attachment; filename=notes.pdf\r\n\r\nx\r\n--b--\r\n"
	im := parseIMAP([]byte(raw), "me", "INBOX", 1, &imapclient.FetchMessageBuffer{})
	if !im.matches("has:attachment") || im.Files[0].Name != "notes.pdf" || im.Body != "hello" {
		t.Fatal(im.Files, im.Body)
	}
}
