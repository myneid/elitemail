package main

import (
	"net/mail"
	"sort"
	"strings"
)

type contact struct {
	name, address string
	sent          bool
	recent        int64
}

func (b *mailbox) loadContacts() error {
	b.contacts = make(map[string]contact)
	if b.store == nil {
		return nil
	}
	rows, err := b.store.db.Query("SELECT address,name,sent,recent FROM contacts")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var c contact
		if err := rows.Scan(&c.address, &c.name, &c.sent, &c.recent); err != nil {
			return err
		}
		b.contacts[strings.ToLower(c.address)] = c
	}
	return rows.Err()
}

// Learn only direct correspondents, not everyone copied on incoming mail.
func (b *mailbox) learn(messages []message) error {
	if b.contacts == nil {
		if err := b.loadContacts(); err != nil {
			return err
		}
	}
	changed := map[string]contact{}
	for _, m := range messages {
		if m.Spam || m.Trashed || m.Draft || m.Account != "" && !sameAccount(m.Account, b.email) {
			continue
		}
		headers := []string{m.Sender}
		if m.Sent {
			headers = []string{m.To, m.Cc}
		}
		for _, h := range headers {
			list, _ := mail.ParseAddressList(h)
			for _, a := range list {
				key := strings.ToLower(a.Address)
				if sameAccount(key, b.email) || clean(a.Address) != a.Address {
					continue
				}
				old := b.contacts[key]
				c := old
				c.address = a.Address
				if a.Name != "" && (old.name == "" || m.Timestamp >= old.recent) {
					c.name = clean(a.Name)
				}
				c.recent = max(c.recent, m.Timestamp)
				c.sent = c.sent || m.Sent
				if c != old {
					changed[key] = c
					b.contacts[key] = c
				}
			}
		}
	}
	if b.store == nil || len(changed) == 0 {
		return nil
	}
	tx, err := b.store.db.Begin()
	if err != nil {
		return err
	}
	defer tx.Rollback()
	for _, c := range changed {
		if _, err = tx.Exec("INSERT OR REPLACE INTO contacts(address,name,sent,recent) VALUES(?,?,?,?)", c.address, c.name, c.sent, c.recent); err != nil {
			return err
		}
	}
	return tx.Commit()
}

type suggestions struct {
	items                []contact
	selected, start, end int
}

// Locate just the recipient under the cursor, respecting quoted commas.
func recipientSpan(value string, pos int) (int, int) {
	start, end := 0, len(value)
	quoted, escaped := false, false
	for i, r := range value {
		if escaped {
			escaped = false
			continue
		}
		if quoted && r == '\\' {
			escaped = true
			continue
		}
		if r == '"' {
			quoted = !quoted
		}
		if r == ',' && !quoted {
			if i >= pos {
				end = i
				break
			}
			start = i + 1
		}
	}
	for start < pos && value[start] == ' ' {
		start++
	}
	return start, end
}

func (s *screen) suggest() {
	d := s.draft
	d.menu = suggestions{}
	if d.field > 1 {
		return
	}
	b := s.boxFor(d.account)
	if b == nil {
		return
	}
	if b.contacts == nil {
		if err := b.loadContacts(); err != nil {
			s.cacheError = true
		}
	}
	v := d.fields[d.field]
	start, end := recipientSpan(v, d.pos)
	q := strings.ToLower(strings.TrimSpace(v[start:d.pos]))
	if _, err := mail.ParseAddress(v[start:end]); q == "" || err == nil {
		return
	}
	used := map[string]bool{}
	for _, h := range []string{v[:start], v[end:], d.fields[1-d.field]} {
		list, _ := mail.ParseAddressList(strings.Trim(h, ", "))
		for _, a := range list {
			used[strings.ToLower(a.Address)] = true
		}
	}
	var matches []contact
	for key, c := range b.contacts {
		if !used[key] && key != q && (strings.Contains(key, q) || strings.Contains(strings.ToLower(c.name), q)) {
			matches = append(matches, c)
		}
	}
	prefix := func(c contact) bool {
		return strings.HasPrefix(strings.ToLower(c.address), q) || strings.HasPrefix(strings.ToLower(c.name), q)
	}
	sort.Slice(matches, func(i, j int) bool {
		a, b := matches[i], matches[j]
		if prefix(a) != prefix(b) {
			return prefix(a)
		}
		if a.sent != b.sent {
			return a.sent
		}
		if a.recent != b.recent {
			return a.recent > b.recent
		}
		return a.address < b.address
	})
	d.menu = suggestions{items: matches[:min(5, len(matches))], start: start, end: end}
}

func (d *editor) menuKey(k string) bool {
	m := &d.menu
	n := len(m.items)
	if n == 0 {
		return false
	}
	switch k {
	case "up":
		m.selected = (m.selected + n - 1) % n
	case "down":
		m.selected = (m.selected + 1) % n
	case "enter", "tab":
		v := d.fields[d.field]
		c := m.items[m.selected]
		a := (&mail.Address{Address: c.address}).String()
		if c.name != "" {
			// Keep Unicode readable in the editor; MIME encoding happens at send time.
			name := strings.NewReplacer("\\", "\\\\", "\"", "\\\"").Replace(c.name)
			a = "\"" + name + "\" " + a
		}
		d.fields[d.field] = v[:m.start] + a + v[m.end:]
		d.pos = m.start + len(a)
		d.dirty = true
		d.menu = suggestions{}
	case "esc":
		d.menu = suggestions{}
	default:
		d.menu = suggestions{}
		return false
	}
	return true
}
