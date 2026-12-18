package main

import (
	"bufio"
	"context"
	"encoding/json"
	"io"
	"os/exec"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"
)

// One offline frame in flight. Finish a started frame even on navigation:
// the new selection may be that very frame. Never queue stale requests.
type previewWorker struct {
	mu     sync.Mutex
	path   string
	cmd    *exec.Cmd
	input  io.WriteCloser
	output *bufio.Reader
	last   *preview
}

func (w *previewWorker) close() {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.stop()
}
func (w *previewWorker) stop() {
	if w.cmd != nil {
		w.input.Close()
		w.cmd.Process.Kill()
		w.cmd.Wait()
		w.cmd = nil
	}
}
func (w *previewWorker) start() error {
	cmd := exec.Command(w.path)
	in, err := cmd.StdinPipe()
	if err != nil {
		return err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		in.Close()
		return err
	}
	if err = cmd.Start(); err != nil {
		in.Close()
		out.Close()
		return err
	}
	w.cmd, w.input, w.output = cmd, in, bufio.NewReader(out)
	return nil
}
func (w *previewWorker) frame(ctx context.Context, k renderKey) *preview {
	w.mu.Lock()
	defer w.mu.Unlock()
	if ctx.Err() != nil || k.online {
		return nil
	}
	if w.last != nil && w.last.key == k {
		copy := *w.last
		return &copy
	}
	if w.cmd == nil && w.start() != nil {
		return nil
	}
	process := w.cmd.Process
	timer := time.AfterFunc(8*time.Second, func() { process.Kill() })
	defer timer.Stop()
	if err := json.NewEncoder(w.input).Encode([]any{k.html, k.w, k.h, k.page}); err != nil {
		w.stop()
		return nil
	}
	data, err := w.output.ReadBytes('\n')
	if err != nil {
		w.stop()
		return nil
	}
	p := decodePreview(k, data)
	if p.failed {
		w.stop()
		return nil
	}
	copy := *p
	w.last = &copy
	return p
}

type warmed struct {
	seq  int
	p    *preview
	rest []renderKey
}

func (s *screen) warm(keys []renderKey) tea.Cmd {
	if len(keys) == 0 {
		return nil
	}
	seq, ctx, worker := s.serial, s.previewCtx, s.worker
	return func() tea.Msg {
		p := worker.frame(ctx, keys[0])
		return warmed{seq, p, keys[1:]}
	}
}

func (s *screen) neighbors() tea.Cmd {
	if s.worker == nil || s.plain || s.search || s.reading || s.previewCtx == nil {
		return nil
	}
	rows := s.visible()
	left, mid := s.columns(s.w)
	width := min(s.w-left-mid, 180)
	if width < 18 {
		return nil
	}
	var keys []renderKey
	for _, delta := range []int{1, -1, 2, -2} {
		i := s.pos + delta
		if i < 0 || i >= len(rows) {
			continue
		}
		row := rows[i]
		_, n := s.strip(row, s.h)
		height := min(s.h-6-n, 72)
		k := renderKey{html: s.focused(row).HTML, w: width, h: height}
		if k.html == "" || height < 4 || k == s.wanted || s.cachedPreview(k) != nil {
			continue
		}
		keys = append(keys, k)
	}
	return s.warm(keys)
}

func (s *screen) cachedPreview(k renderKey) *preview {
	for _, p := range s.recent {
		if p.key == k {
			return p
		}
	}
	return nil
}

func (s *screen) remember(p *preview) {
	if p == nil || p.failed {
		return
	}
	// Rebuild rather than subslice: evicted images must be collectible.
	next := make([]*preview, 0, 16)
	bytes := 0
	for _, v := range append([]*preview{p}, s.recent...) {
		if len(next) > 0 && v.key == p.key {
			continue
		}
		b := v.pic.Image.Bounds()
		size := b.Dx()*b.Dy()*4 + len(v.key.html)
		if bytes+size > 96<<20 {
			continue
		}
		next = append(next, v)
		bytes += size
		if len(next) == 16 {
			break
		}
	}
	s.recent = next
}
