package main

import (
	"context"
	"encoding/base64"
	"errors"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
)

// Only the terminal decides how (or whether) to notify. Never pass mail
// contents or identifiers through to terminal control sequences.
func mailBell(tmux bool) string {
	wrap := func(s string) string {
		seq := "\x1b]7501;" + s + "\x1b\\"
		if tmux {
			return "\x1bPtmux;" + strings.ReplaceAll(seq, "\x1b", "\x1b\x1b") + "\x1b\\"
		}
		return seq
	}
	return wrap("state=done:id=elitemail:app=EliteMail:msg="+base64.StdEncoding.EncodeToString([]byte("New mail"))) + wrap("state=clear:id=elitemail")
}

type mailCheck struct {
	cursor  string
	arrived bool
	err     error
}
type checkDue string

// Begin at the current mailbox position, not the oldest cached message.
func (g gmail) changes(ctx context.Context, cursor string) mailCheck {
	if cursor == "" {
		var profile struct{ HistoryID string }
		err := g.request(ctx, "profile?fields=historyId", &profile)
		return mailCheck{cursor: profile.HistoryID, err: err}
	}
	q := url.Values{"startHistoryId": {cursor}, "historyTypes": {"messageAdded"}, "labelId": {"INBOX"}, "fields": {"historyId,nextPageToken,history(messagesAdded(message(labelIds)))"}}
	arrived := false
	for {
		var page struct {
			HistoryID, NextPageToken string
			History                  []struct {
				MessagesAdded []struct{ Message struct{ LabelIDs []string } }
			}
		}
		err := g.request(ctx, "history?"+q.Encode(), &page)
		if errors.Is(err, errExpiredHistory) {
			return g.changes(ctx, "")
		}
		if err != nil || page.HistoryID == "" {
			return mailCheck{cursor: cursor, err: err}
		}
		for _, h := range page.History {
			for _, added := range h.MessagesAdded {
				labels := added.Message.LabelIDs
				if slices.Contains(labels, "INBOX") && !slices.Contains(labels, "DRAFT") && !slices.Contains(labels, "SENT") {
					arrived = true
				}
			}
		}
		if page.NextPageToken == "" {
			return mailCheck{cursor: page.HistoryID, arrived: arrived}
		}
		q.Set("pageToken", page.NextPageToken)
	}
}

var errExpiredHistory = errors.New("expired Gmail history cursor")

func (s *screen) checkMail(cursor string) tea.Cmd {
	return func() tea.Msg { return s.reader.changes(s.ctx, cursor) }
}
func (s *screen) afterCheck(x mailCheck) tea.Cmd {
	delay := 30 * time.Second
	if x.err != nil {
		delay = 2 * time.Minute
	}
	next := tea.Tick(delay, func(time.Time) tea.Msg { return checkDue(x.cursor) })
	if !x.arrived || x.err != nil {
		return next
	}
	return tea.Batch(next, tea.Raw(mailBell(os.Getenv("TMUX") != "")), s.sync())
}
