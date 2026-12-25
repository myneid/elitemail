package main

import (
	tea "charm.land/bubbletea/v2"
	lip "charm.land/lipgloss/v2"
	"context"
	"image"
	"strings"
)

type screen struct {
	recentReads   map[string]map[string]bool
	readingIDs    map[string]bool
	generation    int
	draft         *editor
	privateAlerts bool
	noCache       bool
	// manualAuth means sign-in needs a pasted redirect, so the modal cannot
	// complete one itself.
	manualAuth bool
	panel      accountPanel
	actionState
	htmlState
	model
	w, h      int
	ctx       context.Context
	updates   chan batch
	remaining int
}

func (s *screen) next() tea.Cmd {
	ch := s.updates
	return func() tea.Msg {
		select {
		case b := <-ch:
			return b
		case <-s.ctx.Done():
			return nil
		}
	}
}
func (s *screen) sync() tea.Cmd {
	if s.busyAction || s.confirmID != "" {
		s.deferredRefresh = true
		return nil
	}
	if !s.live || s.updates != nil {
		return nil
	}
	boxes := s.active()
	if len(boxes) == 0 {
		return nil
	}
	s.generation++
	for _, b := range boxes {
		b.pending = [4]bool{true, true, true, true}
	}
	s.remaining = len(tabs) * len(boxes)
	s.updates = make(chan batch, s.remaining)
	for _, b := range boxes {
		box := b
		go box.g.load(s.ctx, box.email, s.updates)
	}
	return s.next()
}
func (s *screen) Init() tea.Cmd {
	if !s.live {
		return nil
	}
	cmds := []tea.Cmd{refreshTimer(), s.sync()}
	for _, b := range s.boxes {
		box := b
		cmds = append(cmds, s.checkMail(box.email, ""), func() tea.Msg { return box.g.labels(s.ctx, box.email) })
	}
	return tea.Batch(cmds...)
}
func (s *screen) update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if handled, cmd := s.threadInput(msg); handled {
		return s, cmd
	}
	if handled, cmd := s.htmlAction(msg); handled {
		return s, cmd
	}
	pos, reply, reading, search := s.pos, s.replyID, s.reading, s.search
	forward := false
	switch x := msg.(type) {
	case refreshDue:
		return s, tea.Batch(refreshTimer(), s.autoRefresh())
	case checkDue:
		return s, s.checkMail(x.account, x.cursor)
	case mailCheck:
		return s, s.afterCheck(x)
	case tea.WindowSizeMsg:
		s.w = x.Width
		s.h = x.Height
	case tea.KeyPressMsg:
		k := x.String()
		forward = !s.reading && !s.search && (k == "down" || x.Text == "j")
		if k == "ctrl+c" {
			return s, tea.Quit
		}

		switch k {
		case "up", "down":
			if !s.search {
				if k == "up" {
					s.key('k')
				} else {
					s.key('j')
				}
			}
		case "enter":
			s.key(13)
			if !search && !reading && s.reading {
				return s, tea.Batch(s.prepare(), s.markRead())
			}
		case "esc":
			s.key(27)
		case "backspace":
			s.key(127)
		case "tab":
			s.key(9)
		default:
			for _, r := range x.Text {
				if s.key(r) {
					return s, tea.Quit
				}
			}
		}
	case tea.MouseClickMsg:
		if x.Button == tea.MouseLeft && !s.search {
			if s.click(x.X, x.Y, s.w, s.h) {
				return s, tea.Batch(s.prepare(), s.markRead())
			}
		}
	case tea.MouseWheelMsg:
		if x.Y >= 2 && x.Y < s.h-1 && !s.search {
			left, mid := s.columns(s.w)
			if x.X < left {
				break
			}
			delta := 1
			if x.Button == tea.MouseWheelUp {
				delta = -1
			} else if x.Button != tea.MouseWheelDown {
				break
			}
			if x.X >= left+mid {
				s.scroll = max(0, s.scroll+delta*3)
			} else {
				forward = delta > 0
				s.replyID = ""
				s.pos = max(0, min(len(s.visible())-1, s.pos+delta))
				s.scroll = 0
			}
		}
	case batch:
		s.reconcileReads(x.account, x.tab, x.mail)
		s.apply(x)
		if box := s.inbox(x.account); x.err == nil && box != nil && box.store != nil {
			if err := box.store.save(x); err != nil {
				s.cacheError = true
			}
		}
		if s.remaining--; s.remaining <= 0 {
			s.updates = nil
			return s, s.prepare()
		}
		return s, tea.Batch(s.next(), s.prepare())
	}
	var read, olderCmd tea.Cmd
	if !search && (pos != s.pos || reply != s.replyID) {
		switch x := msg.(type) {
		case tea.KeyPressMsg:
			switch x.String() {
			case "j", "k", "down", "up":
				read = s.markRead()
			}
		case tea.MouseWheelMsg:
			read = s.markRead()
		}
	}
	if forward {
		olderCmd = s.prefetchOlder()
	}
	return s, tea.Batch(s.prepare(), read, olderCmd)
}
func (s *screen) View() tea.View {
	if s.draft != nil {
		v := tea.NewView(s.draft.view(s.w, s.h, s.writable))
		v.AltScreen = true
		// Keep the Kitty upload alive while the editor covers the reader.
		// An empty clip hides every placement without dropping the picture.
		if p := s.current; p != nil && !p.failed {
			pic := p.pic
			pic.Height = s.heightFor(p)
			pic.Clip = &image.Rectangle{}
			v.Images = []tea.Image{pic}
		}
		return v
	}
	s.imageShowing = s.current != nil && !s.current.failed && !s.search && !s.panelActive()
	backdrop := strings.ReplaceAll(s.view(s.w, s.h), "\r\n", "\n")
	if s.panelActive() {
		v := tea.NewView(overlay(backdrop, s.panelView(s.w, s.h), s.w, s.h))
		v.AltScreen = true
		v.MouseMode = tea.MouseModeCellMotion
		// Hide any Kitty placement so the picture cannot sit on the modal.
		if p := s.current; p != nil && !p.failed {
			pic := p.pic
			pic.Height = s.heightFor(p)
			pic.Clip = &image.Rectangle{}
			v.Images = []tea.Image{pic}
		}
		return v
	}
	v := tea.NewView(backdrop)
	v.AltScreen = true
	v.MouseMode = tea.MouseModeCellMotion
	s.drawHTML(&v)
	s.actionFooter(&v)
	return v
}

// overlay floats the modal in the middle of the mail view. Compositing on
// a cell canvas keeps the styling of both layers intact, which splicing
// styled strings by hand would not.
func overlay(backdrop, box string, w, h int) string {
	if w <= 0 || h <= 0 {
		return box
	}
	bw, bh := lip.Width(box), lip.Height(box)
	x, y := max(0, (w-bw)/2), max(0, (h-bh)/2)
	// A Compositor honours each layer's position; Canvas.Compose would draw
	// every layer at the origin and blank whatever the top layer misses.
	return lip.NewCompositor(
		lip.NewLayer(backdrop).Z(0),
		lip.NewLayer(box).X(x).Y(y).Z(1),
	).Render()
}

var palette = map[string]lip.Style{
	active:    lip.NewStyle().Bold(true).Foreground(lip.Color("#09242c")).Background(lip.Color("#77e4d0")),
	accent:    lip.NewStyle().Bold(true).Foreground(lip.Color("#87dfd3")),
	muted:     lip.NewStyle().Foreground(lip.Color("#92a3bc")),
	"97;44":   lip.NewStyle().Foreground(lip.Color("#cfdef8")).Background(lip.Color("#243b59")),
	"1;97;44": lip.NewStyle().Bold(true).Foreground(lip.Color("#ffffff")).Background(lip.Color("#243b59")),
	"1;97":    lip.NewStyle().Bold(true).Foreground(lip.Color("#f1f6fc")),
	"36":      lip.NewStyle().Foreground(lip.Color("#a0bdd5")).Background(lip.Color("#152639")),
	"37":      lip.NewStyle().Foreground(lip.Color("#c4d3e7")),
}

func init() { paint = func(style, text string) string { return palette[style].Render(text) } }
