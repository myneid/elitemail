package main

import (
	tea "charm.land/bubbletea/v2"
	"context"
	"fmt"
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
	account string
	items   []folderSpec
	err     error
}

func (g gmail) labels(ctx context.Context, account string) labelsResult {
	var data struct {
		Labels []struct{ ID, Name, Type string }
	}
	out := labelsResult{account: account}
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
	account string
	index   int
	more    bool
	page    folderPage
}

func (g gmail) getFolder(ctx context.Context, f folderSpec, token, account string) folderPage {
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
	return g.threadPage(ctx, args, -1, account)
}

type folderState struct {
	folderTop      int
	expanded       bool
	tagsOpen, wide bool
}

func (m model) folderCount() int {
	if !m.live {
		return 4
	}
	if m.tagsOpen {
		return len(system) + len(m.customLabels())
	}
	return len(system)
}

const (
	entryHeader = iota
	entryAccount
	entryFolder
	entryTags
	entrySettings
)

type sidebarEntry struct {
	label string
	kind  int
	index int
}

// sidebar is the single source of truth for the left column: both drawing
// and clicking read the same list, so the two can never drift apart.
func (m model) sidebar() []sidebarEntry {
	var out []sidebarEntry
	if len(m.boxes) > 1 {
		out = append(out, sidebarEntry{label: "ACCOUNTS", kind: entryHeader})
		out = append(out, sidebarEntry{label: "All accounts", kind: entryAccount, index: allAccounts})
		for i, b := range m.boxes {
			out = append(out, sidebarEntry{label: b.label, kind: entryAccount, index: i + 1})
		}
	}
	if m.live {
		out = append(out, sidebarEntry{label: "⚙ Settings", kind: entrySettings})
	}
	head := "FOLDERS"
	if m.labelFailed() {
		head += " !"
	}
	out = append(out, sidebarEntry{label: head, kind: entryHeader})
	limit := m.folderCount()
	for i := 0; i < limit && i < len(system); i++ {
		out = append(out, sidebarEntry{label: m.spec(i).name, kind: entryFolder, index: i})
	}
	if !m.live {
		return out
	}
	custom := m.customLabels()
	marker := "▸"
	if m.tagsOpen {
		marker = "▾"
	}
	out = append(out, sidebarEntry{label: fmt.Sprintf("%s All Tags %d", marker, len(custom)), kind: entryTags})
	if m.tagsOpen {
		for i := range custom {
			out = append(out, sidebarEntry{label: "  " + custom[i].name, kind: entryFolder, index: len(system) + i})
		}
	}
	return out
}

// style decides how one sidebar row is painted for the current selection.
func (m model) entryStyle(e sidebarEntry) string {
	switch e.kind {
	case entryHeader:
		return "sideHead"
	case entryAccount:
		if e.index == m.box {
			return "sideOn"
		}
		return "side"
	case entryTags:
		if !m.tagsOpen && m.folder >= len(system) {
			return "sideOn"
		}
		return "sideHead"
	case entrySettings:
		return "settings"
	}
	if e.index == m.folder {
		return "sideOn"
	}
	if e.kind == entryFolder {
		switch e.index {
		case 1:
			return "starSide"
		case 2:
			return "unreadSide"
		case 9:
			return "trashSide"
		}
	}
	return "side"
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
	m.scrollToFolder(h)
}

// scrollToFolder keeps the selected folder visible after the list changes.
func (m *model) scrollToFolder(h int) {
	rows := m.sidebar()
	target := 0
	for i, e := range rows {
		if e.kind == entryFolder && e.index == m.folder {
			target = i
		}
	}
	view := max(1, h-4)
	m.folderTop = max(0, min(max(0, len(rows)-view), max(m.folderTop, target-view+1)))
	if target < m.folderTop {
		m.folderTop = target
	}
}

func (m model) spec(i int) folderSpec {
	if !m.live && i == 3 {
		return folderSpec{name: "All loaded"}
	}
	if i < len(system) {
		return system[i]
	}
	custom := m.customLabels()
	if j := i - len(system); j >= 0 && j < len(custom) {
		return custom[j]
	}
	return folderSpec{name: "Unknown"}
}

// fetchFolder asks every selected account for the same folder. Each reply
// lands separately so a slow account never blocks the others.
func (s *screen) fetchFolder(refresh, more bool) tea.Cmd {
	i := s.folder
	if !s.live || i == 0 {
		return nil
	}
	var cmds []tea.Cmd
	for _, b := range s.active() {
		f, ok := b.resolve(i, s.spec(i))
		if !ok {
			continue
		}
		p := b.page(i)
		_, exists := b.pages[i]
		if p.busy || exists && !refresh && !more || more && p.next == "" {
			continue
		}
		token := ""
		if more {
			token = p.next
		}
		p.busy = true
		p.err = nil
		b.setPage(i, p)
		box, folder, want := b, f, more
		cmds = append(cmds, func() tea.Msg {
			return folderResult{box.email, i, want, box.g.getFolder(s.ctx, folder, token, box.email)}
		})
	}
	return tea.Batch(cmds...)
}
func (s *screen) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	m, cmd := s.handleEvent(msg)
	// Retry on the first safe event, including the last batch of a prior sync.
	if s.live && s.folder == 0 && s.updates == nil && !s.reading && !s.search && s.query == "" && s.draft == nil && s.selected == 0 && !s.busyAction && s.confirmID == "" {
		for _, b := range s.active() {
			if b.inboxDirty {
				return m, tea.Batch(cmd, s.sync())
			}
		}
	}
	return m, cmd
}

func (s *screen) handleEvent(msg tea.Msg) (tea.Model, tea.Cmd) {
	if c, ok := msg.(mailChoice); ok {
		return s, s.runChoice(c)
	}
	if r, ok := msg.(readResult); ok {
		s.finishRead(r)
		return s, nil
	}
	// The settings modal is on top of everything, so it sees input first.
	if handled, cmd := s.panelInput(msg); handled {
		return s, cmd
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
			x.page.mail = s.reconcileInbox(x.account, x.tab, x.page.mail)
		}
		s.appendOlder(x)
		return s, s.prepare()
	case labelsResult:
		if b := s.boxFor(x.account); b != nil {
			b.labelError = x.err != nil
			if x.err == nil {
				b.custom = x.items
			}
		}
		return s, nil
	case folderResult:
		b := s.boxFor(x.account)
		if b == nil {
			return s, nil
		}
		s.reconcileReads(x.account, -x.index, x.page.mail)
		k := readKey(x.account, -x.index, "")
		actions := s.pendingActions[k]
		delete(s.pendingActions, k)
		for _, r := range actions {
			q := s.spec(x.index).q
			if r.trash && q == "in:trash" {
				// The old Trash listing may not yet contain the moved message.
				delete(b.pages, x.index)
				if s.folder == x.index {
					return s, s.fetchFolder(true, false)
				}
				return s, nil
			}
			x.page.mail = r.filterFolder(x.page.mail, q)
		}
		old := b.page(x.index)
		if x.page.err != nil {
			old.busy = false
			old.err = x.page.err
			b.setPage(x.index, old)
		} else {
			if b.learn(x.page.mail) != nil {
				s.cacheError = true
			}
			if x.more {
				x.page.mail = append(old.mail, x.page.mail...)
			}
			b.setPage(x.index, x.page)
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
			rows := len(s.sidebar())
			s.folderTop = max(0, min(max(0, rows-max(1, s.h-4)), s.folderTop+d))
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
			case ",":
				s.openPanel()
				return s, nil
			case "m":
				if len(s.boxes) > 1 {
					s.cycleAccount()
					return s, tea.Batch(s.prepare(), s.fetchFolder(false, false))
				}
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
					s.scrollToFolder(s.h)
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
			if n := accountKey(k, x.Text); n >= 0 && n <= len(s.boxes) && len(s.boxes) > 1 {
				s.selectAccount(n)
				return s, tea.Batch(s.prepare(), s.fetchFolder(false, false))
			}
		}
	}
	old, box := s.folder, s.box
	_, cmd := s.update(msg)
	if s.settingsRequested {
		s.settingsRequested = false
		s.openPanel()
		return s, cmd
	}
	if old != s.folder || box != s.box {
		s.scrollToFolder(s.h)
		return s, tea.Batch(cmd, s.fetchFolder(false, false))
	}
	return s, cmd
}

// accountKey maps Alt+0..9 to an account slot: 0 is every account merged.
func accountKey(k, text string) int {
	rest, ok := strings.CutPrefix(k, "alt+")
	if !ok || text != "" && text != rest {
		return -1
	}
	if len(rest) != 1 || rest[0] < '0' || rest[0] > '9' {
		return -1
	}
	return int(rest[0] - '0')
}
