package main

import (
	"sort"
	"strings"
)

func (m model) columns(w int) (left, mid int) {
	if m.wide && m.reading {
		return 0, 0
	}
	if (w >= 100 || m.expanded && w >= 50 && !m.reading) && !m.hidden {
		left = 17
	}
	if w-left >= 69 {
		mid = min(44, (w-left)*2/5)
	} else if !m.reading {
		mid = w - left
	}
	return
}
func (m *model) click(x, y, w, h int) (selected bool) {
	if x < 0 || y < 0 || x >= w || y >= h-1 || w < 32 || h < 9 {
		return
	}
	if y == 1 {
		for i := range 4 {
			if x < w*(i+1)/4 {
				m.key(rune('1' + i))
				return
			}
		}
	}
	if y < 2 {
		return
	}
	left, mid := m.columns(w)
	switch {
	case x < left:
		rows := m.sidebar()
		if i := y - 2 + m.folderTop; i >= 0 && i < len(rows) {
			switch e := rows[i]; e.kind {
			case entryAccount:
				m.selectAccount(e.index)
			case entryTags:
				m.toggleTags(h)
			case entrySettings:
				// The model cannot open the modal itself; the screen does it
				// once this click has been applied.
				m.settingsRequested = true
			case entryFolder:
				m.folder = e.index
				m.reset()
			}
		}
	case x < left+mid:
		if y < 3 {
			return
		}
		lines := m.inboxLines(m.visible(), mid, h)
		if y-3 >= len(lines) {
			return
		}
		if i := lines[y-3].index; i >= 0 {
			m.replyID = ""
			m.pos = i
			m.scroll = 0
			m.reading = mid == w-left
			selected = true
		}
	default:
		m.key(13)
		selected = m.reading
	}
	return selected
}

// sameAccount treats an unset account as the only signed-in account, which
// keeps single-account callers and offline tests working unchanged.
func sameAccount(a, b string) bool {
	if a == "" || b == "" {
		return true
	}
	return strings.EqualFold(a, b)
}

// inbox returns the account a batch belongs to.
func (m *model) inbox(account string) *mailbox {
	if b := m.boxFor(account); b != nil {
		return b
	}
	if len(m.boxes) == 1 {
		return m.boxes[0]
	}
	return nil
}

func (m *model) apply(b batch) {
	box := m.inbox(b.account)
	if box != nil {
		box.pending[b.tab] = false
		box.errors[b.tab] = b.err
	}
	if b.err != nil {
		return
	}
	if box != nil {
		box.tokens[b.tab] = b.next
		if box.learn(b.mail) != nil {
			m.cacheError = true
		}
	}
	// Follow the newest mail at the top, otherwise keep the selected thread.
	if m.folder == 0 && m.tab == b.tab && (m.pos > 0 || m.reading || m.scroll > 0) {
		old := m.visible()
		if m.pos >= 0 && m.pos < len(old) {
			anchor, scroll := old[m.pos], m.scroll
			defer func() {
				rows := m.visible()
				for i, v := range rows {
					if sameAccount(v.Account, anchor.Account) && (anchor.ThreadID != "" && anchor.ThreadID == v.ThreadID || anchor.ID != "" && anchor.ID == v.ID) {
						m.pos, m.scroll = i, scroll
						return
					}
				}
				m.pos = min(m.pos, max(0, len(rows)-1))
			}()
		}
	}
	rows := make([]message, 0, len(m.mail)+len(b.mail))
	for _, v := range m.mail {
		if v.Tab != b.tab || !sameAccount(v.Account, b.account) {
			rows = append(rows, v)
		}
	}
	m.mail = append(rows, b.mail...)
	m.sortMail()
	if m.folder == 0 && m.tab == b.tab {
		m.scroll = 0
	}
}

// sortMail keeps tabs grouped and merges accounts newest first.
func (m *model) sortMail() {
	sort.SliceStable(m.mail, func(i, j int) bool {
		if m.mail[i].Tab != m.mail[j].Tab {
			return m.mail[i].Tab < m.mail[j].Tab
		}
		return m.mail[i].Timestamp > m.mail[j].Timestamp
	})
}
