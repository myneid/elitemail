package main

import (
	tea "charm.land/bubbletea/v2"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"
)

func appendHeader(a, b string) string {
	if a == "" {
		return b
	}
	if b == "" {
		return a
	}
	return a + ", " + b
}

func composeHint(reading bool) string {
	return " r reply all  R refresh  c compose ·"
}

type editor struct {
	menu      suggestions
	alternate *[2]string
	all       bool
	// account selects the sending client and signature. A verified reply
	// alias overrides only the visible and encoded From address.
	account                               string
	alias                                 string
	fixedFrom                             bool
	footer                                string
	images                                [][]byte
	token                                 string
	deadline                              time.Time
	title, thread, parent, refs, original string
	fields                                [4]string
	field, pos, scroll                    int
	status                                string
	discard, sending, dirty               bool
	review                                *outgoing
}
type sentResult struct{ err error }

// composeAccount picks the From address for new mail: the selected account,
// or the first one while every account is merged.
func (s *screen) composeAccount() *mailbox {
	if b := s.one(); b != nil {
		return b
	}
	if len(s.boxes) > 0 {
		return s.boxes[0]
	}
	return nil
}

func (s *screen) composeInput(msg tea.Msg) (bool, tea.Cmd) {
	d := s.draft
	key, pressed := msg.(tea.KeyPressMsg)
	if d == nil {
		if !pressed || s.busyAction || s.confirmID != "" || s.search || s.selected != 0 {
			return false, nil
		}
		k := key.String()
		if key.Text == "A" || key.Text == "r" {
			k = key.Text
		}
		if k != "c" && k != "r" && k != "A" && !(s.reading && k == "enter") {
			return false, nil
		}
		s.feedback = ""
		if k == "c" {
			box := s.composeAccount()
			if box == nil {
				s.feedback = "No account available"
				return true, nil
			}
			s.draft = &editor{title: "Compose", account: box.email}
			s.signDraft()
			return true, nil
		}
		a := s.visible()
		if s.pos >= len(a) {
			s.feedback = "Select a message first"
			return true, nil
		}
		source := s.focused(a[s.pos])
		// A reply always leaves from the account that received it.
		box := s.inbox(source.Account)
		if box == nil || box.email == "" {
			s.feedback = "Account unavailable · restart to reply"
			return true, nil
		}
		var err error
		s.draft, err = replyDraft(source, box.email, true, box.aliases...)
		if err == nil {
			single, e := replyDraft(source, box.email, false, box.aliases...)
			if e == nil && single.fields[0] != "" {
				s.draft.all = true
				s.draft.alternate = &[2]string{single.fields[0], single.fields[1]}
			}
		}
		if err != nil {
			s.feedback = err.Error()
		} else {
			s.signDraft()
		}
		return true, nil
	}
	switch x := msg.(type) {
	case sentResult:
		if x.err != nil {
			d.sending = false
			d.status = x.err.Error()
			return true, nil
		}
		s.draft = nil
		s.feedback = "Sent"
		if b := s.boxFor(d.account); b != nil {
			sent := message{threadMeta: threadMeta{Sent: true, Timestamp: time.Now().UnixMilli(), replyHeaders: replyHeaders{To: d.fields[0], Cc: d.fields[1]}}}
			if b.learn([]message{sent}) != nil {
				s.cacheError = true
			}
		}
		return true, s.prepare()
	case tea.MouseClickMsg, tea.MouseWheelMsg:
		return true, nil
	case tea.PasteMsg:
		if !d.sending && !d.discard && d.review == nil {
			if strings.HasPrefix(x.Content, "BWOffer:") {
				if d.token != "" && x.Content == "BWOffer:"+d.token && time.Now().Before(d.deadline) {
					d.deadline = time.Now().Add(30 * time.Second)
					return true, imageCommand("BWAccept=" + d.token)
				}
				return true, nil
			}
			if strings.HasPrefix(x.Content, "BWImage:") {
				d.receiveImage(x.Content)
			} else {
				d.insert(x.Content)
				s.suggest()
			}
		}
		return true, nil
	}
	if !pressed {
		return false, nil
	}
	if d.sending {
		return true, nil
	}
	k := key.String()
	if d.discard {
		if k == "y" {
			s.draft = nil
			return true, s.prepare()
		}
		d.discard = false
		return true, nil
	}
	if d.review != nil {
		if k == "esc" {
			d.review = nil
			d.scroll = 0
			return true, nil
		}
		if k == "up" || k == "k" {
			d.scroll = max(0, d.scroll-1)
		}
		if k == "down" || k == "j" {
			d.scroll++
		}
		if k == "y" && s.live && s.writable {
			box := s.inbox(d.account)
			if box == nil || !box.write {
				d.review = nil
				d.status = "Read only · this account cannot send"
				return true, nil
			}
			out := *d.review
			d.review = nil
			d.sending = true
			g, ctx := box.g, s.ctx
			return true, func() tea.Msg { return sentResult{g.send(ctx, out)} }
		}
		return true, nil
	}
	d.status = ""
	if d.menuKey(k) {
		return true, nil
	}
	field := &d.fields[d.field]
	before := *field
	switch k {
	case "ctrl+f":
		// Replies stay on their own account; only new mail can switch From.
		if d.fixedFrom {
			d.status = "Replies keep the receiving account"
			break
		}
		if len(s.boxes) < 2 {
			break
		}
		next := 0
		for i, b := range s.boxes {
			if sameAccount(b.email, d.account) {
				next = (i + 1) % len(s.boxes)
			}
		}
		d.account = s.boxes[next].email
		s.signDraft()
	case "ctrl+r":
		if d.alternate != nil {
			d.fields[0], d.alternate[0] = d.alternate[0], d.fields[0]
			d.fields[1], d.alternate[1] = d.alternate[1], d.fields[1]
			d.all = !d.all
			d.title = "Reply"
			if d.all {
				d.title = "Reply All"
			}
			if d.field < 2 {
				d.pos = len(d.fields[d.field])
			}
		}
	case "ctrl+o":
		return true, d.requestImage()
	case "ctrl+y":
		if n := len(d.images); n > 0 {
			d.images[n-1] = nil
			d.images = d.images[:n-1]
			d.status = "Removed last image"
		}
	case "ctrl+c", "esc":
		if !d.dirty {
			s.draft = nil
			return true, s.prepare()
		}
		d.discard = true
	case "ctrl+s":
		if !s.live || !s.writable {
			d.status = "Read only · restart with -write to send"
			break
		}
		out, err := d.encode(d.fromAddress())
		if err != nil {
			d.status = err.Error()
			break
		}
		d.review = &out
		d.scroll = 0
	case "tab", "shift+tab", "enter":
		if k == "enter" && d.field == 3 {
			d.insert("\n")
			break
		}
		step := 1
		if k == "shift+tab" {
			step = 3
		}
		d.field = (d.field + step) % 4
		d.pos = len(d.fields[d.field])
		if d.field == 3 && strings.HasSuffix(d.fields[3], d.footer) {
			d.pos -= len(d.footer)
		}
	case "up", "down":
		start := strings.LastIndex((*field)[:d.pos], "\n") + 1
		column := utf8.RuneCountInString((*field)[start:d.pos])
		if k == "up" {
			if start == 0 {
				d.pos = 0
				break
			}
			start = strings.LastIndex((*field)[:start-1], "\n") + 1
		} else {
			end := strings.Index((*field)[d.pos:], "\n")
			if end < 0 {
				d.pos = len(*field)
				break
			}
			start = d.pos + end + 1
		}
		d.pos = start
		for column > 0 && d.pos < len(*field) && (*field)[d.pos] != '\n' {
			_, n := utf8.DecodeRuneInString((*field)[d.pos:])
			d.pos += n
			column--
		}
	case "home", "ctrl+a":
		d.pos = strings.LastIndex((*field)[:d.pos], "\n") + 1
	case "end", "ctrl+e":
		n := strings.Index((*field)[d.pos:], "\n")
		if n < 0 {
			d.pos = len(*field)
		} else {
			d.pos += n
		}
	case "left", "backspace":
		_, n := utf8.DecodeLastRuneInString((*field)[:d.pos])
		if k == "backspace" && n > 0 {
			*field = (*field)[:d.pos-n] + (*field)[d.pos:]
			d.dirty = true
		}
		d.pos -= n
	case "right", "delete":
		_, n := utf8.DecodeRuneInString((*field)[d.pos:])
		if k == "delete" {
			*field = (*field)[:d.pos] + (*field)[d.pos+n:]
			d.dirty = true
		} else {
			d.pos += n
		}
	default:
		if key.Text != "" {
			d.insert(key.Text)
		}
	}
	if before != *field || k == "ctrl+f" {
		s.suggest()
	}
	return true, nil
}

func (d *editor) insert(text string) {
	text = strings.ReplaceAll(text, "\r\n", "\n")
	if d.field != 3 && strings.ContainsAny(text, "\r\n") {
		d.status = "Headers must be one line"
		return
	}
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		lines[i] = clean(line)
	}
	text = strings.Join(lines, "\n")
	p := &d.fields[d.field]
	*p = (*p)[:d.pos] + text + (*p)[d.pos:]
	d.pos += len(text)
	d.dirty = true
}

func (d *editor) view(w, h int, write bool) string {
	if w < 32 || h < 6 {
		return cell("Resize to 32×6", w, active)
	}
	account := "From " + d.fromAddress()
	if !d.fixedFrom {
		account = "Ctrl+F from " + d.account
	}
	title := " " + d.title + " · " + account
	hint := " Ctrl+O image  Tab fields  Ctrl+S review  Esc cancel"
	if !write {
		hint = " Local only · Tab fields  Esc cancel · -write to send"
	}
	if d.alternate != nil {
		toggle := "Ctrl+R reply only"
		if !d.all {
			toggle = "Ctrl+R reply all"
		}
		title = " " + d.title + " · " + toggle + " · " + account
	}
	if d.status != "" {
		hint = " " + d.status
	}
	switch {
	case d.discard:
		hint = " Discard draft? y yes · Esc back"
	case d.review != nil:
		title = " Review · From " + d.fromAddress()
		hint = " Send? y yes · Esc edit · ↑↓ scroll"
	case d.sending:
		hint = " Sending…"
	}
	if len(d.images) > 0 {
		title = fmt.Sprintf(" %d PNG · ", len(d.images)) + title
	}
	rows := []string{}
	cursor := 0
	for i, prefix := range []string{"To: ", "Cc: ", "Subject: ", ""} {
		value := d.fields[i]
		if d.review != nil {
			if i == 0 {
				value = d.review.to
			}
			if i == 1 {
				value = d.review.cc
			}
		}
		style := "37"
		if i == d.field && d.review == nil && !d.sending {
			style = accent
			value = value[:d.pos] + "▏" + value[d.pos:]
		}
		if i == 3 {
			rows = append(rows, cell(strings.Repeat("─", w), w, muted))
		}
		for _, line := range strings.Split(prefix+value, "\n") {
			for {
				part, rest, _ := split(line, w-2)
				if strings.Contains(part, "▏") && i == d.field {
					cursor = len(rows)
				}
				rows = append(rows, cell(" "+part, w, style))
				if rest == "" || rest == line {
					break
				}
				line = rest
			}
		}
	}
	size := h - 2
	if n := len(d.menu.items); n > 0 {
		hint = " ↑↓ pick  Tab/Enter use  Esc hide"
		count := min(n, size-1)
		first := max(0, d.menu.selected-count+1)
		menu := make([]string, 0, count)
		for i := first; i < first+count; i++ {
			c := d.menu.items[i]
			label := c.address
			if c.name != "" {
				label += " · " + c.name
			}
			style := muted
			if i == d.menu.selected {
				style = active
			}
			menu = append(menu, cell("  "+label, w, style))
		}
		rows = append(rows[:cursor+1], append(menu, rows[cursor+1:]...)...)
		cursor += count
	}
	start := max(0, cursor-size+1)
	if d.review != nil {
		d.scroll = min(d.scroll, max(0, len(rows)-size))
		start = d.scroll
	}
	result := []string{cell(title, w, active)}
	result = append(result, rows[start:min(len(rows), start+size)]...)
	for len(result) < h-1 {
		result = append(result, cell("", w, "37"))
	}
	footer := cell(hint, w, "bar")
	if d.discard {
		footer = cell(hint, w, "warning")
	} else if d.review != nil {
		footer = cell(hint, w, active)
	}
	return strings.Join(append(result, footer), "\n")
}
