package main

import (
	"errors"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestPrimaryPages(t *testing.T) {
	g := newGmail("test")
	g.client.Transport = fake(func(r *http.Request) (*http.Response, error) {
		q := r.URL.Query()
		if !strings.Contains(q.Get("fields"), "resultSizeEstimate") || r.Method != "GET" || q.Get("q") != "in:inbox category:primary is:unread" {
			t.Fatal(r.URL)
		}
		body := `{"messages":[{"id":"a"}],"nextPageToken":"next","resultSizeEstimate":55}`
		if q.Get("pageToken") == "next" {
			body = `{"messages":[{"id":"b"}]}`
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
	})
	if n, e := g.primaryUnread(t.Context()); n != 2 || e != nil {
		t.Fatal(n, e)
	}
}
func TestPrimaryTotal(t *testing.T) {
	a, b := &mailbox{}, &mailbox{}
	s := screen{}
	s.boxes = []*mailbox{a, b}
	if s.finishPrimary(primaryResult{box: a, n: 2}) != nil {
		t.Fatal("partial")
	}
	if s.finishPrimary(primaryResult{box: b, n: 3}) == nil || s.lastCount != 5 || s.publishPrimary() != nil {
		t.Fatal("combined or duplicate")
	}
	s.finishPrimary(primaryResult{box: b, err: errors.New("offline")})
	if s.finishPrimary(primaryResult{box: a}) != nil || s.lastCount != 5 {
		t.Fatal("failed account")
	}
	if s.finishPrimary(primaryResult{box: b}) == nil || s.lastCount != 0 {
		t.Fatal("clear")
	}
	if primaryPacket(false, 5) != "\033]7501;state=count:id=elitemail-primary:app=EliteMail:count=5\033\\" {
		t.Fatal("packet")
	}
}

func TestPrimaryResend(t *testing.T) {
	for _, n := range []int{0, 2} {
		b := &mailbox{}
		s := screen{}
		s.boxes = []*mailbox{b}
		result := primaryResult{box: b, n: n}
		first := s.finishPrimary(result)
		if first == nil || s.finishPrimary(result) != nil {
			t.Fatalf("expected only initial packet for %d", n)
		}
		// Simulate losing the packet while the tmux socket was missing.
		s.countSentAt = s.countSentAt.Add(-primaryResendInterval)
		if s.finishPrimary(primaryResult{box: b, err: errors.New("offline")}) != nil || s.publishPrimary() != nil {
			t.Fatal("republished incomplete count")
		}
		retry := s.finishPrimary(result)
		if retry == nil || retry() != first() || s.publishPrimary() != nil {
			t.Fatalf("expected one identical retry for %d", n)
		}
	}
}

func TestPrimaryTabUsesScopedLiveTotal(t *testing.T) {
	a, b := &mailbox{email: "a@example.org", countReady: true}, &mailbox{email: "b@example.org", countReady: true, unreadPrimary: 4}
	m := model{live: true, boxes: []*mailbox{a, b}, mail: []message{{Account: a.email, Unread: true}, {Account: b.email, Tab: 1, Unread: true}}}
	if got := m.unreadCounts(); got != [4]int{4, 1, 0, 0} {
		t.Fatal(got)
	}
	m.box = 1
	if got := m.unreadCounts()[0]; got != 0 {
		t.Fatal("stale cached count", got)
	}
	m.box = allAccounts
	b.countReady = false
	if got := m.unreadCounts()[0]; got != 1 {
		t.Fatal("expected cached fallback", got)
	}
}
