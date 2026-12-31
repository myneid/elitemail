package main

import (
	"context"
	"fmt"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"unicode/utf8"
)

type threadMeta struct {
	replyHeaders
	Headers        []struct{ Name, Value string }
	ThreadID, Date string
	Timestamp      int64
	Sent, Spam     bool
	Members        []message `json:"-"`
}

func (g gmail) threadPage(ctx context.Context, args url.Values, tab int, account string) folderPage {
	var list struct {
		Threads       []struct{ ID string }
		NextPageToken string
	}
	if err := g.request(ctx, "threads?"+args.Encode(), &list); err != nil {
		return folderPage{err: err}
	}
	p := folderPage{next: list.NextPageToken}
	seen := map[string]bool{}
	for _, ref := range list.Threads {
		if !validID.MatchString(ref.ID) || seen[ref.ID] {
			continue
		}
		seen[ref.ID] = true
		var thread struct{ Messages []letter }
		if err := g.request(ctx, "threads/"+url.PathEscape(ref.ID)+"?format=full", &thread); err != nil {
			return folderPage{err: err}
		}
		for _, l := range thread.Messages {
			m := l.parse(tab, account)
			if m.Trashed && args.Get("q") != "in:trash" || m.Spam && args.Get("q") != "in:spam" {
				continue
			}
			m.ThreadID = ref.ID
			p.mail = append(p.mail, m)
		}
	}
	return p
}
func (m model) visible() []message {
	src := m.inboxMail()
	if m.live && m.folder > 0 {
		src = m.folderMail(m.folder)
	}
	var rows []message
	byID := map[string]int{}
	for _, v := range src {
		if m.folder == 0 && v.Tab != m.tab || !m.live && (m.folder == 1 && !v.Star || m.folder == 2 && !v.Unread) {
			continue
		}
		if v.ThreadID != "" {
			if i, ok := byID[v.key()]; ok {
				if rows[i].Members == nil {
					rows[i].Members = []message{rows[i]}
				}
				rows[i].Members = append(rows[i].Members, v)
				continue
			}
			byID[v.key()] = len(rows)
		}
		rows = append(rows, v)
	}
	q := strings.ToLower(m.query)
	out := rows[:0]
	for _, v := range rows {
		if len(v.Members) == 0 {
			if v.matches(q) {
				out = append(out, v)
			}
			continue
		}
		members := v.Members
		sort.SliceStable(members, func(i, j int) bool { return members[i].Timestamp < members[j].Timestamp })
		v = members[len(members)-1]
		v.Members = members
		v.Unread = false
		v.Star = false
		found := false
		for _, reply := range members {
			found = found || reply.matches(q)
			v.Unread = v.Unread || reply.Unread
			v.Star = v.Star || reply.Star
		}
		if found {
			out = append(out, v)
		}
	}
	return out
}
func (m model) replyIndex(v message) int {
	for i, r := range v.Members {
		if r.ID != "" && r.ID == m.replyID {
			return i
		}
	}
	if m.query != "" {
		for i := len(v.Members) - 1; i >= 0; i-- {
			if v.Members[i].matches(strings.ToLower(m.query)) {
				return i
			}
		}
	}
	return len(v.Members) - 1
}
func (m model) focused(v message) message {
	if i := m.replyIndex(v); i >= 0 {
		return v.Members[i]
	}
	return v
}
func (v message) participants() string {
	if len(v.Members) == 0 {
		return v.From
	}
	names := []string{}
	seen := map[string]bool{}
	for _, r := range v.Members {
		name := r.From
		if r.Sent {
			name = "me"
		}
		if seen[name] {
			continue
		}
		seen[name] = true
		if f := strings.Fields(name); len(f) > 0 {
			name = f[0]
		}
		names = append(names, name)
	}
	if len(names) > 3 {
		names = []string{names[0], "…", names[len(names)-1]}
	}
	return fmt.Sprintf("(%d) %s", len(v.Members), strings.Join(names, ", "))
}
func (v message) summary() string {
	body := v.Body
	if len(body) > 160 {
		body = body[:160]
		for !utf8.ValidString(body) && len(body) > 0 {
			body = body[:len(body)-1]
		}
	}
	return strings.Join(strings.Fields(body), " ")
}
func (m model) unreadCounts() [4]int {
	var counts [4]int
	var seen [4]map[string]bool
	for _, v := range m.inboxMail() {
		if !v.Unread || v.Tab < 0 || v.Tab >= 4 {
			continue
		}
		if v.ThreadID != "" {
			if seen[v.Tab] == nil {
				seen[v.Tab] = map[string]bool{}
			}
			if seen[v.Tab][v.key()] {
				continue
			}
			seen[v.Tab][v.key()] = true
		}
		counts[v.Tab]++
	}
	// A cached thread can include messages outside Primary. Prefer the
	// same complete message total sent to the sidebar, scoped to this view.
	if m.live {
		if n, ok := completePrimary(m.active()); ok {
			counts[0] = n
		}
	}
	return counts
}
func parseStamp(value string) int64 { n, _ := strconv.ParseInt(value, 10, 64); return n }

// A bounded strip of collapsed replies leaves space for the focused body.
func (m model) strip(v message, h int) (start, n int) {
	if len(v.Members) < 2 {
		return 0, 0
	}
	n = min(len(v.Members), min(6, max(1, (h-7)/3)))
	start = max(0, min(len(v.Members)-n, m.replyIndex(v)-n/2))
	return
}
func (m model) bodyY(h int) int {
	a := m.visible()
	if m.pos < 0 || m.pos >= len(a) {
		return 5
	}
	_, n := m.strip(a[m.pos], h)
	return 5 + n
}
func (m model) replyHeader(v message, i int) (string, string) {
	r := v.Members[i]
	marker, style := "▸", "90"
	if r.Unread {
		marker, style = "●", "1;97"
	}
	if i == m.replyIndex(v) {
		marker, style = "▾", "1;97;44"
	}
	name := r.From
	if r.Sent {
		name = "me"
		if style == "90" {
			style = "readerTag"
		}
	}
	return marker + " " + name + " · " + r.summary(), style
}
