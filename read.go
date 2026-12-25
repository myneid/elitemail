package main

import (
	"fmt"
	"strings"

	tea "charm.land/bubbletea/v2"
)

type readResult struct {
	account string
	id      string
	err     error
}

// readKey scopes an in-flight mark-read to one account.
func readKey(account string, index int, id string) string {
	return fmt.Sprintf("%s\x00%d\x00%s", strings.ToLower(account), index, id)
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
	box := s.inbox(v.Account)
	if box == nil || !box.write {
		return nil
	}
	id := v.ID
	pending := readKey(box.email, 0, id)
	if !v.Unread || v.Draft || !validID.MatchString(id) || s.readingIDs[pending] {
		return nil
	}
	if s.readingIDs == nil {
		s.readingIDs = map[string]bool{}
	}
	s.readingIDs[pending] = true
	g, ctx, account := box.g, s.ctx, box.email
	return func() tea.Msg {
		return readResult{account, id, g.postAction(ctx, id, "messages", "modify", `{"removeLabelIds":["UNREAD"]}`)}
	}
}

func (s *screen) finishRead(r readResult) {
	delete(s.readingIDs, readKey(r.account, 0, r.id))
	if r.err != nil {
		if s.confirmID == "" && !s.busyAction {
			s.feedback = "Mark read failed · " + r.err.Error()
		}
		return
	}
	if box := s.inbox(r.account); box != nil {
		for tab, busy := range box.pending {
			if busy {
				s.rememberRead(box.email, tab, r.id)
			}
		}
		for idx, p := range box.pages {
			if p.busy {
				s.rememberRead(box.email, -idx, r.id)
			}
		}
	}
	var changed [4]bool
	for i := range s.mail {
		v := &s.mail[i]
		if v.ID == r.id && sameAccount(v.Account, r.account) && v.Unread {
			v.Unread = false
			changed[v.Tab] = true
		}
	}
	for _, b := range s.boxes {
		if !sameAccount(b.email, r.account) {
			continue
		}
		for _, p := range b.pages {
			for i := range p.mail {
				if p.mail[i].ID == r.id {
					p.mail[i].Unread = false
				}
			}
		}
	}
	s.saveTabs(r.account, changed)
}

// An in-flight fetch can still contain an old UNREAD label. Only overlay
// that response, so future changes from other clients remain visible.
func (s *screen) rememberRead(account string, key int, id string) {
	if s.recentReads == nil {
		s.recentReads = map[string]map[string]bool{}
	}
	k := readKey(account, key, "")
	if s.recentReads[k] == nil {
		s.recentReads[k] = map[string]bool{}
	}
	s.recentReads[k][id] = true
}
func (s *screen) reconcileReads(account string, key int, rows []message) {
	k := readKey(account, key, "")
	ids := s.recentReads[k]
	if len(ids) == 0 {
		return
	}
	for i := range rows {
		if ids[rows[i].ID] {
			rows[i].Unread = false
		}
	}
	delete(s.recentReads, k)
}
