package main

import (
	tea "charm.land/bubbletea/v2"
	"context"
	"encoding/base64"
	"os"
	"testing"
)

func TestHTML(t *testing.T) {
	msg := letter{}
	msg.Payload.MimeType = "text/html"
	msg.Payload.Body.Data = base64.RawURLEncoding.EncodeToString([]byte("<b>OK</b>"))
	if msg.parse(0, "me@example.org").HTML != "<b>OK</b>" {
		t.Fatal("HTML missing")
	}
	for _, raw := range []string{"javascript:x", "https://user@host/path", "file:///etc", "data:x", "https://x\n"} {
		if safeWeb(raw) {
			t.Fatal("unsafe")
		}
	}
	if !safeWeb("https://example.org/") {
		t.Fatal("web")
	}
}
func TestHelper(t *testing.T) {
	path := os.Getenv("ELITEMAIL_TEST_RENDERER")
	if path == "" {
		t.Skip("optional renderer")
	}
	s := &screen{ctx: context.Background(), model: demo(), w: 120, h: 32}
	s.helper = path
	cmd := s.prepare()
	s.Update(cmd())
	v := s.View()
	if len(v.Images) != 1 || v.Images[0].X != 58 || v.Images[0].Y != 5 || len(s.current.links) != 1 {
		t.Fatal("placement or links")
	}
	b := s.current.links[0].Boxes[0]
	s.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: 58 + int(b[0]), Y: 5 + int(b[1])})
	if s.selected != 1 || len(s.View().Images) != 0 {
		t.Fatal("click")
	}
	s.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if s.selected != 0 {
		t.Fatal("cancel")
	}
}
