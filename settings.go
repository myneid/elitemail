package main

import (
	tea "charm.land/bubbletea/v2"
	"errors"
	"fmt"
	"github.com/rivo/uniseg"
	"os"
	"sort"
	"strings"
	"unicode/utf8"
)

// The account settings modal. It is the only place accounts are added,
// renamed, re-authorised or signed out while EliteMail is running, so it
// owns every write to the account registry during a session.
const (
	panelClosed = iota
	panelList
	panelEdit
	panelAdd
	panelAuth
	panelRemove
)

const offlineNotice = "Offline demo · restart with -login to manage accounts"

// Edit fields.
const (
	fieldName = iota
	fieldSignature
	editFields
)

// Add fields.
const (
	fieldClient = iota
	fieldAccess
	addFields
)

type accountPanel struct {
	mode    int
	records []accountRecord
	pos     int
	field   int
	// values holds the text being edited: name and signature while editing,
	// the client file path while adding.
	values [2]string
	cursor int
	status string
	link   string
	// write is the access level chosen in the add form.
	write bool
	// needClient is true when the add form has to ask for a client JSON
	// file because none is remembered yet.
	needClient bool
	// client is the remembered OAuth client a new account will reuse.
	client oauthClient
	// auth is the sign-in waiting on Google, if any.
	auth   *pendingAuth
	target string
}

type panelSaved struct {
	rec accountRecord
	err error
}
type panelRemoved struct {
	email string
	err   error
}
type authReady struct {
	box *mailbox
	rec accountRecord
	err error
}

func (s *screen) panelActive() bool { return s.panel.mode != panelClosed }

// openPanel reads the registry fresh, so the modal always reflects what is
// on disk rather than what this process happened to start with.
func (s *screen) openPanel() {
	p := &s.panel
	*p = accountPanel{mode: panelList, write: true}
	records, err := loadRegistry()
	if err != nil {
		p.status = err.Error()
	}
	p.records = records
	if len(records) == 0 {
		p.status = "No saved accounts · a to add one"
		if !s.live {
			p.status = "Offline demo · start with -login to manage accounts"
		}
	}
	// Open on the account currently being viewed, when there is one.
	if b := s.one(); b != nil {
		for i, r := range records {
			if strings.EqualFold(r.Email, b.email) {
				p.pos = i
			}
		}
	}
}

func (s *screen) closePanel() {
	if s.panel.auth != nil {
		s.panel.auth.close()
	}
	s.panel = accountPanel{}
}

// report shows a message wherever the user is looking: in the modal when
// it is open, otherwise on the mail view's status line.
func (s *screen) report(text string) {
	if s.panelActive() {
		s.panel.status = text
		return
	}
	s.feedback = text
}

// settle reports the outcome of a finished account change and returns the
// open modal to its list.
func (s *screen) settle(text string) {
	s.report(text)
	if s.panelActive() {
		s.panel.mode = panelList
		s.panel.records, _ = loadRegistry()
	}
}

func (p *accountPanel) current() (accountRecord, bool) {
	if p.pos < 0 || p.pos >= len(p.records) {
		return accountRecord{}, false
	}
	return p.records[p.pos], true
}

// panelInput handles every message while the modal is open. It returns
// handled=true for anything it consumes so the mail UI underneath never
// sees stray keys.
func (s *screen) panelInput(msg tea.Msg) (bool, tea.Cmd) {
	p := &s.panel
	switch x := msg.(type) {
	case panelSaved:
		// A result can land after the modal is closed; apply the change
		// either way, but never pop the modal back open.
		if x.err != nil {
			s.report(x.err.Error())
			return true, nil
		}
		s.adoptSettings(x.rec)
		s.settle("Saved " + x.rec.Email)
		return true, s.prepare()
	case panelRemoved:
		if x.err != nil {
			s.report(x.err.Error())
			if p.mode == panelRemove {
				p.mode = panelList
			}
			return true, nil
		}
		s.dropAccount(x.email)
		s.settle("Signed out " + x.email)
		p.pos = min(p.pos, max(0, len(p.records)-1))
		return true, tea.Batch(s.prepare(), s.fetchFolder(false, false))
	case authReady:
		if p.auth != nil {
			p.auth.close()
			p.auth = nil
		}
		p.link = ""
		if x.err != nil {
			s.report(x.err.Error())
			if p.mode == panelAuth {
				p.mode = panelList
			}
			return true, nil
		}
		// The consent already happened, so keep the account even if the
		// modal was closed while Google was thinking.
		s.settle(s.attachAccount(x.box, x.rec))
		return true, tea.Batch(s.prepare(), s.sync(), s.fetchFolder(false, false))
	}
	if p.mode == panelClosed {
		return false, nil
	}
	// Swallow mouse input: the modal is keyboard driven, and a stray click
	// must not move the selection hidden behind it.
	switch msg.(type) {
	case tea.MouseClickMsg, tea.MouseWheelMsg, tea.MouseMotionMsg:
		return true, nil
	}
	if x, ok := msg.(tea.PasteMsg); ok {
		if p.mode == panelEdit || p.mode == panelAdd {
			p.insert(x.Content)
		}
		return true, nil
	}
	key, pressed := msg.(tea.KeyPressMsg)
	if !pressed {
		return false, nil
	}
	k := key.String()
	if k == "ctrl+c" {
		return true, tea.Quit
	}
	switch p.mode {
	case panelList:
		return true, s.panelListKey(k, key)
	case panelEdit:
		return true, s.panelEditKey(k, key)
	case panelAdd:
		return true, s.panelAddKey(k, key)
	case panelAuth:
		if k == "esc" {
			if p.auth != nil {
				p.auth.close()
				p.auth = nil
			}
			p.link = ""
			p.mode = panelList
			p.status = "Sign-in cancelled"
		}
		return true, nil
	case panelRemove:
		if k == "y" {
			email := p.target
			p.status = "Signing out…"
			return true, func() tea.Msg {
				ok, err := forgetAccount(email)
				if err == nil && !ok {
					err = errors.New(email + " is not signed in")
				}
				return panelRemoved{email, err}
			}
		}
		p.mode = panelList
		p.status = ""
		return true, nil
	}
	return true, nil
}

func (s *screen) panelListKey(k string, key tea.KeyPressMsg) tea.Cmd {
	p := &s.panel
	switch k {
	case "esc", "q", ",":
		s.closePanel()
		return s.prepare()
	case "up", "k":
		p.pos = max(0, p.pos-1)
		p.status = ""
	case "down", "j":
		p.pos = min(max(0, len(p.records)-1), p.pos+1)
		p.status = ""
	case "a":
		if !s.live {
			p.status = offlineNotice
			break
		}
		p.mode = panelAdd
		p.values = [2]string{"", ""}
		p.cursor = 0
		p.write = true
		p.status = ""
		// Reuse the client EliteMail is already set up with, so adding an
		// account is just a Google sign-in. Only a first run has to name a
		// client JSON file.
		p.client, p.needClient = knownClient()
		p.needClient = !p.needClient
		p.field = fieldAccess
		if p.needClient {
			p.field = fieldClient
		}
	case "enter":
		if !s.live {
			p.status = offlineNotice
			break
		}
		r, ok := p.current()
		if !ok {
			p.status = "No account selected"
			break
		}
		p.mode = panelEdit
		p.target = r.Email
		p.field = fieldName
		p.values = [2]string{r.Label, r.Signature}
		p.cursor = len(p.values[fieldName])
		p.status = ""
	case "x":
		if !s.live {
			p.status = offlineNotice
			break
		}
		r, ok := p.current()
		if !ok {
			p.status = "No account selected"
			break
		}
		if len(s.boxes) < 2 {
			p.status = "Cannot sign out the only open account · quit instead"
			break
		}
		p.mode = panelRemove
		p.target = r.Email
	}
	return nil
}

func (s *screen) panelEditKey(k string, key tea.KeyPressMsg) tea.Cmd {
	p := &s.panel
	switch k {
	case "esc":
		p.mode = panelList
		p.status = ""
		return nil
	case "tab", "shift+tab":
		step := 1
		if k == "shift+tab" {
			step = editFields - 1
		}
		p.field = (p.field + step) % editFields
		p.cursor = len(p.values[p.field])
		return nil
	case "ctrl+s":
		email, label, signature := p.target, p.values[fieldName], p.values[fieldSignature]
		p.status = "Saving…"
		return func() tea.Msg {
			rec, err := editAccount(email, func(l, sg *string) { *l, *sg = label, signature })
			return panelSaved{rec, err}
		}
	case "ctrl+u":
		// Re-run consent for this account, which is the only way to change
		// the scope Google granted it.
		r, ok := p.current()
		if !ok {
			return nil
		}
		return s.startAuthFor(r, !r.writable())
	case "enter":
		if p.field == fieldSignature {
			p.insert("\n")
		}
		return nil
	case "left":
		_, n := utf8.DecodeLastRuneInString(p.values[p.field][:p.cursor])
		p.cursor -= n
		return nil
	case "right":
		_, n := utf8.DecodeRuneInString(p.values[p.field][p.cursor:])
		p.cursor += n
		return nil
	case "home", "ctrl+a":
		p.cursor = 0
		return nil
	case "end", "ctrl+e":
		p.cursor = len(p.values[p.field])
		return nil
	case "backspace":
		if _, n := utf8.DecodeLastRuneInString(p.values[p.field][:p.cursor]); n > 0 {
			v := p.values[p.field]
			p.values[p.field] = v[:p.cursor-n] + v[p.cursor:]
			p.cursor -= n
		}
		return nil
	case "delete":
		if _, n := utf8.DecodeRuneInString(p.values[p.field][p.cursor:]); n > 0 {
			v := p.values[p.field]
			p.values[p.field] = v[:p.cursor] + v[p.cursor+n:]
		}
		return nil
	}
	if key.Text != "" {
		p.insert(key.Text)
	}
	return nil
}

func (s *screen) panelAddKey(k string, key tea.KeyPressMsg) tea.Cmd {
	p := &s.panel
	switch k {
	case "esc":
		p.mode = panelList
		p.status = ""
		return nil
	case "ctrl+o":
		// Escape hatch: sign in through a different OAuth client.
		p.needClient = true
		p.field = fieldClient
		p.cursor = len(p.values[fieldClient])
		p.status = ""
		return nil
	case "tab", "shift+tab":
		if !p.needClient {
			return nil
		}
		p.field = (p.field + 1) % addFields
		p.cursor = len(p.values[fieldClient])
		return nil
	case "left", "right", " ", "space":
		if p.field == fieldAccess {
			p.write = !p.write
			return nil
		}
		if k == "left" {
			_, n := utf8.DecodeLastRuneInString(p.values[fieldClient][:p.cursor])
			p.cursor -= n
			return nil
		}
		if k == "right" {
			_, n := utf8.DecodeRuneInString(p.values[fieldClient][p.cursor:])
			p.cursor += n
			return nil
		}
	case "enter":
		if !p.needClient {
			return s.startAuth("", p.write)
		}
		return s.startAuth(strings.TrimSpace(p.values[fieldClient]), p.write)
	case "backspace":
		if p.field == fieldClient {
			if _, n := utf8.DecodeLastRuneInString(p.values[fieldClient][:p.cursor]); n > 0 {
				v := p.values[fieldClient]
				p.values[fieldClient] = v[:p.cursor-n] + v[p.cursor:]
				p.cursor -= n
			}
		}
		return nil
	}
	if p.field == fieldClient && key.Text != "" {
		p.insert(key.Text)
	}
	return nil
}

// insert types into the field under the cursor. Newlines are only allowed
// in the signature, which is the one genuinely multi-line value.
func (p *accountPanel) insert(text string) {
	field := p.field
	if p.mode == panelAdd {
		if field != fieldClient {
			return
		}
	}
	text = strings.ReplaceAll(text, "\r\n", "\n")
	if !(p.mode == panelEdit && field == fieldSignature) {
		if strings.ContainsAny(text, "\r\n") {
			p.status = "One line only"
			return
		}
	}
	lines := strings.Split(text, "\n")
	for i, l := range lines {
		lines[i] = clean(l)
	}
	text = strings.Join(lines, "\n")
	v := &p.values[field]
	if len(*v)+len(text) > 4096 {
		p.status = "Too long"
		return
	}
	p.cursor = max(0, min(p.cursor, len(*v)))
	*v = (*v)[:p.cursor] + text + (*v)[p.cursor:]
	p.cursor += len(text)
	p.status = ""
}

// startAuth signs in with Google. An empty path reuses the remembered
// OAuth client, which is the normal case once EliteMail is set up.
func (s *screen) startAuth(path string, write bool) tea.Cmd {
	p := &s.panel
	if path != "" {
		if _, err := os.Stat(path); err != nil {
			p.status = "Cannot read " + path
			return nil
		}
	}
	client, err := addClient(path)
	if err != nil {
		p.status = err.Error()
		return nil
	}
	return s.beginAuth(client, write)
}

// startAuthFor re-authorises one saved account with its own client, not
// whichever client happens to be remembered first.
func (s *screen) startAuthFor(r accountRecord, write bool) tea.Cmd {
	client, err := resolveClient(r)
	if err != nil {
		s.panel.status = err.Error()
		return nil
	}
	return s.beginAuth(client, write)
}

// beginAuth opens the Google consent. The link is shown before waiting so
// a failed browser launch is still recoverable.
func (s *screen) beginAuth(client oauthClient, write bool) tea.Cmd {
	p := &s.panel
	// The modal can only finish a sign-in that redirects back to this
	// machine. Over SSH the loopback listener is on the wrong end of the
	// connection, so say so instead of showing a link that cannot work.
	if s.manualAuth {
		p.status = "Remote session · add accounts with -add -no-browser"
		return nil
	}
	cfg := client.config(write)
	auth, err := beginConsent(cfg, false)
	if err != nil {
		p.status = "Could not start sign-in: " + err.Error()
		return nil
	}
	p.auth, p.client, p.link = auth, client, auth.link
	p.mode = panelAuth
	p.status = ""
	openBrowser(s.ctx, auth.link)
	ctx := s.ctx
	return func() tea.Msg {
		token, err := auth.wait(ctx)
		if err != nil {
			return authReady{err: err}
		}
		box, rec, err := registerToken(ctx, cfg, client, token)
		return authReady{box, rec, err}
	}
}

// attachAccount brings a freshly signed-in account into the running app.
func (s *screen) attachAccount(box *mailbox, rec accountRecord) string {
	if box == nil {
		return "Sign-in returned no account"
	}
	box.write = s.writable
	box.applySettings(rec)
	note := ""
	if err := prepareAccount(s.ctx, box, s.noCache); err != nil {
		// A missing cache or signature is not fatal; the account still reads.
		note = " · " + err.Error()
	}
	if existing := s.boxFor(box.email); existing != nil {
		// Re-authorising replaces the login in place and keeps the mail
		// already on screen.
		existing.g = box.g
		existing.write = box.write
		existing.signature, existing.sigFailed = box.signature, box.sigFailed
		existing.aliases = box.aliases
		existing.applySettings(rec)
		if box.store != nil {
			existing.store = box.store
		}
		labelAccounts(s.boxes)
		return "Re-authorised " + box.email + " · " + rec.access() + note
	}
	s.boxes = append(s.boxes, box)
	sortBoxes(s.boxes)
	labelAccounts(s.boxes)
	return "Added " + box.email + " · " + rec.access() + note
}

// adoptSettings applies a saved record to the open mailbox, if any.
func (s *screen) adoptSettings(rec accountRecord) {
	if b := s.boxFor(rec.Email); b != nil {
		b.applySettings(rec)
		labelAccounts(s.boxes)
	}
}

// dropAccount removes a signed-out account from the running app and keeps
// the selection and loaded mail consistent.
func (s *screen) dropAccount(email string) {
	keep := s.boxes[:0]
	for _, b := range s.boxes {
		if strings.EqualFold(b.email, email) {
			if b.store != nil {
				b.store.db.Close()
			}
			continue
		}
		keep = append(keep, b)
	}
	s.boxes = keep
	labelAccounts(s.boxes)
	mail := s.mail[:0]
	for _, v := range s.mail {
		if !strings.EqualFold(v.Account, email) {
			mail = append(mail, v)
		}
	}
	s.mail = mail
	s.selectAccount(min(s.box, len(s.boxes)))
}

// sortBoxes keeps the account order stable and predictable by address,
// matching the order a fresh start would produce.
func sortBoxes(boxes []*mailbox) {
	sort.SliceStable(boxes, func(i, j int) bool {
		return strings.ToLower(boxes[i].email) < strings.ToLower(boxes[j].email)
	})
}

// panelView draws the modal: a bordered card sized to the terminal.
func (s *screen) panelView(w, h int) string {
	p := &s.panel
	inner := max(24, min(72, w-6))
	var title string
	var rows []string
	hint := ""
	switch p.mode {
	case panelList:
		title = "Accounts"
		if len(p.records) == 0 {
			rows = append(rows, "  (none signed in)")
		}
		for i, r := range p.records {
			marker := "  "
			if i == p.pos {
				marker = "▸ "
			}
			name := r.name()
			extra := r.access()
			if r.Signature != "" {
				extra += " · custom signature"
			}
			line := fmt.Sprintf("%s%s", marker, r.Email)
			if name != shortLabel(r.Email) {
				line += "  (" + name + ")"
			}
			rows = append(rows, line, "    "+extra)
		}
		hint = "↑↓ select · Enter edit · a add · x sign out · Esc close"
	case panelEdit:
		title = "Edit " + p.target
		rows = append(rows, p.fieldRow("Shown as", p.values[fieldName], p.field == fieldName, inner)...)
		rows = append(rows, "")
		rows = append(rows, p.fieldRow("Signature", p.values[fieldSignature], p.field == fieldSignature, inner)...)
		if p.values[fieldSignature] == "" {
			rows = append(rows, "  (empty · uses the signature from Gmail)")
		}
		hint = "Tab field · Ctrl+S save · Ctrl+U re-authorise · Esc back"
	case panelAdd:
		title = "Add account"
		if p.needClient {
			rows = append(rows, "  EliteMail needs a Google Desktop OAuth client", "  once. It is remembered for later accounts.", "")
			rows = append(rows, p.fieldRow("OAuth client JSON", p.values[fieldClient], p.field == fieldClient, inner)...)
		} else {
			rows = append(rows,
				"  Sign in with Google to add an account.",
				"  Using the saved OAuth client · "+p.client.short())
		}
		rows = append(rows, "")
		access := "read-only"
		if p.write {
			access = "read + write (send, archive, Trash)"
		}
		marker := "  "
		if p.field == fieldAccess {
			marker = "▸ "
		}
		rows = append(rows, marker+"Access: "+access, "    Space toggles")
		hint = "Enter sign in with Google · Ctrl+O other client · Esc back"
		if p.needClient {
			hint = "Tab field · Enter sign in with Google · Esc back"
		}
	case panelAuth:
		title = "Waiting for Google"
		rows = append(rows, "  A browser window should have opened.", "  If not, open this link:", "")
		for _, chunk := range wrapRaw(p.link, inner-4) {
			rows = append(rows, "  "+chunk)
		}
		hint = "Esc cancel"
	case panelRemove:
		title = "Sign out"
		rows = append(rows,
			"  Sign out "+p.target+"?",
			"",
			"  Its saved login is removed from this machine.",
			"  Cached mail stays until you delete it.")
		hint = "y sign out · Esc keep"
	}
	if p.status != "" {
		rows = append(rows, "", "  "+p.status)
	}
	return card(title, rows, hint, inner, h)
}

// fieldRow renders one labelled value with a cursor when focused.
func (p *accountPanel) fieldRow(label, value string, focus bool, inner int) []string {
	marker := "  "
	if focus {
		marker = "▸ "
		p.cursor = max(0, min(p.cursor, len(value)))
		value = value[:p.cursor] + "▏" + value[p.cursor:]
	}
	out := []string{marker + label + ":"}
	if value == "" {
		return append(out, "    —")
	}
	for _, line := range strings.Split(value, "\n") {
		for _, chunk := range wrapRaw(line, inner-4) {
			out = append(out, "    "+chunk)
		}
	}
	return out
}

// wrapRaw splits text into display-width chunks without losing
// characters, breaking at a space when there is a sensible one. A long
// link has none, so it still splits mid-token rather than overflowing.
func wrapRaw(s string, n int) []string {
	if n < 8 {
		n = 8
	}
	var out []string
	for uniseg.StringWidth(clean(s)) > n {
		part, rest, _ := split(s, n)
		if part == "" {
			break
		}
		if i := strings.LastIndex(part, " "); i > n/3 {
			part, rest = s[:i], s[i+1:]
		}
		out = append(out, part)
		s = rest
	}
	if s != "" || len(out) == 0 {
		out = append(out, s)
	}
	return out
}

// wrapBlock wraps every line to the card width, keeping each line's own
// indent and indenting what spills over so it reads as a continuation.
func wrapBlock(rows []string, inner int) []string {
	out := make([]string, 0, len(rows))
	for _, r := range rows {
		if uniseg.StringWidth(clean(r)) <= inner {
			out = append(out, r)
			continue
		}
		body := strings.TrimLeft(r, " ")
		indent := r[:len(r)-len(body)]
		cont := indent + "  "
		if len(cont) > inner/2 {
			cont = indent
		}
		first := true
		for _, chunk := range wrapRaw(body, inner-len(indent)) {
			if first {
				out = append(out, indent+chunk)
				first = false
				continue
			}
			out = append(out, wrapTail(cont+chunk, inner)...)
		}
	}
	return out
}

// wrapTail keeps an indented continuation inside the card.
func wrapTail(s string, inner int) []string {
	if uniseg.StringWidth(clean(s)) <= inner {
		return []string{s}
	}
	return wrapRaw(s, inner)
}

// card frames the modal contents in a rounded border.
func card(title string, rows []string, hint string, inner, h int) string {
	rows = wrapBlock(rows, inner)
	limit := max(3, h-6)
	if len(rows) > limit {
		rows = rows[:limit]
	}
	top := "╭─ " + title + " "
	if pad := inner + 1 - uniseg.StringWidth(top); pad > 0 {
		top += strings.Repeat("─", pad)
	}
	top += "╮"
	var b strings.Builder
	b.WriteString(paint(accent, top) + "\n")
	for _, r := range rows {
		style := "37"
		if strings.HasPrefix(r, "▸ ") {
			style = "1;97;44"
		}
		b.WriteString(paint(muted, "│") + cell(r, inner, style) + paint(muted, "│") + "\n")
	}
	if hint != "" {
		// The key list is the one thing that must never be cut off.
		for _, line := range wrapBlock([]string{" " + hint}, inner) {
			b.WriteString(paint(muted, "│") + cell(line, inner, accent) + paint(muted, "│") + "\n")
		}
	}
	b.WriteString(paint(accent, "╰"+strings.Repeat("─", inner)+"╯"))
	return b.String()
}
