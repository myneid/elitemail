package main

import "net/http"

// use attaches a single signed-in account to a test screen.
func (s *screen) use(token, email string) *mailbox {
	b := &mailbox{email: email, g: newGmail(token), write: true}
	s.boxes = []*mailbox{b}
	labelAccounts(s.boxes)
	return b
}

// marking reports whether a mark-read is in flight for the first account.
func (s *screen) marking(id string) bool {
	return s.readingIDs[readKey(s.boxes[0].email, 0, id)]
}

// mock points every attached account at one transport and allows writes.
func (s *screen) mock(rt http.RoundTripper) {
	for _, b := range s.boxes {
		b.write = true
		if b.g.client == nil {
			b.g = newGmail("mock")
		}
		b.g.client.Transport = rt
	}
}
