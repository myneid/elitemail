package main

import (
	tea "charm.land/bubbletea/v2"
	"context"
	"net/url"
	"strings"
)

func (g gmail) category(ctx context.Context, i int, token, account string) folderPage {
	args := url.Values{"maxResults": {threadPageSize}, "q": {"in:inbox category:" + strings.ToLower(tabs[i])}}
	if token != "" {
		args.Set("pageToken", token)
	}
	return g.threadPage(ctx, args, i, account)
}

type older struct {
	account    string
	tab        int
	generation int
	page       folderPage
}

// olderMail asks each selected account for its next inbox page.
func (s *screen) olderMail() tea.Cmd {
	i := s.tab
	generation := s.generation
	var cmds []tea.Cmd
	for _, b := range s.active() {
		if b.tokens[i] == "" || b.pending[i] {
			continue
		}
		b.pending[i] = true
		box, token := b, b.tokens[i]
		cmds = append(cmds, func() tea.Msg {
			return older{box.email, i, generation, box.g.category(s.ctx, i, token, box.email)}
		})
	}
	return tea.Batch(cmds...)
}
func (s *screen) appendOlder(x older) {
	if x.generation != s.generation {
		return
	}
	i := x.tab
	box := s.inbox(x.account)
	if box == nil {
		return
	}
	box.pending[i] = false
	box.errors[i] = x.page.err
	if x.page.err != nil {
		return
	}
	box.tokens[i] = x.page.next
	if box.learn(x.page.mail) != nil {
		s.cacheError = true
	}
	seen := map[string]bool{}
	for _, m := range s.mail {
		if m.Tab == i && sameAccount(m.Account, x.account) {
			seen[m.ID] = true
		}
	}
	for _, m := range x.page.mail {
		if !seen[m.ID] {
			s.mail = append(s.mail, m)
			seen[m.ID] = true
		}
	}
	s.sortMail()
}

const threadPageSize = "50"

func (s *screen) prefetchOlder() tea.Cmd {
	if !s.live || s.search || s.query != "" || s.selected != 0 || len(s.visible())-1-s.pos > 5 {
		return nil
	}
	if s.folder == 0 {
		if s.tabError(s.tab) != nil {
			return nil
		}
		return s.olderMail()
	}
	if s.folderErr(s.folder) != nil {
		return nil
	}
	return s.fetchFolder(false, true)
}
