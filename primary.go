package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
)

func primaryPacket(tmux bool, n int) string {
	return osc7501(tmux, fmt.Sprintf("state=count:id=elitemail-primary:app=EliteMail:count=%d", n))
}

type primaryCounter interface {
	primaryUnread(context.Context) (int, error)
}

func (g gmail) primaryUnread(ctx context.Context) (int, error) {
	q := url.Values{"q": {"in:inbox category:primary is:unread"}, "maxResults": {"500"}, "fields": {"resultSizeEstimate,nextPageToken,messages(id)"}}
	total := 0
	for {
		var page struct {
			NextPageToken string
			Messages      []struct{ ID string }
		}
		if err := g.request(ctx, "messages?"+q.Encode(), &page); err != nil {
			return 0, err
		}
		total += len(page.Messages)
		if page.NextPageToken == "" {
			return total, nil
		}
		if page.NextPageToken == q.Get("pageToken") {
			return 0, errors.New("repeated Gmail page")
		}
		q.Set("pageToken", page.NextPageToken)
	}
}

func unseen(c *imapclient.Client) (int, error) {
	d, e := c.Status("INBOX", &imap.StatusOptions{NumUnseen: true}).Wait()
	if e != nil {
		return 0, e
	}
	if d.NumUnseen == nil {
		return 0, errors.New("missing IMAP UNSEEN")
	}
	return int(*d.NumUnseen), nil
}

type primaryResult struct {
	box    *mailbox
	cursor string
	n      int
	err    error
}

// Gmail history advances on read and label changes. IMAP UIDNEXT does not.
func (s *screen) countPrimary(b *mailbox) tea.Cmd {
	p, ok := b.g.(primaryCounter)
	if !ok || b.counting {
		return nil
	}
	cursor := b.cursor
	if _, gmailAccount := p.(gmail); gmailAccount && cursor != "" && b.countReady && cursor == b.countCursor {
		return s.publishPrimary()
	}
	b.counting = true
	parent := s.ctx
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(parent, 25*time.Second)
		defer cancel()
		n, err := p.primaryUnread(ctx)
		return primaryResult{b, cursor, n, err}
	}
}

func (s *screen) finishPrimary(r primaryResult) tea.Cmd {
	r.box.counting = false
	if r.err != nil {
		r.box.countReady = false
		return nil
	}
	if r.n > r.box.unreadPrimary {
		r.box.inboxDirty = true
	}
	r.box.countCursor, r.box.unreadPrimary, r.box.countReady = r.cursor, r.n, true
	return s.publishPrimary()
}

const primaryResendInterval = time.Minute

func completePrimary(boxes []*mailbox) (int, bool) {
	total := 0
	for _, b := range boxes {
		if !b.countReady {
			return 0, false
		}
		total += b.unreadPrimary
	}
	return total, len(boxes) > 0
}

func (s *screen) publishPrimary() tea.Cmd {
	for _, b := range s.boxes {
		if b.counting {
			return nil
		}
	}
	total, ok := completePrimary(s.boxes)
	if !ok {
		return nil
	}
	// OSC has no acknowledgement. Repeat complete totals after a lost tmux write.
	now := time.Now()
	if s.lastCount == total && !s.countSentAt.IsZero() && now.Sub(s.countSentAt) < primaryResendInterval {
		return nil
	}
	s.countSentAt, s.lastCount = now, total
	return tea.Raw(primaryPacket(os.Getenv("TMUX") != "", total))
}
