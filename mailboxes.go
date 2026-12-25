package main

import (
	"sort"
	"strings"
)

// Account selection: box 0 shows every account merged, box N shows
// boxes[N-1] on its own.
const allAccounts = 0

func (m model) accountCount() int { return len(m.boxes) }

// active lists the accounts the current view draws from.
func (m model) active() []*mailbox {
	if m.box > 0 && m.box <= len(m.boxes) {
		return m.boxes[m.box-1 : m.box]
	}
	return m.boxes
}

// one returns the single selected account, or nil while merged.
func (m model) one() *mailbox {
	if m.box > 0 && m.box <= len(m.boxes) {
		return m.boxes[m.box-1]
	}
	return nil
}

func (m model) merged() bool { return m.box == allAccounts && len(m.boxes) > 1 }

func (m model) boxFor(email string) *mailbox {
	for _, b := range m.boxes {
		if strings.EqualFold(b.email, email) {
			return b
		}
	}
	return nil
}

// accountName is what the list and reader show for a message.
func (m model) accountName(email string) string {
	if b := m.boxFor(email); b != nil {
		return b.label
	}
	return shortLabel(email)
}

func (m model) accountTitle() string {
	switch {
	case len(m.boxes) == 0:
		return ""
	case m.box > 0:
		return m.boxes[m.box-1].email
	case len(m.boxes) == 1:
		return m.boxes[0].email
	}
	return "All accounts"
}

func (m *model) selectAccount(i int) {
	if i < 0 || i > len(m.boxes) {
		return
	}
	m.box = i
	m.reset()
	m.folderTop = 0
}

// cycleAccount steps through All accounts and each account in turn.
func (m *model) cycleAccount() {
	if len(m.boxes) < 2 {
		return
	}
	m.selectAccount((m.box + 1) % (len(m.boxes) + 1))
}

func (m model) tabPending(i int) bool {
	for _, b := range m.active() {
		if b.pending[i] {
			return true
		}
	}
	return false
}

func (m model) tabError(i int) error {
	for _, b := range m.active() {
		if b.errors[i] != nil {
			return b.errors[i]
		}
	}
	return nil
}

func (m model) anyPending() bool {
	for i := range tabs {
		if m.tabPending(i) {
			return true
		}
	}
	return false
}

func (m model) anyError() bool {
	for i := range tabs {
		if m.tabError(i) != nil {
			return true
		}
	}
	return false
}

// moreInbox reports whether any selected account has another inbox page.
func (m model) moreInbox(tab int) bool {
	for _, b := range m.active() {
		if b.tokens[tab] != "" {
			return true
		}
	}
	return false
}

func (m model) folderBusy(i int) bool {
	for _, b := range m.active() {
		if b.page(i).busy {
			return true
		}
	}
	return false
}

func (m model) folderErr(i int) error {
	for _, b := range m.active() {
		if p := b.page(i); p.err != nil {
			return p.err
		}
	}
	return nil
}

func (m model) folderNext(i int) bool {
	for _, b := range m.active() {
		if b.page(i).next != "" {
			return true
		}
	}
	return false
}

// folderMail merges one folder across the selected accounts.
func (m model) folderMail(i int) []message {
	boxes := m.active()
	if len(boxes) == 1 {
		return boxes[0].page(i).mail
	}
	var out []message
	for _, b := range boxes {
		out = append(out, b.page(i).mail...)
	}
	return out
}

// inboxMail returns cached inbox mail limited to the selected accounts.
func (m model) inboxMail() []message {
	if m.box == allAccounts {
		return m.mail
	}
	b := m.one()
	if b == nil {
		return nil
	}
	out := make([]message, 0, len(m.mail))
	for _, v := range m.mail {
		if strings.EqualFold(v.Account, b.email) {
			out = append(out, v)
		}
	}
	return out
}

func (m model) anyBusy() bool {
	if m.anyPending() {
		return true
	}
	for _, b := range m.boxes {
		for _, p := range b.pages {
			if p.busy {
				return true
			}
		}
	}
	return false
}

// customLabels unions the user labels of the selected accounts by name, so
// a shared label such as Receipts appears once in the sidebar.
func (m model) customLabels() []folderSpec {
	boxes := m.active()
	if len(boxes) == 1 {
		return boxes[0].custom
	}
	seen := map[string]bool{}
	var out []folderSpec
	for _, b := range boxes {
		for _, l := range b.custom {
			key := strings.ToLower(l.name)
			if seen[key] {
				continue
			}
			seen[key] = true
			// Merged labels resolve per account by name at fetch time.
			out = append(out, folderSpec{name: l.name})
		}
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].name) < strings.ToLower(out[j].name) })
	return out
}

func (m model) labelFailed() bool {
	for _, b := range m.active() {
		if b.labelError {
			return true
		}
	}
	return false
}

// labelID finds this account's own ID for a label named by the merged view.
func (b *mailbox) labelID(name string) string {
	for _, l := range b.custom {
		if strings.EqualFold(l.name, name) {
			return l.id
		}
	}
	return ""
}

// resolve adapts a sidebar folder to one account. Merged custom labels carry
// no ID, so look it up here; an account without that label is skipped.
func (b *mailbox) resolve(i int, f folderSpec) (folderSpec, bool) {
	if i < len(system) || f.id != "" {
		return f, true
	}
	id := b.labelID(f.name)
	if id == "" {
		return f, false
	}
	f.id = id
	return f, true
}
