package main

import (
	"context"
	"fmt"
	"image"
	"os"
	"testing"
	"time"
)

func TestPreviewLimits(t *testing.T) {
	s := &screen{}
	for i := range 20 {
		p := &preview{key: renderKey{page: i}}
		p.pic.Image = image.NewRGBA(image.Rect(0, 0, 2, 2))
		s.remember(p)
		s.remember(p)
	}
	if len(s.recent) != 16 || s.recent[15].key.page != 4 {
		t.Fatal("eviction")
	}
	p := &preview{key: renderKey{page: 21}}
	p.pic.Image = &image.RGBA{Rect: image.Rect(0, 0, 6000, 6000)}
	s.remember(p)
	if s.cachedPreview(p.key) != nil {
		t.Fatal("oversize")
	}
	w := &previewWorker{}
	if w.frame(context.Background(), renderKey{online: true}) != nil || w.cmd != nil {
		t.Fatal("online worker")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if w.frame(ctx, renderKey{}) != nil || w.cmd != nil {
		t.Fatal("stale frame")
	}
	if _, cmd := s.htmlAction(warmed{seq: -1, p: s.recent[5]}); cmd != nil || s.recent[0].key.page != 19 {
		t.Fatal("stale result")
	}
}

func TestWarmNavigation(t *testing.T) {
	path := os.Getenv("ELITEMAIL_TEST_WORKER")
	if path == "" {
		t.Skip("optional macOS worker")
	}
	w := &previewWorker{path: path}
	defer w.close()
	s := &screen{ctx: context.Background(), w: 120, h: 32}
	s.worker = w
	s.helper = os.Getenv("ELITEMAIL_TEST_RENDERER")
	s.remote = true
	for i := range 5 {
		html := fmt.Sprintf(`<h1>Message %d</h1><a href="https://example.org/%d">link</a><img src="https://example.invalid/track">`, i, i)
		s.mail = append(s.mail, message{HTML: html})
	}
	s.pos = 2
	cmd := s.prepare()
	for i := range 5 {
		if cmd == nil {
			t.Fatal("missing render", i)
		}
		start := time.Now()
		msg := cmd()
		t.Log("frame", i, time.Since(start))
		_, cmd = s.Update(msg)
	}
	if cmd != nil || len(s.recent) != 5 || s.current.key.html != s.mail[2].HTML {
		t.Fatal("prefetch")
	}
	pid := w.cmd.Process.Pid
	for _, i := range []int{3, 4, 1, 0, 2} {
		s.pos = i
		start := time.Now()
		if s.prepare() != nil {
			t.Fatal("cache miss")
		}
		t.Log("selection", i, time.Since(start))
		p := s.current
		if p.key.online || p.loaded != 0 || len(p.links) != 1 || p.links[0].URL != fmt.Sprintf("https://example.org/%d", i) {
			t.Fatal("wrong preview")
		}
	}
	if w.cmd.Process.Pid != pid {
		t.Fatal("restarted")
	}
	for i := range 3 {
		start := time.Now()
		if renderPage(s.ctx, s.helper, s.recent[i].key).failed {
			t.Fatal("legacy helper")
		}
		t.Log("one-shot without old delay", time.Since(start))
	}
}
