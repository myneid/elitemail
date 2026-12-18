package main

import (
	tea "charm.land/bubbletea/v2"
	"context"
	"net/url"
	"strings"
)

func (g gmail) category(ctx context.Context, i int, token string) folderPage {
	args := url.Values{"maxResults": {threadPageSize}, "q": {"in:inbox category:" + strings.ToLower(tabs[i])}}
	if token != "" {
		args.Set("pageToken", token)
	}
	return g.threadPage(ctx, args, i)
}

type older struct {
	tab        int
	generation int
	page       folderPage
}

func (s *screen) olderMail() tea.Cmd {
	i := s.tab
	token := s.tokens[i]
	if token == "" || s.pending[i] {
		return nil
	}
	s.pending[i] = true
	generation := s.generation
	return func() tea.Msg { return older{i, generation, s.reader.category(s.ctx, i, token)} }
}
func (s *screen) appendOlder(x older) {
	if x.generation != s.generation {
		return
	}
	i := x.tab
	s.pending[i] = false
	s.errors[i] = x.page.err
	if x.page.err != nil {
		return
	}
	s.tokens[i] = x.page.next
	seen := map[string]bool{}
	for _, m := range s.mail {
		if m.Tab == i {
			seen[m.ID] = true
		}
	}
	for _, m := range x.page.mail {
		if !seen[m.ID] {
			s.mail = append(s.mail, m)
			seen[m.ID] = true
		}
	}
}

const threadPageSize = "50"

func (s *screen) prefetchOlder() tea.Cmd {
	if !s.live || s.search || s.query != "" || s.selected != 0 || len(s.visible())-1-s.pos > 5 {
		return nil
	}
	if s.folder == 0 {
		if s.errors[s.tab] != nil {
			return nil
		}
		return s.olderMail()
	}
	if s.pages[s.folder].err != nil {
		return nil
	}
	return s.fetchFolder(false, true)
}
