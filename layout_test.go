package main

import (
	tea "charm.land/bubbletea/v2"
	"image"
	"strings"
	"testing"
)

func TestAllTags(t *testing.T) {
	m := model{live: true, boxes: []*mailbox{{email: "me@example.org", custom: []folderSpec{{name: "Example label", id: "label_1"}}}}}
	v := m.view(120, 30)
	if strings.Contains(v, "Example label") || !strings.Contains(v, "All Tags") || !strings.Contains(v, "All Mail") {
		t.Fatal("collapsed")
	}
	m.click(2, m.sidebarY(entryTags, 0), 120, 30)
	if !m.tagsOpen || !strings.Contains(m.view(120, 30), "Example label") {
		t.Fatal("expand")
	}
	m.click(2, m.sidebarY(entryFolder, len(system)), 120, 30)
	if m.spec(m.folder).id != "label_1" {
		t.Fatal("selection")
	}
	m.click(2, m.sidebarY(entryTags, 0), 120, 30)
	if m.tagsOpen || m.spec(m.folder).id != "label_1" {
		t.Fatal("collapse lost selection")
	}
	m.key('f')
	if m.folder != 0 {
		t.Fatal("hidden tag")
	}
}
func TestAspect(t *testing.T) {
	s := &screen{model: demo(), w: 120, h: 30}
	p := &preview{key: renderKey{w: 60, h: 24}, pic: tea.Image{Image: image.NewRGBA(image.Rect(0, 0, 540, 1080)), Width: 60, Height: 60}}
	s.current = p
	s.Update(tea.ImageSupportMsg{CellWidth: 8, CellHeight: 20})
	if s.heightFor(p) != 48 || s.linkRow(p, 24) != 30 {
		t.Fatal("scaled link")
	}
	s.Update(tea.ImageSupportMsg{CellWidth: 12, CellHeight: 18})
	if s.heightFor(p) != 80 || s.linkRow(p, 40) != 30 {
		t.Fatal("wide cell")
	}
	s.Update(tea.KeyPressMsg{Code: 'w', Text: "w"})
	if l, m := s.columns(120); l+m != 0 {
		t.Fatal("wide reader")
	}
	s.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if l, m := s.columns(120); l+m == 0 {
		t.Fatal("back")
	}
}

func TestBodyURLGutters(t *testing.T) {
	m := model{reading: true, mail: []message{{Inbox: true, Body: "See https://example.org/" + strings.Repeat("x", 300) + "?q=1"}}}
	v := m.view(100, 24)
	if n := strings.Count(v, "↩"); n < 2 || n != strings.Count(v, "↪") || !strings.Contains(v, "?q=1") {
		t.Fatal("missing continuation markers")
	}
	m.mail[0].Body = strings.Repeat("word ", 80)
	if strings.ContainsAny(m.view(100, 24), "↩↪") {
		t.Fatal("marked prose")
	}
}
