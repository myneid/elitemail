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
	confirmID, feedback         string
	busyAction, deferredRefresh bool
}
type actionResult struct {
	id    string
	trash bool
	err   error
}

var validID = regexp.MustCompile("^[a-zA-Z0-9_-]+$")

func (g gmail) change(ctx context.Context, id string, trash bool) error {
	if !validID.MatchString(id) {
		return errors.New("invalid message ID")
	}
	op, body := "modify", `{"removeLabelIds":["INBOX"]}`
	if trash {
		op, body = "trash", ""
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://gmail.googleapis.com/gmail/v1/users/me/messages/"+id+"/"+op, strings.NewReader(body))
	if err != nil {
		return errors.New("invalid request")
	}
	if !trash {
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
	if json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&ack) != nil || ack.ID != id {
		return errors.New("not confirmed · refresh to check")
	}
	return nil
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
		if k != "y" || s.pos >= len(a) || s.focused(a[s.pos]).ID != id {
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
		if s.updates != nil {
			s.feedback = "Syncing · try again when finished"
			return true, nil
		}
		for _, p := range s.pages {
			if p.busy {
				s.feedback = "Loading mail · try again"
				return true, nil
			}
		}
	}
	a := s.visible()
	if s.pos >= len(a) {
		return true, nil
	}
	m := s.focused(a[s.pos])
	if m.ID == "" || m.Draft || m.Trashed {
		s.feedback = "Unavailable for this message · r refresh"
		return true, nil
	}
	if k == "d" {
		s.confirmID = m.ID
		s.feedback = "Trash? y yes · Esc cancel  " + m.From + " · " + m.Subject
		return true, nil
	}
	if !trash && !m.Inbox {
		s.feedback = "Already outside Inbox"
		return true, nil
	}
	s.busyAction = true
	s.feedback = "Waiting for Gmail…"
	return true, func() tea.Msg { return actionResult{m.ID, trash, s.reader.change(s.ctx, m.ID, trash)} }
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
	var changed [4]bool
	affected := map[string]bool{}
	for i := range s.mail {
		v := &s.mail[i]
		if v.ID == r.id {
			changed[v.Tab] = true
			v.Inbox = false
			if v.ThreadID != "" {
				affected[v.ThreadID] = true
			}
		}
	}
	for _, v := range s.mail {
		if v.Inbox {
			delete(affected, v.ThreadID)
		}
	}
	keep := s.mail[:0]
	for _, v := range s.mail {
		if affected[v.ThreadID] || v.ID == r.id && (r.trash || v.ThreadID == "") {
			changed[v.Tab] = true
			continue
		}
		keep = append(keep, v)
	}
	s.mail = keep
	if r.trash {
		s.replyID = ""
	}
	for tab, dirty := range changed {
		if dirty && s.store != nil {
			b := batch{tab: tab}
			for _, m := range s.mail {
				if m.Tab == tab {
					b.mail = append(b.mail, m)
				}
			}
			if s.store.save(b) != nil {
				s.cacheError = true
			}
		}
	}
	for idx, p := range s.pages {
		if r.trash && s.spec(idx).q == "in:trash" {
			delete(s.pages, idx)
			continue
		}
		rows := p.mail[:0]
		for _, m := range p.mail {
			if m.ID == r.id {
				if r.trash {
					continue
				}
				m.Inbox = false
			}
			rows = append(rows, m)
		}
		p.mail = rows
		s.pages[idx] = p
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
