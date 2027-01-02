package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/mail"
	"strings"
	"time"
)

var tabs = []string{"Primary", "Social", "Updates", "Forums"}

type message struct {
	threadMeta
	Files                 []mailFile
	From, Subject, Body   string
	Tab                   int
	Unread, Star          bool
	HTML                  string
	ID                    string
	Inbox, Trashed, Draft bool
	// Account is the signed-in address this message was fetched with. Every
	// reply, archive and mark-read is routed back through it.
	Account string
}

// key identifies a thread across accounts; Gmail IDs are only unique within
// one mailbox, so the account has to be part of the identity.
func (m message) key() string { return strings.ToLower(m.Account) + "\x00" + m.ThreadID }

type part struct {
	MimeType, Filename string
	Headers            []struct{ Name, Value string }
	Body               struct {
		Data         string
		AttachmentID string
		Size         int64
	}
	Parts []part
}

func (p part) text() string { return p.bodyFor("text/plain") }
func (p part) bodyFor(kind string) string {
	if p.Filename != "" {
		return ""
	}
	if p.MimeType == kind {
		b, e := base64.RawURLEncoding.DecodeString(strings.TrimRight(p.Body.Data, "="))
		if e == nil {
			return string(b)
		}
	}
	for _, child := range p.Parts {
		if s := child.bodyFor(kind); s != "" {
			return s
		}
	}
	return ""
}

type letter struct {
	ThreadID, InternalDate string
	ID                     string
	Payload                part
	LabelIds               []string
	Snippet                string
}

func (l letter) parse(tab int, account string) message {
	m := message{ID: l.ID, Tab: tab, Account: account, From: "Unknown", Subject: "(no subject)", Body: l.Payload.text(), HTML: l.Payload.bodyFor("text/html")}
	l.Payload.collectFiles(&m.Files)
	m.Headers = l.Payload.Headers
	m.ThreadID = l.ThreadID
	m.Timestamp = parseStamp(l.InternalDate)
	if m.Body == "" {
		m.Body = html.UnescapeString(l.Snippet) + "\n\n[Snippet only · no plain text part]"
	}
	for _, h := range l.Payload.Headers {
		switch strings.ToLower(h.Name) {
		case "from":
			m.Sender = h.Value
			m.From = h.Value
			if a, e := mail.ParseAddress(h.Value); e == nil && a.Name != "" {
				m.From = a.Name
			}
		case "reply-to":
			m.ReplyTo = h.Value
		case "to":
			m.To = appendHeader(m.To, h.Value)
		case "cc":
			m.Cc = appendHeader(m.Cc, h.Value)
		case "message-id":
			m.MessageID = strings.TrimSpace(h.Value)
		case "references":
			m.References = h.Value
		case "date":
			m.Date = h.Value
		case "subject":
			m.Subject = h.Value
		}
	}
	for _, s := range l.LabelIds {
		switch s {
		case "INBOX":
			m.Inbox = true
		case "TRASH":
			m.Trashed = true
		case "DRAFT":
			m.Draft = true
		case "SENT":
			m.Sent = true
		case "SPAM":
			m.Spam = true
		case "STARRED":
			m.Star = true
		case "UNREAD":
			m.Unread = true
		}
	}
	return m
}

type gmail struct {
	client *http.Client
	token  string
}

func newGmail(token string) gmail {
	return gmail{&http.Client{Timeout: 15 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, token}
}
func (g gmail) get(ctx context.Context, path string, dst any) error {
	return g.request(ctx, "messages"+path, dst)
}
func (g gmail) request(ctx context.Context, path string, dst any) error {
	req, err := http.NewRequestWithContext(ctx, "GET", "https://gmail.googleapis.com/gmail/v1/users/me/"+path, nil)
	if err != nil {
		return err
	}
	if g.token != "" {
		req.Header.Set("Authorization", "Bearer "+g.token)
	}
	r, err := g.client.Do(req)
	if err != nil {
		return errors.New("Gmail connection failed")
	}
	defer r.Body.Close()
	if r.StatusCode == 404 && strings.HasPrefix(path, "history?") {
		return errExpiredHistory
	}
	if r.StatusCode != 200 {
		return fmt.Errorf("Gmail returned HTTP %d", r.StatusCode)
	}
	return json.NewDecoder(io.LimitReader(r.Body, 12<<20)).Decode(dst)
}

type batch struct {
	account string
	next    string
	tab     int
	mail    []message
	err     error
}

func (g gmail) load(ctx context.Context, account string, out chan<- batch) {
	for i := range tabs {
		page := g.category(ctx, i, "", account)
		b := batch{account: account, tab: i, next: page.next, mail: page.mail, err: page.err}
		select {
		case out <- b:
		case <-ctx.Done():
			return
		}
		if ctx.Err() != nil {
			return
		}
	}
}
