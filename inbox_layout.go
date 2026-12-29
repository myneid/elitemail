package main

import (
	"github.com/rivo/uniseg"
	"hash/fnv"
	"net/mail"
	"strings"
	"time"
	"unicode/utf8"
)

func (v message) when() time.Time {
	if v.Timestamp > 0 {
		return time.UnixMilli(v.Timestamp)
	}
	t, _ := mail.ParseDate(v.Date)
	return t.Local()
}
func dayGroup(t, now time.Time) string {
	if t.IsZero() {
		return ""
	}
	y, m, d := now.Date()
	today := time.Date(y, m, d, 0, 0, 0, 0, now.Location())
	switch {
	case !t.Before(today):
		return "Today"
	case !t.Before(today.AddDate(0, 0, -1)):
		return "Yesterday"
	case !t.Before(today.AddDate(0, 0, -(int(today.Weekday())+6)%7)):
		return "This Week"
	default:
		return "Older"
	}
}
func (v message) shortDate() string {
	t := v.when()
	if t.IsZero() {
		return ""
	}
	if dayGroup(t, time.Now()) == "Today" {
		return t.Format("15:04")
	}
	return t.Format("02 Jan")
}
func (v message) badge() string {
	addr := v.Sender
	if a, e := mail.ParseAddress(addr); e == nil {
		addr = a.Address
	}
	if addr == "" {
		addr = v.From
	}
	hash := fnv.New32a()
	hash.Write([]byte(strings.ToLower(addr)))
	names := strings.Fields(v.From)
	initials := ""
	if len(names) > 0 {
		r, _ := utf8.DecodeRuneInString(names[0])
		initials = string(r)
		if len(names) > 1 {
			r, _ = utf8.DecodeRuneInString(names[len(names)-1])
			initials += string(r)
		}
	}
	return cell(strings.ToUpper(initials), 2, tabColors[hash.Sum32()%4]+"-on")
}
func (v message) hasFile() bool {
	if len(v.Files) > 0 {
		return true
	}
	for _, r := range v.Members {
		if len(r.Files) > 0 {
			return true
		}
	}
	return false
}

type inboxLine struct {
	index, line int
	heading     string
}

// Start at the selected message and fit whole earlier rows above it.
// Separators are not selectable and never displace the selected item.
func (m model) inboxLines(a []message, w, h int) []inboxLine {
	if len(a) == 0 || w == 0 {
		return nil
	}
	size := 2
	if !m.compact && h-4 >= 10*3 && w >= 36 {
		size = 3
	}
	now := time.Now()
	group := func(i int) string {
		if h-4 < 10*3 || i < 0 {
			return ""
		}
		return dayGroup(a[i].when(), now)
	}
	first := min(max(0, m.pos), len(a)-1)
	space := h - 4 - size
	for first > 0 {
		cost := size
		if g := group(first); g != "" && g != group(first-1) {
			cost++
		}
		if space < cost {
			break
		}
		space -= cost
		first--
	}
	var lines []inboxLine
	for i := first; i < len(a) && len(lines)+size <= h-4; i++ {
		if g := group(i); g != "" && g != group(i-1) && (i != first || space > 0) {
			if len(lines)+1+size > h-4 {
				break
			}
			lines = append(lines, inboxLine{index: -1, heading: g})
		}
		for j := 0; j < size; j++ {
			lines = append(lines, inboxLine{index: i, line: j})
		}
	}
	return lines
}
func (m model) inboxRow(v message, l inboxLine, w int) string {
	selected := l.index == m.pos
	if l.line == 0 {
		date := v.shortDate()
		tail := ""
		if date != "" && w >= 31 {
			n := uniseg.StringWidth(date) + 1
			style := "summary"
			if selected {
				style = "97;44"
			}
			tail = cell(" "+date, n, style)
			w -= n
		}
		if w >= 32 && !m.compact {
			return v.badge() + senderRow(v, w-2, selected) + tail
		}
		return senderRow(v, w, selected) + tail
	}
	style, tagStyle := "summary", "tag"
	if selected {
		style, tagStyle = "97;44", "tagOn"
	}
	if l.line == 2 {
		return cell("   "+v.summary(), w, style)
	}
	if v.Unread {
		style = "listBold"
		if selected {
			style = "1;97;44"
		}
	}
	prefix := "   "
	if v.hasFile() {
		prefix = "📎 "
	}
	return tagged(prefix+v.Subject, m.accountTag(v), w, style, tagStyle)
}
