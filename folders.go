package main

import (
	tea "charm.land/bubbletea/v2"
	"context"
	"net/url"
	"sort"
	"strings"
)

type folderSpec struct{ name, q, id string }

var system = []folderSpec{
	{"Inbox", "", ""}, {"Starred", "is:starred", ""}, {"Unread", "is:unread", ""}, {"All Mail", "-in:spam -in:trash", ""},
	{"Snoozed", "is:snoozed", ""}, {"Sent", "in:sent", ""}, {"Drafts", "in:drafts", ""}, {"Important", "is:important", ""},
	{"Spam", "in:spam", ""}, {"Trash", "in:trash", ""}, {"Promotions", "category:promotions", ""},
	{"Combined Inbox", "in:inbox", ""},
}

type labelsResult struct {
	items []folderSpec
	err   error
}

func (g gmail) labels(ctx context.Context) labelsResult {
	var data struct {
		Labels []struct{ ID, Name, Type string }
	}
	out := labelsResult{}
	out.err = g.request(ctx, "labels", &data)
	for _, l := range data.Labels {
		if l.Type == "user" && l.ID != "" {
			out.items = append(out.items, folderSpec{name: clean(l.Name), id: l.ID})
		}
	}
	sort.Slice(out.items, func(i, j int) bool { return strings.ToLower(out.items[i].name) < strings.ToLower(out.items[j].name) })
	return out
}

type folderPage struct {
	mail []message
	next string
	err  error
	busy bool
}
type folderResult struct {
	index int
	more  bool
	page  folderPage
}

func (g gmail) getFolder(ctx context.Context, f folderSpec, token string) folderPage {
	args := url.Values{"maxResults": {threadPageSize}}
	if f.q != "" {
		args.Set("q", f.q)
	}
	if f.id != "" {
		args.Set("labelIds", f.id)
	}
	if f.q == "in:trash" || f.q == "in:spam" {
		args.Set("includeSpamTrash", "true")
	}
	if token != "" {
		args.Set("pageToken", token)
	}
	return g.threadPage(ctx, args, -1)
}

type folderState struct {
	custom         []folderSpec
	pages          map[int]folderPage
	folderTop      int
	labelError     bool
	expanded       bool
	tagsOpen, wide bool
}

func (m model) folderCount() int {
	if !m.live {
		return 4
	}
	if m.tagsOpen {
		return len(system) + len(m.custom)
	}
	return len(system)
}

// The disclosure row is a control, never a Gmail folder or a cache key.
func (m model) sidebarRows() int {
	if m.live {
		return m.folderCount() + 1
	}
	return m.folderCount()
}
func (m model) sidebarIndex(row int) int {
	if m.live && row == len(system) {
		return -1
	}
	if m.live && row > len(system) {
		return row - 1
	}
	return row
}
func (m *model) toggleTags(h int) {
	if !m.live {
		return
	}
	m.tagsOpen = !m.tagsOpen
	if !m.tagsOpen {
		m.folderTop = 0
		return
	}
	m.hidden = false
	m.expanded = true
	row := len(system) + 1
	if m.folder >= len(system) {
		row = m.folder + 1
	}
	m.folderTop = max(0, min(m.sidebarRows()-max(1, h-4), row-max(1, h-4)+1))
}
func (m model) spec(i int) folderSpec {
	if !m.live && i == 3 {
		return folderSpec{name: "All loaded"}
	}
	if i < len(system) {
		return system[i]
	}
	return m.custom[i-len(system)]
}
func (s *screen) fetchFolder(refresh, more bool) tea.Cmd {
	i := s.folder
	if !s.live || i == 0 {
		return nil
	}
	if s.pages == nil {
		s.pages = make(map[int]folderPage)
	}
	p, exists := s.pages[i]
	if p.busy || exists && !refresh && !more || more && p.next == "" {
		return nil
	}
	p.busy = true
	p.err = nil
	s.pages[i] = p
	token := ""
	if more {
		token = p.next
	}
	f := s.spec(i)
	return func() tea.Msg { return folderResult{i, more, s.reader.getFolder(s.ctx, f, token)} }
}
func (s *screen) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if r, ok := msg.(readResult); ok {
		s.finishRead(r)
		return s, nil
	}
	if handled, cmd := s.composeInput(msg); handled {
		return s, cmd
	}
	if handled, cmd := s.actionInput(msg); handled {
		return s, cmd
	}
	switch x := msg.(type) {
	case older:
		if x.generation == s.generation {
			s.reconcileReads(x.tab, x.page.mail)
		}
		s.appendOlder(x)
		return s, s.prepare()
	case labelsResult:
		s.labelError = x.err != nil
		if x.err == nil {
			s.custom = x.items
		}
		return s, nil
	case folderResult:
		s.reconcileReads(-x.index, x.page.mail)
		old := s.pages[x.index]
		if x.page.err != nil {
			old.busy = false
			old.err = x.page.err
			s.pages[x.index] = old
		} else {
			if x.more {
				x.page.mail = append(old.mail, x.page.mail...)
			}
			s.pages[x.index] = x.page
		}
		if s.folder == x.index {
			return s, s.prepare()
		}
		return s, nil
	case tea.MouseWheelMsg:
		left, _ := s.columns(s.w)
		if x.X < left && s.selected == 0 {
			d := 1
			if x.Button == tea.MouseWheelUp {
				d = -1
			}
			s.folderTop = max(0, min(s.sidebarRows()-max(1, s.h-4), s.folderTop+d))
			return s, nil
		}
	case tea.KeyPressMsg:
		if !s.search && s.selected == 0 {
			k := x.String()
			if x.Text == "R" {
				k = "R"
			}
			if x.Text == "H" || k == "H" || k == "shift+h" {
				if len(s.visible()) == 0 {
					return s, nil
				}
				s.showHeaders = !s.showHeaders
				s.scroll = 0
				if s.showHeaders {
					s.reading = true
					return s, tea.Batch(s.prepare(), s.markRead())
				}
				return s, s.prepare()
			}
			if k == "esc" {
				s.showHeaders = false
			}
			switch k {
			case "t":
				if s.live {
					s.toggleTags(s.h)
					return s, s.prepare()
				}
			case "w":
				if s.wide {
					s.wide = false
					s.reading = false
				} else if len(s.visible()) > 0 {
					s.wide = true
					s.reading = true
					return s, tea.Batch(s.prepare(), s.markRead())
				}
				return s, s.prepare()
			case "R", "shift+r":
				if s.live && s.folder > 0 {
					return s, s.fetchFolder(true, false)
				}
				return s, s.sync()
			case "0":
				if s.live {
					s.folder = len(system) - 1
					s.reset()
					s.folderTop = max(0, s.folder-max(1, s.h-4)+1)
					return s, tea.Batch(s.prepare(), s.fetchFolder(true, false))
				}
			case "n":
				if s.live && s.folder == 0 {
					return s, s.olderMail()
				}
				if s.live && s.folder > 0 {
					return s, s.fetchFolder(false, true)
				}
			case "b":
				if s.w < 100 {
					s.expanded = !s.expanded
					s.hidden = false
					return s, s.prepare()
				}
			}
		}
	}
	old := s.folder
	_, cmd := s.update(msg)
	if old != s.folder {
		row := s.folder
		if row >= len(system) {
			row++
		}
		s.folderTop = max(0, min(row, max(s.folderTop, row-max(1, s.h-4)+1)))
		return s, tea.Batch(cmd, s.fetchFolder(false, false))
	}
	return s, cmd
}
