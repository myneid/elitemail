package main

import (
	"fmt"
	"github.com/rivo/uniseg"
	"regexp"
	"strings"
	"unicode"
)

type model struct {
	tokens       [4]string
	replyID      string
	imageShowing bool
	showHeaders  bool
	writable     bool
	folderState
	mail                          []message
	tab, folder, pos, scroll      int
	hidden, reading, search, live bool
	query                         string
	cacheError, cached            bool
	pending                       [4]bool
	errors                        [4]error
}

func demo() model {
	return model{mail: []message{
		{threadMeta{}, "Maya Chen", "Postcards from the coast", "Hey,\n\nHere’s the sunset palette for the new cover. What do you think?\n\n  Clay     #E87964\n  Apricot  #FFCB86\n  Lagoon   #154A61\n\nMaya", 0, true, true, `<div style="padding:20px;background:#13304a;color:white;border-radius:14px"><b>STUDIO / 01</b><h1>Postcards from the coast</h1><div style="height:56px;background:linear-gradient(135deg,#e57766,#ffce83)"></div></div><p>Here’s the <a href="https://example.org/palette">sunset palette</a> for the new cover.</p>`, "", true, false, false},
		{threadMeta{}, "Lou Martin", "Saturday on the trail", "Meet at the north trailhead at 7? I’ll bring the coffee.", 0, true, false, "", "", true, false, false},
		{threadMeta: threadMeta{ThreadID: "review", Timestamp: 1}, ID: "review1", From: "Nina Park", Subject: "Review notes · December", Body: "Could we shorten the intro?", Inbox: true},
		{threadMeta: threadMeta{ThreadID: "review", Timestamp: 2, Sent: true}, ID: "review2", From: "Me", Subject: "Re: Review notes · December", Body: "I cut the first paragraph. Better?"},
		{threadMeta: threadMeta{ThreadID: "review", Timestamp: 3}, ID: "review3", From: "Nina Park", Subject: "Re: Review notes · December", Body: "The shorter intro works. Let’s use it.", Inbox: true},
		{threadMeta{}, "Photo Club", "Winter light", "Our next photo walk starts at the pier.", 1, true, false, "", "", true, false, false},
		{threadMeta{}, "Riders", "Weekend loop", "Sunday at 8. Meet outside the café.", 1, false, true, "", "", true, false, false},
		{threadMeta{}, "Bookshop", "Your order shipped", "Your books should arrive on Thursday.", 2, true, false, "", "", true, false, false},
		{threadMeta{}, "Calendar", "Design review", "Tomorrow at 2 pm.", 2, true, false, "", "", true, false, false},
		{threadMeta{}, "Terminal Club", "Images over SSH", "Which graphics protocol are you using?", 3, false, true, "", "", true, false, false},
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

var paint = func(style, text string) string { return text }

func cell(s string, n int, style string) string {
	if n <= 0 {
		return ""
	}
	a, _, w := split(clean(s), n)
	return paint(style, a+strings.Repeat(" ", n-w))
}

const accent = "1;96"
const active = "1;30;106"
const muted = "90"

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
		for _, p := range m.pending {
			if p {
				title = "READ ONLY   /   Syncing…"
				if m.cached {
					title += "   ·   Cached inbox"
				}
				break
			}
		}
		for _, err := range m.errors {
			if err != nil {
				title = "Refresh failed   ·   Showing available mail   ·   R retry"
				break
			}
		}
		if m.cacheError {
			title = "Cache unavailable · memory only"
		}
	}
	if m.live && m.folder == 0 && m.tokens[m.tab] != "" && !m.pending[m.tab] {
		title = "n more · 0 combined inbox · " + title
	}
	if m.live && m.folder > 0 {
		p := m.pages[m.folder]
		title = m.spec(m.folder).name + "  ·  R refresh"
		if p.busy {
			title += "  ·  Loading…"
		} else if p.err != nil {
			title += "  ·  Load failed"
		} else if p.next != "" {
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
	if m.writable && buttonStart(w) == 2 {
		out.WriteString(cell("  "+title, w, "97;44") + "\r\n")
	} else {
		out.WriteString(cell("  EliteMail", 14, active) + cell("  "+title, w-14, "97;44") + "\r\n")
	}
	counts := m.unreadCounts()
	for i, t := range tabs {
		count := counts[i]
		badge := fmt.Sprint(count)
		if m.pending[i] {
			badge = "…"
		} else if m.errors[i] != nil {
			badge = "!"
		}
		style := "36"
		if m.folder == 0 && i == m.tab {
			style = active
		}
		if w < 60 {
			t = t[:3]
		}
		out.WriteString(cell(fmt.Sprintf(" %d %s %s", i+1, t, badge), w*(i+1)/4-w*i/4, style))
	}
	start := max(0, m.pos-max(1, (h-4)/2)+1)
	for y := 0; y < h-3; y++ {
		out.WriteString("\r\n")
		if left > 0 {
			s, style := "", "37"
			if y == 0 {
				s = " FOLDERS"
				if m.labelError {
					s += " !"
				}
				style = accent
			} else if y+m.folderTop <= m.sidebarRows() {
				idx := m.sidebarIndex(y - 1 + m.folderTop)
				if idx < 0 {
					marker := "▸"
					if m.tagsOpen {
						marker = "▾"
					}
					s = fmt.Sprintf(" %s All Tags %d", marker, len(m.custom))
					style = accent
					if !m.tagsOpen && m.folder >= len(system) {
						style = "1;97;44"
					}
				} else {
					s = " " + m.spec(idx).name
					if idx >= len(system) {
						s = "  " + s
					}
					if idx == m.folder {
						style = "1;97;44"
					}
				}
			}
			out.WriteString(cell(s, left-1, style) + cell("│", 1, muted))
		}
		if mid > 0 {
			s, style := "", "37"
			i := start + (y-1)/2
			if y == 0 {
				s = fmt.Sprintf(" %s · %d", m.spec(m.folder).name, len(a))
				style = accent
			} else if i < len(a) {
				v := a[i]
				if y%2 == 1 {
					s = "   " + v.participants()
					if v.Unread {
						s = " ● " + v.participants()
						style = "1;97"
					}
					if v.Star {
						s += " ★"
					}
				} else {
					s = "   " + v.Subject
					style = muted
				}
				if i == m.pos {
					style = "97;44"
					if y%2 == 1 {
						style = "1;97;44"
					}
				}
			} else if y == 1 {
				s = " No messages"
				if m.live && m.folder > 0 {
					if m.pages[m.folder].busy {
						s = " Loading…"
					} else if m.pages[m.folder].err != nil {
						s = " Load failed · R retry"
					}
				} else if m.pending[m.tab] {
					s = " Loading…"
				} else if m.errors[m.tab] != nil {
					s = " " + m.errors[m.tab].Error()
				}
			}
			out.WriteString(cell(s, mid-1, style) + cell("│", 1, muted))
		}
		if right > 0 {
			prefix := " "
			s, style := "", "37"
			if len(a) > 0 {
				thread := a[m.pos]
				v := m.focused(thread)
				switch {
				case y > 0 && y <= strip:
					s, style = m.replyHeader(thread, first+y-1)
				case y == 0:
					s = v.Subject
					style = accent
				case y == strip+1:
					s = v.From
					if v.Date != "" {
						s += "  ·  " + v.Date
					}
					style = "1;97"
				case y == strip+2:
					if strip > 0 {
						s = "[ older   ] newer  ·  click a reply"
						style = accent
					} else {
						s = strings.Repeat("─", right-3)
						style = muted
					}
				default:
					i := m.scroll + y - 3 - strip
					if i >= 0 && i < len(lines) {
						s = lines[i]
						if continued[i] {
							prefix = "↪"
						}
					}
				}
			}
			out.WriteString(cell(prefix+s, right, style))
		}
	}
	hint := " j/k mail  Enter read  / search  0 inbox  1–4 tabs  t tags  w wide  b sidebar  f folders  q quit"
	if m.reading {
		hint = " j/k scroll  Esc back  q quit"
	} else if m.search {
		hint = " Enter apply  Esc clear"
	}
	if !m.search {
		hint = " H headers " + composeHint(m.reading) + hint
		if m.showHeaders {
			hint = " H message  j/k scroll headers  Esc back"
		}
	}
	out.WriteString("\r\n" + cell(hint, w, active))
	return out.String()
}
