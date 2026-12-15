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
	"net/url"
	"strings"
	"time"
)

var tabs = []string{"Primary", "Social", "Updates", "Forums"}

type message struct {
	From, Subject, Body   string
	Tab                   int
	Unread, Star          bool
	HTML                  string
	ID                    string
	Inbox, Trashed, Draft bool
}
type part struct {
	MimeType, Filename string
	Headers            []struct{ Name, Value string }
	Body               struct{ Data string }
	Parts              []part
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
	ID       string
	Payload  part
	LabelIds []string
	Snippet  string
}

func (l letter) parse(tab int) message {
	m := message{ID: l.ID, Tab: tab, From: "Unknown", Subject: "(no subject)", Body: l.Payload.text(), HTML: l.Payload.bodyFor("text/html")}
	if m.Body == "" {
		m.Body = html.UnescapeString(l.Snippet) + "\n\n[Snippet only · no plain text part]"
	}
	for _, h := range l.Payload.Headers {
		switch strings.ToLower(h.Name) {
		case "from":
			m.From = h.Value
			if a, e := mail.ParseAddress(h.Value); e == nil && a.Name != "" {
				m.From = a.Name
			}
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
	tab  int
	mail []message
	err  error
}

func (g gmail) load(ctx context.Context, out chan<- batch) {
	for i, tab := range tabs {
		var list struct{ Messages []struct{ ID string } }
		b := batch{tab: i}
		b.err = g.get(ctx, "?maxResults=8&q="+url.QueryEscape("in:inbox category:"+strings.ToLower(tab)), &list)
		if b.err == nil {
			for _, ref := range list.Messages {
				var l letter
				if b.err = g.get(ctx, "/"+url.PathEscape(ref.ID)+"?format=full", &l); b.err != nil {
					break
				}
				b.mail = append(b.mail, l.parse(i))
			}
		}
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
