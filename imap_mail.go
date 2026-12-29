package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	msgmail "github.com/emersion/go-message/mail"
	"io"
	"slices"
	"strings"
)

func noSelect(b *imap.ListData) bool { return slices.Contains(b.Attrs, imap.MailboxAttrNoSelect) }
func special(c *imapclient.Client, name string) (string, error) {
	all, err := c.List("", "*", nil).Collect()
	if err != nil {
		return "", err
	}
	attr := "\\" + name
	if name == "Spam" {
		attr = "\\Junk"
	}
	fallback := ""
	for _, b := range all {
		if noSelect(b) {
			continue
		}
		for _, a := range b.Attrs {
			if strings.EqualFold(string(a), attr) {
				return b.Mailbox, nil
			}
		}
		if strings.EqualFold(b.Mailbox, name) {
			fallback = b.Mailbox
		}
	}
	if fallback != "" {
		return fallback, nil
	}
	return "", fmt.Errorf("no IMAP %s folder", name)
}
func examine(c *imapclient.Client, box string) (*imap.SelectData, error) {
	d, err := c.Select(box, &imap.SelectOptions{ReadOnly: true}).Wait()
	if err == nil && d.UIDValidity == 0 {
		return nil, errors.New("IMAP server omitted UIDVALIDITY")
	}
	return d, err
}
func (p imapProvider) getFolder(ctx context.Context, f folderSpec, token, account string) folderPage {
	var page folderPage
	page.err = p.session(ctx, func(c *imapclient.Client) error {
		box := f.id
		var query imap.SearchCriteria
		if box == "" {
			box = "INBOX"
			switch f.name {
			case "Inbox", "Combined Inbox":
			case "Unread":
				query.NotFlag = []imap.Flag{imap.FlagSeen}
			case "Starred":
				query.Flag = []imap.Flag{imap.FlagFlagged}
			case "Sent", "Drafts", "Spam", "Trash", "All Mail":
				name := strings.TrimSuffix(f.name, " Mail")
				var err error
				box, err = special(c, name)
				if err != nil {
					return err
				}
			default:
				return fmt.Errorf("%s is not an IMAP folder", f.name)
			}
		}
		d, err := examine(c, box)
		if err != nil {
			return err
		}
		if token != "" {
			var epoch, high uint32
			if n, _ := fmt.Sscanf(token, "%d:%d", &epoch, &high); n != 2 || epoch != d.UIDValidity || high == 0 {
				return errors.New("folder changed; refresh")
			}
			var set imap.UIDSet
			set.AddRange(1, imap.UID(high))
			query.UID = []imap.UIDSet{set}
		}
		found, err := c.UIDSearch(&query, nil).Wait()
		if err != nil {
			return err
		}
		ids := found.AllUIDs()
		slices.Sort(ids)
		if len(ids) == 0 {
			return nil
		}
		if len(ids) > 25 {
			ids = ids[len(ids)-25:]
			page.next = fmt.Sprintf("%d:%d", d.UIDValidity, ids[0]-1)
		}
		section := &imap.FetchItemBodySection{Peek: true, Partial: &imap.SectionPartial{Size: 1 << 20}}
		items, err := c.Fetch(imap.UIDSetNum(ids...), &imap.FetchOptions{UID: true, Flags: true, InternalDate: true, RFC822Size: true, BodySection: []*imap.FetchItemBodySection{section}}).Collect()
		if err != nil {
			return err
		}
		for _, item := range items {
			if !slices.Contains(ids, item.UID) || len(item.BodySection) == 0 {
				continue
			}
			raw := item.BodySection[0].Bytes
			m := parseIMAP(raw, account, box, d.UIDValidity, item)
			if int64(len(raw)) < item.RFC822Size {
				m.Body += "\n[Message preview limited to 1 MiB]"
			}
			m.Trashed = f.name == "Trash"
			m.Spam = f.name == "Spam"
			m.Sent = f.name == "Sent"
			page.mail = append(page.mail, m)
		}
		slices.SortFunc(page.mail, func(a, b message) int {
			if a.Timestamp > b.Timestamp {
				return -1
			}
			if a.Timestamp < b.Timestamp {
				return 1
			}
			return 0
		})
		return nil
	})
	return page
}
func parseIMAP(raw []byte, account, box string, epoch uint32, item *imapclient.FetchMessageBuffer) message {
	id := base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf("%d:%d:%s", epoch, item.UID, box)))
	l := letter{ID: id, ThreadID: id}
	r, _ := msgmail.CreateReader(bytes.NewReader(raw))
	var plain, html string
	var files []mailFile
	if r != nil {
		defer r.Close()
		for h := r.Header.Fields(); h.Next(); {
			v, err := h.Text()
			if err != nil {
				v = h.Value()
			}
			l.Payload.Headers = append(l.Payload.Headers, struct{ Name, Value string }{h.Key(), v})
		}
		for {
			part, err := r.NextPart()
			if part == nil {
				break
			}
			if h, ok := part.Header.(*msgmail.AttachmentHeader); ok {
				name, _ := h.Filename()
				if name == "" {
					name = "Attachment"
				}
				files = append(files, mailFile{Name: name})
			}
			if h, ok := part.Header.(*msgmail.InlineHeader); ok {
				kind, _, _ := h.ContentType()
				if kind == "text/plain" && plain == "" || kind == "text/html" && html == "" {
					data, _ := io.ReadAll(io.LimitReader(part.Body, 1<<20))
					if kind == "text/plain" {
						plain = string(data)
					} else {
						html = string(data)
					}
				}
			}
			if err != nil {
				break
			}
		}
	}
	m := l.parse(0, account)
	m.Files = files
	m.HTML = html
	m.Body = plain
	if plain == "" {
		m.Body = "[No plain text part]"
	}
	m.Inbox = strings.EqualFold(box, "INBOX")
	m.Timestamp = item.InternalDate.UnixMilli()
	m.Star = slices.Contains(item.Flags, imap.FlagFlagged)
	m.Unread = !slices.Contains(item.Flags, imap.FlagSeen)
	m.Draft = slices.Contains(item.Flags, imap.FlagDraft)
	return m
}
func (p imapProvider) mutate(ctx context.Context, id string, target string) error {
	data, err := base64.RawURLEncoding.DecodeString(id)
	parts := strings.SplitN(string(data), ":", 3)
	var epoch, uid uint32
	if n, _ := fmt.Sscanf(string(data), "%d:%d:", &epoch, &uid); err != nil || n != 2 || len(parts) != 3 || parts[2] == "" || epoch == 0 || uid == 0 {
		return errors.New("invalid IMAP message ID")
	}
	return p.session(ctx, func(c *imapclient.Client) error {
		d, err := c.Select(parts[2], nil).Wait()
		if err != nil {
			return err
		}
		if d.UIDValidity != epoch || d.ReadOnly {
			return errors.New("folder changed or read-only; refresh")
		}
		set := imap.UIDSetNum(imap.UID(uid))
		if target == "" {
			return c.Store(set, &imap.StoreFlags{Op: imap.StoreFlagsAdd, Flags: []imap.Flag{imap.FlagSeen}, Silent: true}, nil).Close()
		}
		// Never let a MOVE fallback expunge other deleted messages.
		if !c.Caps().Has(imap.CapMove) {
			return errors.New("server does not support safe IMAP MOVE")
		}
		dest, err := special(c, target)
		if err != nil {
			return err
		}
		if dest == parts[2] {
			return errors.New("already in destination")
		}
		_, err = c.Move(set, dest).Wait()
		return err
	})
}
func (p imapProvider) markRead(ctx context.Context, id string) error { return p.mutate(ctx, id, "") }
func (p imapProvider) change(ctx context.Context, id string, thread, trash bool) error {
	if trash {
		return p.mutate(ctx, id, "Trash")
	}
	return p.mutate(ctx, id, "Archive")
}
