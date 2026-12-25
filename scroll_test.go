package main

import (
	tea "charm.land/bubbletea/v2"
	"context"
	"io"
	"net/http"
	"os"
	"strings"
	"testing"
)

func TestScrolling(t *testing.T) {
	path := os.Getenv("ELITEMAIL_TEST_RENDERER")
	if path == "" {
		t.Skip("optional renderer")
	}
	s := &screen{ctx: context.Background(), model: demo(), w: 120, h: 32}
	s.helper = path
	s.mail[0].HTML = `<div style="height:950px">header</div><a href="https://example.org">bottom</a>`
	cmd := s.prepare()
	s.Update(cmd())
	v := s.View()
	if len(v.Images) != 1 || s.current.pic.Height <= 26 || len(s.current.links) == 0 {
		t.Fatal("expected a scrollable image")
	}
	original := s.current
	for range 12 {
		_, cmd = s.Update(tea.MouseWheelMsg{X: 80, Y: 9, Button: tea.MouseWheelDown})
		if cmd != nil || s.current != original {
			t.Fatal("scroll rendered again")
		}
	}
	pic := s.View().Images[0]
	if pic.Y >= 5 || pic.Image != v.Images[0].Image || pic.Clip.Min.Y != 5 || pic.Clip.Max.Y != 31 {
		t.Fatal("incorrect clip")
	}
	box := s.current.links[0].Boxes[0]
	s.Update(tea.MouseClickMsg{Button: tea.MouseLeft, X: pic.X + int(box[0]), Y: pic.Y + int(box[1])})
	if s.selected != 1 {
		t.Fatal("link after scroll")
	}
	s.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	s.pos = 1
	s.prepare()
	s.pos = 0
	if s.prepare() != nil || s.current != original {
		t.Fatal("cache miss")
	}
}
func TestFolderSync(t *testing.T) {
	g := newGmail("test")
	g.client.Transport = fake(func(r *http.Request) (*http.Response, error) {
		if r.Method != "GET" {
			t.Fatal("write")
		}
		q := r.URL.Query()
		body := `{"threads":[{"id":"abc"}],"nextPageToken":"more"}`
		switch {
		case strings.HasSuffix(r.URL.Path, "/labels"):
			body = `{"labels":[{"type":"system","name":"INBOX"},{"type":"user","name":"Team / New","id":"Label_1"}]}`
		case strings.HasSuffix(r.URL.Path, "/abc"):
			body = `{"messages":[{"id":"abc","snippet":"outside inbox"}]}`
		case q.Get("pageToken") == "more":
			body = `{"threads":[]}`
		case q.Get("labelIds") == "Label_1":
		case q.Get("q") == "-in:spam -in:trash":
		default:
			t.Fatal("unexpected folder", q)
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	s := &screen{ctx: context.Background(), w: 120, h: 30}
	s.live = true
	box := s.use("test", "me@example.org")
	box.g = g
	s.Update(g.labels(s.ctx, box.email))
	if len(box.custom) != 1 {
		t.Fatal("labels")
	}
	for _, i := range []int{3, len(system)} {
		s.folder = i
		cmd := s.fetchFolder(false, false)
		s.Update(cmd())
		if len(s.visible()) != 1 || box.pages[i].next != "more" {
			t.Fatal("folder page")
		}
		s.Update(s.fetchFolder(false, true)())
		if box.pages[i].next != "" || len(s.visible()) != 1 {
			t.Fatal("more")
		}
	}
	s.folderTop = 3
	s.click(3, s.sidebarY(entryFolder, 3), 120, 30)
	if s.folder != 3 {
		t.Fatal("scrolled sidebar")
	}
}
