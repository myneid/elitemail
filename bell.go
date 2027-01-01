package main

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"mime"
	"net/mail"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
)

// Only the terminal decides how to deliver a notification.
func mailBell(tmux bool, preview string) string {
	return actionBell(tmux, preview, "")
}
func actionBell(tmux bool, preview, extra string) string {
	if preview == "" {
		preview = "New mail"
	}
	return osc7501(tmux, "state=done:id=elitemail:app=EliteMail:msg="+base64.StdEncoding.EncodeToString([]byte(preview))+extra) + osc7501(tmux, "state=clear:id=elitemail")
}

func osc7501(tmux bool, s string) string {
	seq := "\x1b]7501;" + s + "\x1b\\"
	if tmux {
		return "\x1bPtmux;" + strings.ReplaceAll(seq, "\x1b", "\x1b\x1b") + "\x1b\\"
	}
	return seq
}

type mailCheck struct {
	target  string
	primary *primaryResult
	account string
	preview string
	cursor  string
	arrived bool
	err     error
}
type checkDue struct{ account, cursor string }

// Begin at the current mailbox position, not the oldest cached message.
func (g gmail) changes(ctx context.Context, cursor string, previews bool) mailCheck {
	if cursor == "" {
		var profile struct{ HistoryID string }
		err := g.request(ctx, "profile?fields=historyId", &profile)
		return mailCheck{cursor: profile.HistoryID, err: err}
	}
	q := url.Values{"startHistoryId": {cursor}, "historyTypes": {"messageAdded"}, "labelId": {"INBOX"}, "fields": {"historyId,nextPageToken,history(messagesAdded(message(id,labelIds)))"}}
	arrived := false
	ambiguous := false
	var ids []string
	seen := map[string]bool{}
	for {
		var page struct {
			HistoryID, NextPageToken string
			History                  []struct {
				MessagesAdded []struct {
					Message struct {
						ID       string
						LabelIDs []string
					}
				}
			}
		}
		err := g.request(ctx, "history?"+q.Encode(), &page)
		if errors.Is(err, errExpiredHistory) {
			return g.changes(ctx, "", previews)
		}
		if err != nil || page.HistoryID == "" {
			return mailCheck{cursor: cursor, err: err}
		}
		for _, h := range page.History {
			for _, added := range h.MessagesAdded {
				labels := added.Message.LabelIDs
				if slices.Contains(labels, "INBOX") && !slices.Contains(labels, "DRAFT") && !slices.Contains(labels, "SENT") {
					arrived = true
					if !validID.MatchString(added.Message.ID) {
						ambiguous = true
					}
					if id := added.Message.ID; previews && validID.MatchString(id) && !seen[id] {
						seen[id] = true
						ids = append(ids, id)
					}
				}
			}
		}
		if page.NextPageToken == "" {
			result := mailCheck{cursor: page.HistoryID, arrived: arrived, preview: g.notificationText(ctx, ids)}
			if !ambiguous && len(ids) == 1 && result.preview != "" {
				result.target = ids[0]
			}
			return result
		}
		q.Set("pageToken", page.NextPageToken)
	}
}

var errExpiredHistory = errors.New("expired Gmail history cursor")

func (s *screen) checkMail(account, cursor string) tea.Cmd {
	box := s.inbox(account)
	if box == nil {
		return nil
	}
	previews := !s.privateAlerts
	g, ctx, email := box.g, s.ctx, box.email
	return func() tea.Msg {
		check := g.changes(ctx, cursor, previews)
		check.account = email
		return check
	}
}
func (s *screen) afterCheck(x mailCheck) tea.Cmd {
	var count tea.Cmd
	if box := s.inbox(x.account); box != nil {
		if x.err != nil {
			box.countReady = false
			x.cursor = box.cursor
		} else {
			box.cursor = x.cursor
			if x.arrived {
				box.inboxDirty = true
			}
			if x.primary != nil {
				x.primary.box = box
				count = s.finishPrimary(*x.primary)
			} else {
				count = s.countPrimary(box)
			}
		}
	}
	delay := 30 * time.Second
	if x.err != nil {
		delay = 2 * time.Minute
	}
	account, cursor := x.account, x.cursor
	next := tea.Tick(delay, func(time.Time) tea.Msg { return checkDue{account, cursor} })
	if !x.arrived || x.err != nil {
		return tea.Batch(next, count)
	}
	preview := x.preview
	// Say which mailbox rang when more than one account is signed in.
	if len(s.boxes) > 1 && preview != "" {
		preview = s.accountName(x.account) + ": " + preview
	}
	var folder tea.Cmd
	if s.folder != 0 {
		folder = s.autoRefresh()
	}
	return tea.Batch(next, count, s.arrival(x, preview), folder)
}

// Strip terminal controls, bidi overrides and line breaks before base64 encoding.
func bellField(raw string, limit int) string {
	if decoded, err := new(mime.WordDecoder).DecodeHeader(raw); err == nil {
		raw = decoded
	}
	raw = strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return ' '
		}
		return r
	}, raw)
	text := strings.Join(strings.Fields(raw), " ")
	runes := []rune(text)
	if len(runes) > limit {
		return string(runes[:limit-1]) + "…"
	}
	return text
}

func (g gmail) notificationText(parent context.Context, ids []string) string {
	if len(ids) == 0 {
		return ""
	}
	ctx, cancel := context.WithTimeout(parent, 5*time.Second)
	defer cancel()
	q := url.Values{"format": {"metadata"}, "metadataHeaders": {"From", "Subject"}, "fields": {"payload(headers(name,value))"}}
	var lines []string
	for i := len(ids) - 1; i >= max(0, len(ids)-3); i-- {
		var l letter
		if g.get(ctx, "/"+ids[i]+"?"+q.Encode(), &l) != nil {
			continue
		}
		var from, subject string
		for _, h := range l.Payload.Headers {
			switch strings.ToLower(h.Name) {
			case "from":
				from = h.Value
				if a, err := mail.ParseAddress(from); err == nil {
					from = a.Name
					if from == "" {
						from = a.Address
					}
				}
			case "subject":
				subject = h.Value
			}
		}
		from = bellField(from, 48)
		subject = bellField(subject, 108)
		if from == "" && subject == "" {
			continue
		}
		if from == "" {
			from = "Unknown sender"
		}
		if subject == "" {
			subject = "(no subject)"
		}
		lines = append(lines, from+" — "+subject)
	}
	if len(lines) == 0 {
		return ""
	}
	if extra := len(ids) - len(lines); extra > 0 {
		lines = append(lines, fmt.Sprintf("+%d more", extra))
	}
	return strings.Join(lines, "  •  ")
}

type refreshDue struct{}

func refreshTimer() tea.Cmd {
	return tea.Tick(5*time.Minute, func(time.Time) tea.Msg { return refreshDue{} })
}
func (s *screen) autoRefresh() tea.Cmd {
	if !s.live || s.draft != nil || s.search || s.query != "" || s.reading || s.pos != 0 || s.selected != 0 || s.busyAction || s.confirmID != "" {
		return nil
	}
	if s.folder != 0 {
		return s.fetchFolder(true, false)
	}
	return s.sync()
}
