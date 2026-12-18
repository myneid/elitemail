package main

import tea "charm.land/bubbletea/v2"

func (s *screen) threadInput(msg tea.Msg) (bool, tea.Cmd) {
	if s.search || s.selected != 0 {
		return false, nil
	}
	delta, row := 0, -1
	switch x := msg.(type) {
	case tea.KeyPressMsg:
		switch x.String() {
		case "[":
			delta = -1
		case "]":
			delta = 1
		default:
			return false, nil
		}
	case tea.MouseClickMsg:
		left, mid := s.columns(s.w)
		if x.Button != tea.MouseLeft || x.X < left+mid || x.Y < 3 {
			return false, nil
		}
		row = x.Y - 3
	default:
		return false, nil
	}
	a := s.visible()
	if s.pos >= len(a) || len(a[s.pos].Members) < 2 {
		return false, nil
	}
	v := a[s.pos]
	i := s.replyIndex(v) + delta
	if row >= 0 {
		start, n := s.strip(v, s.h)
		if row >= n {
			return false, nil
		}
		i = start + row
	}
	if i < 0 || i >= len(v.Members) {
		return true, nil
	}
	s.replyID = v.Members[i].ID
	s.scroll = 0
	s.top = 0
	if s.wanted.page != 0 {
		s.wanted.page = 0
		s.wanted.html = ""
	}
	if left, mid := s.columns(s.w); left+mid >= s.w {
		s.reading = true
	}
	return true, tea.Batch(s.prepare(), s.markRead())
}
