package main

import (
	"context"
	"testing"
)

type arrivalProvider struct{ provider }

func (arrivalProvider) load(_ context.Context, account string, out chan<- batch) {
	for i := range tabs {
		b := batch{account: account, tab: i}
		if i == 0 {
			for _, id := range []string{"new", "first", "second"} {
				b.mail = append(b.mail, message{Account: account, ID: id, Inbox: true})
			}
		}
		out <- b
	}
}
func TestInboxArrivalRefresh(t *testing.T) {
	b := &mailbox{email: demoPrimary, g: arrivalProvider{}, countReady: true}
	s := &screen{ctx: t.Context()}
	s.live = true
	s.boxes = []*mailbox{b}
	s.mail = []message{{Account: b.email, ID: "first", Inbox: true}, {Account: b.email, ID: "second", Inbox: true}}
	s.pos = 1
	s.reading = true
	s.Update(primaryResult{box: b, n: 1})
	if s.updates != nil || !b.inboxDirty {
		t.Fatal("lost deferred count change")
	}
	s.reading = false
	s.Update(nil)
	if s.updates == nil {
		t.Fatal("missing refresh")
	}
	s.Update(mailCheck{account: b.email, arrived: true})
	for pass := range 2 {
		if s.updates == nil {
			t.Fatal("missing sync", pass)
		}
		for range tabs {
			s.Update(<-s.updates)
		}
	}
	if s.updates != nil || s.pos != 2 || s.visible()[0].ID != "new" || s.visible()[s.pos].ID != "second" {
		t.Fatal("bad refresh or selection", s.pos)
	}
}
