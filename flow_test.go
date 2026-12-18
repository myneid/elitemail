package main

import (
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestClickTargets(t *testing.T) {
	m := demo()
	m.click(31, 1, 120, 30)
	if m.tab != 1 {
		t.Fatal("tab")
	}
	m.click(2, 4, 120, 30)
	if m.folder != 1 {
		t.Fatal("folder")
	}
	m.click(28, 5, 120, 30)
	if m.pos != 1 {
		t.Fatal("row")
	}
	m.click(88, 10, 120, 30)
	if !m.reading {
		t.Fatal("reader")
	}
	m.key(27)
	m.click(15, 3, 48, 20)
	if !m.reading || m.pos != 0 {
		t.Fatal("compact")
	}
}
func TestRefresh(t *testing.T) {
	m := demo()
	first := m.mail[0]
	m.apply(batch{tab: 0, err: errors.New("offline")})
	if len(m.visible()) != 3 {
		t.Fatal("lost inbox")
	}
	for range 2 {
		m.apply(batch{tab: 0, mail: []message{first}})
	}
	if len(m.visible()) != 1 || len(m.mail) != 6 || m.errors[0] != nil {
		t.Fatal("replacement")
	}
}
func TestCallback(t *testing.T) {
	ch := make(chan string, 1)
	f := callback("correct", ch)
	for _, v := range []string{"wrong", "correct"} {
		r := httptest.NewRequest("GET", "/callback?state="+v+"&code=sample", nil)
		w := httptest.NewRecorder()
		f(w, r)
		if v == "wrong" && (w.Code != 400 || len(ch) != 0) {
			t.Fatal("state")
		}
	}
	if len(ch) != 1 || <-ch != "sample" {
		t.Fatal("missing code")
	}
}
func TestScope(t *testing.T) {
	path := filepath.Join(t.TempDir(), "sample.json")
	if err := os.WriteFile(path, []byte(`{"installed":{"client_id":"demo","client_secret":"fake","token_uri":"https://invalid.example"}}`), 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := desktop(path)
	if err != nil || len(cfg.Scopes) != 1 || cfg.Scopes[0] != "https://www.googleapis.com/auth/gmail.readonly" || cfg.Endpoint.TokenURL != "https://oauth2.googleapis.com/token" {
		t.Fatal("configuration")
	}
}
