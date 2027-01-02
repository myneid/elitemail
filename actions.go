package main

import (
	tea "charm.land/bubbletea/v2"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
)

type actionState struct {
	confirmThread               bool
	confirmAccount              string
	pendingActions              map[string][]actionResult
	confirmID, feedback         string
	busyAction, deferredRefresh bool
}
type actionResult struct {
	account string
	thread  bool
	id      string
	trash   bool
	err     error
}

var validID = regexp.MustCompile("^[a-zA-Z0-9_-]+$")

func (g gmail) change(ctx context.Context, id string, thread, trash bool) error {

	op, body := "modify", `{"removeLabelIds":["INBOX"]}`
	if trash {
		op, body = "trash", ""
	}
	resource := "messages"
	if thread {
		resource = "threads"
	}
	return g.postAction(ctx, id, resource, op, body)
}

// markRead clears UNREAD on one message.
func (g gmail) markRead(ctx context.Context, id string) error {
	return g.postAction(ctx, id, "messages", "modify", `{"removeLabelIds":["UNREAD"]}`)
}

func (g gmail) postAction(ctx context.Context, id, resource, op, body string) error {
	if !validID.MatchString(id) {
		return errors.New("invalid message ID")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://gmail.googleapis.com/gmail/v1/users/me/"+resource+"/"+id+"/"+op, strings.NewReader(body))
	if err != nil {
		return errors.New("invalid request")
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if g.token != "" {
		req.Header.Set("Authorization", "Bearer "+g.token)
	}
	res, err := g.client.Do(req)
	if err != nil {
		return errors.New("connection failed; refresh to check")
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("Gmail HTTP %d · refresh to check", res.StatusCode)
	}
	var ack struct{ ID string }
	if json.NewDecoder(io.LimitReader(res.Body, 12<<20)).Decode(&ack) != nil || ack.ID != id {
		return errors.New("not confirmed · refresh to check")
	}
	return nil
}
func (m model) actionTarget(row message) (message, bool) {
	v := m.focused(row)
	if row.ThreadID == "" || m.replyID != "" && m.replyID == v.ID {
		return v, false
	}
	v.ID = row.ThreadID
	for _, part := range row.Members {
		v.Inbox = v.Inbox || part.Inbox
		v.Draft = v.Draft || part.Draft
		v.Trashed = v.Trashed || part.Trashed
	}
	return v, true
}
func (r actionResult) matches(m message) bool {
	if !sameAccount(m.Account, r.account) {
		return false
	}
	if r.thread {
		return m.ThreadID == r.id
	}
	return m.ID == r.id
}

const archiveButton = "[a Archive]"
const trashButton = "[d Trash]"

func buttonStart(w int) int {
	if w < 45 {
		return 2
	}
	return 16
}

func (s *screen) actionInput(msg tea.Msg) (bool, tea.Cmd) {
	if result, ok := msg.(actionResult); ok {
		s.busyAction = false
		if result.err != nil {
			s.feedback = result.err.Error()
		} else {
			s.applyAction(result)
		}
		return true, tea.Batch(s.prepare(), s.resumeRefresh())
	}
	if s.busyAction || s.confirmID != "" {
		switch msg.(type) {
		case tea.MouseClickMsg, tea.MouseWheelMsg:
			return true, nil
		}
	}
	if c, ok := msg.(tea.MouseClickMsg); ok && c.Button == tea.MouseLeft && c.Y == 0 && s.live && s.writable && !s.search && s.selected == 0 && s.w >= 32 && s.h >= 9 {
		off := c.X - buttonStart(s.w)
		if off >= 0 && off < len(archiveButton) {
			msg = tea.KeyPressMsg{Code: 'a', Text: "a"}
		}
		off -= len(archiveButton) + 1
		if off >= 0 && off < len(trashButton) {
			msg = tea.KeyPressMsg{Code: 'd', Text: "d"}
		}
	}
	x, ok := msg.(tea.KeyPressMsg)
	if !ok {
		return false, nil
	}
	k := x.String()
	if k == "ctrl+c" {
		return false, nil
	}
	if s.busyAction {
		return true, nil
	}
	s.feedback = ""
	trash := s.confirmID != ""
	if trash {
		id := s.confirmID
		s.confirmID = ""
		a := s.visible()
		var target message
		var whole bool
		if s.pos < len(a) {
			target, whole = s.actionTarget(a[s.pos])
		}
		if k != "y" || !strings.EqualFold(target.Account, s.confirmAccount) || target.ID != id || whole != s.confirmThread || !s.live || !s.writable {
			s.feedback = "Cancelled"
			return true, s.resumeRefresh()
		}
	} else {
		if s.search || s.selected != 0 || (k != "a" && k != "d") {
			return false, nil
		}
		if !s.live || !s.writable {
			s.feedback = "Read only · restart with -write"
			return true, nil
		}
	}
	a := s.visible()
	if s.pos >= len(a) {
		return true, nil
	}
	m, whole := s.actionTarget(a[s.pos])
	scope := "message"
	if whole {
		scope = "whole thread"
	}
	if m.ID == "" || m.Draft || m.Trashed {
		s.feedback = "Unavailable for this " + scope + " · R refresh"
		return true, nil
	}
	if k == "d" {
		s.confirmID = m.ID
		s.confirmAccount = m.Account
		s.confirmThread = whole
		s.feedback = "Trash " + scope + "? y yes · Esc cancel  " + m.Subject
		return true, nil
	}
	if !trash && !m.Inbox {
		s.feedback = "Already outside Inbox"
		return true, nil
	}
	box := s.inbox(m.Account)
	if box == nil {
		s.feedback = "Account unavailable · R refresh"
		return true, nil
	}
	if !box.write {
		s.feedback = "Read-only account · " + box.email
		return true, nil
	}
	s.busyAction = true
	s.feedback = "Waiting for Gmail…"
	g, ctx, account := box.g, s.ctx, box.email
	return true, func() tea.Msg {
		return actionResult{account, whole, m.ID, trash, g.change(ctx, m.ID, whole, trash)}
	}
}
func (s *screen) resumeRefresh() tea.Cmd {
	if !s.deferredRefresh {
		return nil
	}
	s.deferredRefresh = false
	return s.sync()
}
func (s *screen) applyAction(r actionResult) {
	s.feedback = "Archived"
	if r.trash {
		s.feedback = "Moved to Trash"
	}
	if r.thread {
		s.feedback = "Thread archived"
		if r.trash {
			s.feedback = "Thread moved to Trash"
		}
	}
	if box := s.inbox(r.account); box != nil {
		for tab, busy := range box.pending {
			if busy {
				s.rememberAction(tab, r)
			}
		}
	}
	var changed [4]bool
	s.mail, changed = r.filterInbox(s.mail)
	if r.trash {
		s.replyID = ""
	}
	s.saveTabs(r.account, changed)
	for _, b := range s.boxes {
		if !sameAccount(b.email, r.account) {
			continue
		}
		for idx, p := range b.pages {
			q := s.spec(idx).q
			if p.busy {
				s.rememberAction(-idx, r)
			}
			if r.trash && q == "in:trash" {
				if !p.busy {
					delete(b.pages, idx)
				}
				continue
			}
			p.mail = r.filterFolder(p.mail, q)
			b.pages[idx] = p
		}
	}
	s.scroll = 0
	s.pos = max(0, min(s.pos, len(s.visible())-1))
	if len(s.visible()) == 0 {
		s.reset()
	}
}
func (s *screen) actionFooter(v *tea.View) {
	if s.feedback == "" || s.w < 32 || s.h < 9 {
		return
	}
	lines := strings.Split(v.Content, "\n")
	lines[len(lines)-1] = cell(" "+s.feedback, s.w, active)
	v.Content = strings.Join(lines, "\n")
}

// saveTabs rewrites the cached tabs of one account only.
func (s *screen) saveTabs(account string, changed [4]bool) {
	box := s.inbox(account)
	if box == nil || box.store == nil {
		return
	}
	for tab, dirty := range changed {
		if !dirty {
			continue
		}
		b := batch{account: box.email, tab: tab}
		for _, m := range s.mail {
			if m.Tab == tab && sameAccount(m.Account, box.email) {
				b.mail = append(b.mail, m)
			}
		}
		if box.store.save(b) != nil {
			s.cacheError = true
		}
	}
}

func (r actionResult) filterInbox(rows []message) ([]message, [4]bool) {
	var changed [4]bool
	affected := map[string]bool{}
	for i := range rows {
		v := &rows[i]
		if r.matches(*v) {
			changed[v.Tab] = true
			v.Inbox = false
			if v.ThreadID != "" {
				affected[v.key()] = true
			}
		}
	}
	for _, v := range rows {
		if v.Inbox {
			delete(affected, v.key())
		}
	}
	keep := rows[:0]
	for _, v := range rows {
		if affected[v.key()] || r.matches(v) && (r.trash || v.ThreadID == "") {
			changed[v.Tab] = true
			continue
		}
		keep = append(keep, v)
	}
	return keep, changed
}

func (r actionResult) filterFolder(rows []message, q string) []message {
	keep := rows[:0]
	for _, m := range rows {
		if r.matches(m) {
			if r.trash || r.thread && q == "in:inbox" {
				continue
			}
			m.Inbox = false
		}
		keep = append(keep, m)
	}
	return keep
}

// Only replay confirmed actions against requests already in flight.
// Like recentReads, negative indices identify folders, not inbox tabs.
func (s *screen) rememberAction(index int, r actionResult) {
	if s.pendingActions == nil {
		s.pendingActions = make(map[string][]actionResult)
	}
	k := readKey(r.account, index, "")
	s.pendingActions[k] = append(s.pendingActions[k], r)
}

func (s *screen) reconcileInbox(account string, tab int, rows []message) []message {
	s.reconcileReads(account, tab, rows)
	k := readKey(account, tab, "")
	for _, r := range s.pendingActions[k] {
		rows, _ = r.filterInbox(rows)
	}
	delete(s.pendingActions, k)
	return rows
}
