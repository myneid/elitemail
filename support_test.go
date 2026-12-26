package main

import (
	"net/http"
	"regexp"
)

var ansiCodes = regexp.MustCompile("\x1b\\[[0-9;]*m|\x1b\\][^\a\x1b]*(?:\a|\x1b\\\\)")

// ansiless strips styling so a test can measure printed width.
func ansiless(s string) string { return ansiCodes.ReplaceAllString(s, "") }

// use attaches a single signed-in account to a test screen.
func (s *screen) use(token, email string) *mailbox {
	b := &mailbox{email: email, g: newGmail(token), write: true}
	s.boxes = []*mailbox{b}
	labelAccounts(s.boxes)
	return b
}

// client exposes the HTTP client behind the provider interface, so tests
// can still point one account at a round-tripper.
func (b *mailbox) client() *http.Client {
	g, ok := b.g.(gmail)
	if !ok || g.client == nil {
		g = newGmail("mock")
		b.g = g
	}
	return g.client
}

// marking reports whether a mark-read is in flight for the first account.
func (s *screen) marking(id string) bool {
	return s.readingIDs[readKey(s.boxes[0].email, 0, id)]
}

// sidebarY is the screen row of a sidebar entry, so click tests survive
// changes to what the sidebar lists.
func (m model) sidebarY(kind, index int) int {
	for i, e := range m.sidebar() {
		if e.kind != kind {
			continue
		}
		if (kind == entryAccount || kind == entryFolder) && e.index != index {
			continue
		}
		return i - m.folderTop + 2
	}
	return -1
}

// mock points every attached account at one transport and allows writes.
func (s *screen) mock(rt http.RoundTripper) {
	for _, b := range s.boxes {
		b.write = true
		b.client().Transport = rt
	}
}
