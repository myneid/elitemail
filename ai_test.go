package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAIQueries(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	t.Setenv("XDG_CACHE_HOME", filepath.Join(home, "cache"))
	t.Setenv("ELITEMAIL_AI_DOWNLOADS", "0")
	t.Setenv("ELITEMAIL_AI_ACCOUNTS", "a@example.org,b@example.org")
	root, _ := os.UserCacheDir()
	if err := saveRegistry([]accountRecord{{Email: "a@example.org", Kind: kindIMAP}, {Email: "b@example.org", Kind: kindIMAP}, {Email: "c@example.org", Kind: kindIMAP}}); err != nil {
		t.Fatal(err)
	}
	s, err := openStore(root, "a@example.org")
	if err != nil {
		t.Fatal(err)
	}
	m := message{ID: "1", Inbox: true, Unread: true, Account: "wrong", From: "Alice", Subject: "Invoice", Body: "private", HTML: "never", Files: []mailFile{{"doc", 3}}, threadMeta: threadMeta{ThreadID: "t", Timestamp: 1704067200000}}
	n := m
	n.ID = "2"
	n.Timestamp++
	n.Unread = false
	if err = s.save(batch{mail: []message{m, n, m}}); err != nil {
		t.Fatal(err)
	}
	s.db.Close()
	paths, _ := filepath.Glob(filepath.Join(root, "elitemail", "*.db"))
	before, _ := os.ReadFile(paths[0])
	query := func(name, args string) string {
		t.Helper()
		out, e := mailQuery(name, []byte(args))
		if e != nil {
			t.Fatal(e)
		}
		b, _ := json.Marshal(out)
		return string(b)
	}
	for _, tc := range []struct{ name, args, want string }{
		{"list_accounts", "{}", "b@example.org"},
		{"sync_status", "{}", `"available":false`},
		{"check_inbox", `{"limit":1}`, `"next_offset":1`},
		{"search_email", `{"unread":true,"from":"AL","subject":"voice","text":"priv","after":"2024-01-01","before":"2024-01-02"}`, `"id":"1"`},
		{"read_email", `{"account":"a@example.org","id":"1"}`, "private"},
		{"read_thread", `{"account":"a@example.org","thread":"t"}`, `"id":"2"`},
		{"list_attachments", `{"account":"a@example.org","id":"1"}`, "doc"},
	} {
		got := query(tc.name, tc.args)
		if !strings.Contains(got, tc.want) || strings.Contains(got, "never") || strings.Contains(got, "wrong") || strings.Contains(got, "c@example.org") || !strings.HasPrefix(tc.name, "read") && strings.Contains(got, "private") {
			t.Fatal(tc.name, got)
		}
	}
	for _, tc := range [][2]string{{"check_inbox", `{"account":"c@example.org"}`}, {"read_email", `{"id":"1"}`}, {"get_attachment", `{"account":"a@example.org","id":"1","index":0}`}, {"check_inbox", `{"write":true}`}, {"search_email", `{"after":"today"}`}} {
		if _, e := mailQuery(tc[0], []byte(tc[1])); e == nil {
			t.Fatal(tc)
		}
	}
	after, _ := os.ReadFile(paths[0])
	files, _ := os.ReadDir(filepath.Dir(paths[0]))
	if !bytes.Equal(before, after) || len(files) != 1 {
		t.Fatal("cache changed")
	}
}

func TestMailMCP(t *testing.T) {
	t.Setenv("ELITEMAIL_AI_ACCOUNTS", "")
	t.Setenv("HOME", t.TempDir())
	input := `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-06-18"}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/list"}
{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"list_accounts"}}
{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"send"}}
`
	var out bytes.Buffer
	if err := serveMail(strings.NewReader(input), &out); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 4 || !strings.Contains(lines[0], "2025-06-18") || strings.Count(lines[1], "inputSchema") != 8 || !strings.Contains(lines[2], `"isError":false`) || !strings.Contains(lines[3], `"isError":true`) {
		t.Fatal(lines)
	}
}

func TestAIFile(t *testing.T) {
	g := gmail{client: &http.Client{Transport: fake(func(r *http.Request) (*http.Response, error) {
		if r.Method != "GET" {
			t.Fatal(r.Method)
		}
		body := `{"id":"1","payload":{"filename":"doc","body":{"attachmentId":"a","size":3}}}`
		if strings.HasSuffix(r.URL.Path, "/attachments/a") {
			body = `{"data":"YWJj"}`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})}}
	data, err := g.aiFile(context.Background(), "1", 0, mailFile{"doc", 3})
	if err != nil || string(data) != "abc" {
		t.Fatal(err)
	}
	mime := "MIME-Version: 1.0\r\nContent-Type: multipart/mixed; boundary=x\r\n\r\n--x\r\nContent-Type: application/octet-stream\r\nContent-Disposition: attachment; filename=doc\r\n\r\nabc\r\n--x--\r\n"
	data, err = extractMailFile([]byte(mime), 0, "doc")
	if err != nil || string(data) != "abc" {
		t.Fatal(err)
	}
}
