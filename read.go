package main

import tea "charm.land/bubbletea/v2"

type readResult struct {
	id  string
	err error
}

func (s *screen) markRead() tea.Cmd {
	if !s.live || !s.writable || s.search || s.selected != 0 || s.draft != nil {
		return nil
	}
	rows := s.visible()
	if s.pos < 0 || s.pos >= len(rows) {
		return nil
	}
	v := s.focused(rows[s.pos])
	id := v.ID
	if !v.Unread || v.Draft || !validID.MatchString(id) || s.readingIDs[id] {
		return nil
	}
	if s.readingIDs == nil {
		s.readingIDs = map[string]bool{}
	}
	s.readingIDs[id] = true
	g, ctx := s.reader, s.ctx
	return func() tea.Msg {
		return readResult{id, g.postAction(ctx, id, "messages", "modify", `{"removeLabelIds":["UNREAD"]}`)}
	}
}

func (s *screen) finishRead(r readResult) {
	delete(s.readingIDs, r.id)
	if r.err != nil {
		if s.confirmID == "" && !s.busyAction {
			s.feedback = "Mark read failed · " + r.err.Error()
		}
		return
	}
	for tab, busy := range s.pending {
		if busy {
			s.rememberRead(tab, r.id)
		}
	}
	for idx, p := range s.pages {
		if p.busy {
			s.rememberRead(-idx, r.id)
		}
	}
	var changed [4]bool
	for i := range s.mail {
		v := &s.mail[i]
		if v.ID == r.id && v.Unread {
			v.Unread = false
			changed[v.Tab] = true
		}
	}
	for _, p := range s.pages {
		for i := range p.mail {
			if p.mail[i].ID == r.id {
				p.mail[i].Unread = false
			}
		}
	}
	s.saveTabs(changed)
}

// An in-flight fetch can still contain an old UNREAD label. Only overlay
// that response, so future changes from other clients remain visible.
func (s *screen) rememberRead(key int, id string) {
	if s.recentReads == nil {
		s.recentReads = map[int]map[string]bool{}
	}
	if s.recentReads[key] == nil {
		s.recentReads[key] = map[string]bool{}
	}
	s.recentReads[key][id] = true
}
func (s *screen) reconcileReads(key int, rows []message) {
	ids := s.recentReads[key]
	if len(ids) == 0 {
		return
	}
	for i := range rows {
		if ids[rows[i].ID] {
			rows[i].Unread = false
		}
	}
	delete(s.recentReads, key)
}
