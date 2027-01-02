package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"strings"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	msgmail "github.com/emersion/go-message/mail"
)

const maxAIFile = 1 << 20

var errMailFile = errors.New("attachment unavailable, changed or too large")

func downloadMailFile(r accountRecord, m message, index int) (object, error) {
	if os.Getenv("ELITEMAIL_AI_DOWNLOADS") != "1" {
		return nil, errors.New("online downloads disabled")
	}
	f := m.Files[index]
	if f.Size > maxAIFile {
		return nil, errMailFile
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	box, err := openAccount(ctx, r)
	if err != nil {
		return nil, errMailFile
	}
	email, err := box.g.account(ctx)
	if err != nil || !strings.EqualFold(email, r.Email) {
		return nil, errMailFile
	}
	var data []byte
	switch p := box.g.(type) {
	case gmail:
		data, err = p.aiFile(ctx, m.ID, index, f)
	case imapProvider:
		data, err = p.aiFile(ctx, m.ID, index, f)
	default:
		return nil, errMailFile
	}
	if err != nil || len(data) > maxAIFile {
		return nil, errMailFile
	}
	return object{"name": f.Name, "size": len(data), "base64": base64.StdEncoding.EncodeToString(data)}, nil
}

func (g gmail) aiFile(ctx context.Context, id string, index int, f mailFile) ([]byte, error) {
	path := "messages/" + url.PathEscape(id)
	var l letter
	if g.request(ctx, path+"?format=full", &l) != nil || l.ID != id {
		return nil, errMailFile
	}
	var files []part
	l.Payload.walkFiles(func(p part) { files = append(files, p) })
	if index >= len(files) || files[index].Filename != f.Name || files[index].Body.Size != f.Size {
		return nil, errMailFile
	}
	b := files[index].Body
	encoded := b.Data
	if b.AttachmentID != "" {
		var payload struct{ Data string }
		if g.request(ctx, path+"/attachments/"+url.PathEscape(b.AttachmentID), &payload) != nil {
			return nil, errMailFile
		}
		encoded = payload.Data
	}
	data, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(encoded, "="))
	if err != nil || int64(len(data)) != f.Size {
		return nil, errMailFile
	}
	return data, nil
}

func (p imapProvider) aiFile(ctx context.Context, id string, index int, f mailFile) ([]byte, error) {
	raw, err := base64.RawURLEncoding.DecodeString(id)
	var epoch, uid uint32
	if _, e := fmt.Sscanf(string(raw), "%d:%d:", &epoch, &uid); err != nil || e != nil || uid == 0 || !strings.EqualFold(string(raw), fmt.Sprintf("%d:%d:INBOX", epoch, uid)) {
		return nil, errMailFile
	}
	var data []byte
	err = p.session(ctx, func(c *imapclient.Client) error {
		d, e := examine(c, "INBOX")
		if e != nil || d.UIDValidity != epoch {
			return errMailFile
		}
		section := &imap.FetchItemBodySection{Peek: true, Partial: &imap.SectionPartial{Size: 4 << 20}}
		items, e := c.Fetch(imap.UIDSetNum(imap.UID(uid)), &imap.FetchOptions{UID: true, RFC822Size: true, BodySection: []*imap.FetchItemBodySection{section}}).Collect()
		if e != nil || len(items) != 1 || items[0].UID != imap.UID(uid) || len(items[0].BodySection) != 1 {
			return errMailFile
		}
		msg := items[0].BodySection[0].Bytes
		if int64(len(msg)) != items[0].RFC822Size {
			return errMailFile
		}
		data, e = extractMailFile(msg, index, f.Name)
		return e
	})
	return data, err
}

func extractMailFile(msg []byte, index int, name string) ([]byte, error) {
	r, err := msgmail.CreateReader(bytes.NewReader(msg))
	if err != nil {
		return nil, errMailFile
	}
	defer r.Close()
	for {
		item, err := r.NextPart()
		if err != nil {
			return nil, errMailFile
		}
		h, ok := item.Header.(*msgmail.AttachmentHeader)
		if !ok {
			continue
		}
		if index == 0 {
			filename, _ := h.Filename()
			if filename == "" {
				filename = "Attachment"
			}
			if filename != name {
				return nil, errMailFile
			}
			return io.ReadAll(io.LimitReader(item.Body, maxAIFile+1))
		}
		index--
	}
}
