package main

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
		if y >= 3 && y-3+m.folderTop < m.sidebarRows() {
			idx := m.sidebarIndex(y - 3 + m.folderTop)
			if idx < 0 {
				m.toggleTags(h)
				return
			}
			m.folder = idx
			m.reset()
		}
	case x < left+mid:
		if y < 3 {
			return
		}
		i := max(0, m.pos-max(1, (h-4)/2)+1) + (y-3)/2
		if i < len(m.visible()) {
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
func (m *model) apply(b batch) {
	m.pending[b.tab] = false
	m.errors[b.tab] = b.err
	if b.err != nil {
		return
	}
	m.tokens[b.tab] = b.next
	var rows []message
	for _, v := range m.mail {
		if v.Tab < b.tab {
			rows = append(rows, v)
		}
	}
	rows = append(rows, b.mail...)
	for _, v := range m.mail {
		if v.Tab > b.tab {
			rows = append(rows, v)
		}
	}
	m.mail = rows
	if m.folder == 0 && m.tab == b.tab {
		m.scroll = 0
	}
}
