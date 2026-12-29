package main

import (
	"fmt"
	"github.com/rivo/uniseg"
	"regexp"
	"strings"
	"time"
	"unicode"
)

type model struct {
	compact, foldQuotes bool
	replyID             string
	imageShowing        bool
	showHeaders         bool
	writable            bool
	folderState
	boxes                         []*mailbox
	box                           int
	mail                          []message
	tab, folder, pos, scroll      int
	hidden, reading, search, live bool
	query                         string
	cacheError, cached            bool
	// settingsRequested is set by a sidebar click and cleared by the screen
	// when it opens the account settings modal.
	settingsRequested bool
}

// The offline demo ships two accounts so merged and single views can be
// tried without signing in.
const demoPrimary = "you@example.com"
const demoWork = "work@example.com"

func demo() model {
	const mine, work = demoPrimary, demoWork
	now := time.Now()
	boxes := []*mailbox{{email: mine}, {email: work}}
	labelAccounts(boxes)
	return model{boxes: boxes, mail: []message{
		{threadMeta: threadMeta{Timestamp: now.UnixMilli(), replyHeaders: replyHeaders{To: mine}}, Files: []mailFile{{"palette.png", 187432}}, From: "Maya Chen", Subject: "Postcards from the coast", Body: "Hey,\n\nHere’s the sunset palette for the new cover. What do you think?\n\n  Clay     #E87964\n  Apricot  #FFCB86\n  Lagoon   #154A61\n\nMaya", Tab: 0, Unread: true, Star: true, Inbox: true, Account: mine,
			HTML: `<div style="padding:20px;background:#13304a;color:white;border-radius:14px"><b>STUDIO / 01</b><h1>Postcards from the coast</h1><div style="height:56px;background:linear-gradient(135deg,#e57766,#ffce83)"></div></div><p>Here’s the <a href="https://example.org/palette">sunset palette</a> for the new cover.</p>`},
		{threadMeta: threadMeta{Timestamp: now.AddDate(0, 0, -1).UnixMilli()}, From: "Lou Martin", Subject: "Saturday on the trail", Body: "Meet at the north trailhead at 7? I’ll bring the coffee.", Tab: 0, Unread: true, Inbox: true, Account: mine},
		{threadMeta: threadMeta{ThreadID: "review", Timestamp: 1}, ID: "review1", From: "Nina Park", Subject: "Review notes · December", Body: "Could we shorten the intro?", Inbox: true, Account: work},
		{threadMeta: threadMeta{ThreadID: "review", Timestamp: 2, Sent: true}, ID: "review2", From: "Me", Subject: "Re: Review notes · December", Body: "I cut the first paragraph. Better?", Account: work},
		{threadMeta: threadMeta{ThreadID: "review", Timestamp: 3}, ID: "review3", From: "Nina Park", Subject: "Re: Review notes · December", Body: "The shorter intro works. Let’s use it.", Inbox: true, Account: work},
		{From: "Photo Club", Subject: "Winter light", Body: "Our next photo walk starts at the pier.", Tab: 1, Unread: true, Inbox: true, Account: mine},
		{From: "Riders", Subject: "Weekend loop", Body: "Sunday at 8. Meet outside the café.", Tab: 1, Star: true, Inbox: true, Account: work},
		{From: "Bookshop", Subject: "Your order shipped", Body: "Your books should arrive on Thursday.", Tab: 2, Unread: true, Inbox: true, Account: work},
		{From: "Calendar", Subject: "Design review", Body: "Tomorrow at 2 pm.", Tab: 2, Unread: true, Inbox: true, Account: mine},
		{From: "Terminal Club", Subject: "Images over SSH", Body: "Which graphics protocol are you using?", Tab: 3, Star: true, Inbox: true, Account: work},
	}}
}
func (m *model) reset() { m.replyID = ""; m.pos = 0; m.scroll = 0; m.reading = false; m.wide = false }
func (m *model) key(k rune) bool {
	if k == 3 {
		return true
	}
	if m.search {
		switch k {
		case 27:
			m.query = ""
			m.search = false
		case 10, 13:
			m.search = false
		case 8, 127:
			r := []rune(m.query)
			if len(r) > 0 {
				m.query = string(r[:len(r)-1])
			}
		default:
			if unicode.IsPrint(k) && len(m.query) < 128 {
				m.query += string(k)
			}
		}
		m.reset()
		return false
	}
	switch k {
	case 'q':
		return true
	case '1', '2', '3', '4':
		m.tab = int(k - '1')
		m.folder = 0
		m.reset()
	case 9:
		m.tab = (m.tab + 1) % 4
		m.folder = 0
		m.reset()
	case '/':
		m.search = true
		m.query = ""
		m.reset()
	case 'D':
		m.compact = !m.compact
	case 'Z':
		m.foldQuotes = !m.foldQuotes
		m.scroll = 0
	case 'b':
		m.hidden = !m.hidden
	case 'f':
		m.folder++
		if m.folder >= m.folderCount() {
			m.folder = 0
		}
		m.reset()
	case 27:
		if m.reading {
			m.reading = false
			m.wide = false
			m.scroll = 0
		} else {
			m.query = ""
			m.reset()
		}
	case 10, 13:
		m.reading = len(m.visible()) > 0
	case 'j', 'k':
		delta := 1
		if k == 'k' {
			delta = -1
		}
		if m.reading {
			m.scroll = max(0, m.scroll+delta)
		} else {
			m.replyID = ""
			m.pos = max(0, min(len(m.visible())-1, m.pos+delta))
			m.scroll = 0
		}
	}
	return false
}
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if !unicode.IsPrint(r) {
			return ' '
		}
		return r
	}, s)
}

var bodyURL = regexp.MustCompile(`(https?://|ftp://|mailto:|www[.])[^[:space:]<>"]*`)

func split(s string, n int) (string, string, int) {
	g := uniseg.NewGraphemes(s)
	w, i := 0, 0
	for g.Next() {
		if w+g.Width() > n {
			break
		}
		w += g.Width()
		_, i = g.Positions()
	}
	return s[:i], s[i:], w
}

func cell(s string, n int, style string) string {
	if n <= 0 {
		return ""
	}
	a, _, w := split(clean(s), n)
	return paint(style, a+strings.Repeat(" ", n-w))
}

// tagged fills exactly n columns with text plus a right-aligned account tag.
func tagged(s, tag string, n int, style, tagStyle string) string {
	if tag == "" {
		return cell(s, n, style)
	}
	w := uniseg.StringWidth(clean(tag)) + 1
	if n < w+12 {
		return cell(s, n, style)
	}
	return cell(s, n-w, style) + cell(" "+tag, w, tagStyle)
}

const accent = "1;96"
const active = "1;30;106"
const muted = "90"

// accountTag labels a row only when the view mixes accounts.
func (m model) accountTag(v message) string {
	if !m.merged() || v.Account == "" {
		return ""
	}
	return m.accountName(v.Account)
}

func (m *model) view(w, h int) string {
	if w < 32 || h < 9 {
		return cell("Resize to 32×9", w, "33")
	}
	a := m.visible()
	m.pos = max(0, min(m.pos, len(a)-1))
	left, mid := m.columns(w)
	right := w - left - mid
	var lines []string
	continued := make(map[int]bool)
	first, strip := 0, 0
	if len(a) > 0 {
		first, strip = m.strip(a[m.pos], h)
	}
	if right > 0 && len(a) > 0 && !m.imageShowing {
		v := m.focused(a[m.pos])
		body := v.Body
		if m.foldQuotes {
			body = foldHistory(body)
		}
		if m.showHeaders {
			var headers strings.Builder
			for _, h := range v.Headers {
				fmt.Fprintf(&headers, "%s: %s\n", clean(h.Name), clean(h.Value))
			}
			body = headers.String()
			if body == "" {
				body = "Headers unavailable · R to refresh"
			}
		}
		for _, p := range strings.Split(body, "\n") {
			p = clean(p)
			if p == "" {
				lines = append(lines, "")
			}
			links := bodyURL.FindAllStringIndex(p, -1)
			consumed := 0
			for p != "" {
				s, rest, _ := split(p, right-3)
				consumed += len(s)
				for len(links) > 0 && links[0][1] <= consumed {
					links = links[1:]
				}
				if len(links) > 0 && links[0][0] < consumed {
					s += "↩"
					continued[len(lines)+1] = true
				}
				lines = append(lines, s)
				p = rest
				if len(lines) >= 4000 {
					break
				}
			}
			if len(lines) >= 4000 {
				break
			}
		}
	}
	m.scroll = min(m.scroll, max(0, len(lines)-(h-6-strip)))
	title := "DEMO   /   Offline sample inbox"
	if m.live {
		title = "READ ONLY   /   Loaded counts   ·   R refresh"
		if m.anyPending() {
			title = "READ ONLY   /   Syncing…"
			if m.cached {
				title += "   ·   Cached inbox"
			}
		}
		if m.anyError() {
			title = "Refresh failed   ·   Showing available mail   ·   R retry"
		}
		if m.cacheError {
			title = "Cache unavailable · memory only"
		}
	}
	if m.live && m.folder == 0 && m.moreInbox(m.tab) && !m.tabPending(m.tab) {
		title = "n more · 0 combined inbox · " + title
	}
	if m.live && m.folder > 0 {
		title = m.spec(m.folder).name + "  ·  R refresh"
		if m.folderBusy(m.folder) {
			title += "  ·  Loading…"
		} else if m.folderErr(m.folder) != nil {
			title += "  ·  Load failed"
		} else if m.folderNext(m.folder) {
			title += "  ·  n more"
		}
	}
	if m.search || m.query != "" {
		title = "/ " + m.query
		if m.search {
			title += "▏"
		}
	}
	if m.writable {
		scope := "Message"
		if m.pos < len(a) {
			if _, whole := m.actionTarget(a[m.pos]); whole {
				scope = "Thread"
			}
		}
		title = archiveButton + " " + trashButton + " " + scope + " / " + strings.TrimPrefix(title, "READ ONLY   /   ")
	}
	var out strings.Builder
	// The title tag is the only account hint when the sidebar is hidden, but
	// it must never crowd out the action buttons on a narrow terminal.
	header := m.accountTitle()
	if len(m.boxes) < 2 || w < 60 {
		header = ""
	}
	if m.search {
		out.WriteString(queryBar("/ "+m.query+"▏", w) + "\r\n")
	} else if m.writable && buttonStart(w) == 2 {
		out.WriteString(tagged("  "+title, header, w, "bar", "scope") + "\r\n")
	} else {
		out.WriteString(cell(" ◆ EliteMail", 14, "brand") + tagged("  "+title, header, w-14, "bar", "scope") + "\r\n")
	}
	counts := m.unreadCounts()
	for i, t := range tabs {
		count := counts[i]
		badge := fmt.Sprint(count)
		if m.tabPending(i) {
			badge = "…"
		} else if m.tabError(i) != nil {
			badge = "!"
		}
		style := tabColors[i]
		if m.folder == 0 && i == m.tab {
			style += "-on"
		}
		if w < 60 {
			t = t[:3]
		}
		out.WriteString(cell(fmt.Sprintf(" %d %s %s", i+1, t, badge), w*(i+1)/4-w*i/4, style))
	}
	rows := m.sidebar()
	layout := m.inboxLines(a, mid, h)
	for y := 0; y < h-3; y++ {
		out.WriteString("\r\n")
		if left > 0 {
			s, style := "", "side"
			if i := y + m.folderTop; i >= 0 && i < len(rows) {
				s = " " + rows[i].label
				style = m.entryStyle(rows[i])
			}
			out.WriteString(cell(s, left-1, style) + cell("│", 1, "rule"))
		}
		if mid > 0 {
			s, style := "", "list"
			var row string
			if y == 0 {
				s = fmt.Sprintf(" %s · %d", m.spec(m.folder).name, len(a))
				style = "listHead"
			} else if y <= len(layout) {
				l := layout[y-1]
				if l.index < 0 {
					s = " ─ " + l.heading
					style = "listHead"
				} else {
					row = m.inboxRow(a[l.index], l, mid-1)
				}
			} else if y == 1 {
				s = " No messages"
				if m.live && m.folder > 0 {
					if m.folderBusy(m.folder) {
						s = " Loading…"
					} else if m.folderErr(m.folder) != nil {
						s = " Load failed · R retry"
					}
				} else if m.tabPending(m.tab) {
					s = " Loading…"
				} else if err := m.tabError(m.tab); err != nil {
					s = " " + err.Error()
				}
			}
			if row == "" {
				row = cell(s, mid-1, style)
			}
			out.WriteString(row + cell("│", 1, "rule"))
		}
		if right > 0 {
			prefix := " "
			s, style, tag := "", "37", ""
			if len(a) > 0 {
				thread := a[m.pos]
				v := m.focused(thread)
				switch {
				case y > 0 && y <= strip:
					s, style = m.replyHeader(thread, first+y-1)
					tag = thread.Members[first+y-1].shortDate()
				case y == 0:
					s = "Subject  " + v.Subject
					if strip > 0 {
						s = fmt.Sprintf("%d/%d  %s", m.replyIndex(thread)+1, len(thread.Members), v.Subject)
						if right >= 70 {
							s += " · " + thread.participants()
						}
					}
					style = "subject"
					if len(m.boxes) > 1 && v.Account != "" {
						tag = m.accountName(v.Account)
					}
				case y == strip+1:
					s = "From     " + v.From
					tag = v.Date
					if right < 54 {
						tag = v.shortDate()
					}
					style = "sender"
				case y == strip+2:
					s = "To       " + v.To
					if v.To == "" {
						s = strings.Repeat("─", right-3)
						if strip > 0 {
							s = "[ older   ] newer  ·  click a reply"
						}
					}
					if label := v.fileLabel(); label != "" {
						if v.To == "" || right < 55 {
							s = label
						} else {
							s += "  " + label
						}
					}
					style = muted
				default:
					i := m.scroll + y - 3 - strip
					if i >= 0 && i < len(lines) {
						s = lines[i]
						if strings.HasPrefix(strings.TrimSpace(s), ">") {
							style = "quote"
						} else if continued[i] || bodyURL.MatchString(s) {
							style = "link"
						}
						if continued[i] {
							prefix = "↪"
						}
					}
				}
			}
			out.WriteString(tagged(prefix+s, tag, right, style, "readerTag"))
		}
	}
	hint := " j/k mail  Enter read  / search  D density  0 inbox  1–4 tabs  t tags  w wide  b sidebar  f folders  q quit"
	if m.reading {
		hint = " j/k scroll  Z quotes  [/] replies  Esc back  q quit"
	} else if m.search {
		hint = " Enter apply  Esc clear"
	}
	if !m.search {
		hint = " H headers " + composeHint(m.reading) + " " + hint
		if m.showHeaders {
			hint = " H message  j/k scroll headers  Esc back"
		}
	}
	if len(m.boxes) > 1 && !m.search && !m.showHeaders {
		hint = " m accounts " + hint
	}
	if m.live && !m.search && !m.showHeaders {
		hint = " , settings " + hint
	}
	status := ""
	if m.live && w >= 80 {
		status = "Loaded"
		if m.anyPending() {
			status = "Syncing…"
		} else if m.anyError() {
			status = "Sync failed"
		} else if m.cached {
			status = "Cached"
		}
		status = " " + status + " "
	}
	n := uniseg.StringWidth(status)
	out.WriteString("\r\n" + shortcutBar(hint, w-n) + cell(status, n, "scope"))
	return out.String()
}
