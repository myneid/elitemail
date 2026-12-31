package main

import (
	"context"
	"crypto/rand"
	"net"
	"os"
	"path/filepath"
	"time"

	tea "charm.land/bubbletea/v2"
)

// A short-lived local capability, not a terminal input sequence. Neither the
// account nor the provider's message ID is supplied by the responding client.
type mailChoice struct {
	box        *mailbox
	id         string
	trash      bool
	retryUntil time.Time
}

func (s *screen) arrival(x mailCheck, preview string) tea.Cmd {
	tmux := os.Getenv("TMUX") != ""
	plain := tea.Raw(mailBell(tmux, preview))
	b := s.boxFor(x.account)
	if !s.live || !s.writable || s.privateAlerts || b == nil || !b.write || x.target == "" || x.preview == "" {
		return plain
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return plain
	}
	dir := filepath.Join(home, ".elitemail-alerts")
	if err := os.Mkdir(dir, 0700); err != nil && !os.IsExist(err) {
		return plain
	}
	info, err := os.Lstat(dir)
	if err != nil || !info.IsDir() || info.Mode().Perm()&0077 != 0 {
		return plain
	}
	key := rand.Text()
	l, err := net.ListenUnix("unix", &net.UnixAddr{Name: filepath.Join(dir, "alert-"+key), Net: "unix"})
	if err != nil {
		return plain
	}
	ctx := s.ctx
	return tea.Batch(tea.Raw(actionBell(tmux, preview, ":actions=archive,delete:reply="+key)), func() tea.Msg {
		return waitChoice(ctx, l, b, x.target)
	})
}

func waitChoice(ctx context.Context, l *net.UnixListener, b *mailbox, id string) tea.Msg {
	defer l.Close()
	stop := context.AfterFunc(ctx, func() { l.Close() })
	defer stop()
	deadline := time.Now().Add(5 * time.Minute)
	if l.SetDeadline(deadline) != nil {
		return nil
	}
	c, err := l.AcceptUnix()
	if err != nil {
		return nil
	}
	defer c.Close()
	if c.SetReadDeadline(time.Now().Add(time.Second)) != nil {
		return nil
	}
	var buf [1]byte
	if _, err := c.Read(buf[:]); err != nil || ctx.Err() != nil || time.Now().After(deadline) {
		return nil
	}
	switch buf[0] {
	case 'A', 'D':
		return mailChoice{b, id, buf[0] == 'D', time.Now().Add(15 * time.Second)}
	}
	return nil
}

func (s *screen) runChoice(c mailChoice) tea.Cmd {
	b := c.box
	if b == nil || !s.live || !s.writable || !b.write || s.boxFor(b.email) != b || c.id == "" || s.ctx.Err() != nil {
		return nil
	}
	if s.busyAction || s.confirmID != "" || s.draft != nil || s.updates != nil || s.anyBusy() {
		if time.Now().Before(c.retryUntil) {
			return tea.Tick(250*time.Millisecond, func(time.Time) tea.Msg { return c })
		}
		s.feedback = "Mail busy · notification action not applied"
		return nil
	}
	s.busyAction = true
	ctx, g, account := s.ctx, b.g, b.email
	return func() tea.Msg {
		return actionResult{account, false, c.id, c.trash, g.change(ctx, c.id, false, c.trash)}
	}
}
