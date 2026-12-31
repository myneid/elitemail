package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/mail"
	"regexp"
	"strings"
)

type replyHeaders struct{ Sender, ReplyTo, To, Cc, MessageID, References string }

func addresses(value string, seen map[string]bool) (string, error) {
	list, err := addressParts(value, seen)
	return strings.Join(list, ", "), err
}

func addressParts(value string, seen map[string]bool) ([]string, error) {
	if strings.TrimSpace(value) == "" {
		return nil, nil
	}
	if strings.ContainsAny(value, "\r\n\x00") {
		return nil, errors.New("invalid address")
	}
	list, err := mail.ParseAddressList(value)
	if err != nil {
		return nil, errors.New("invalid address")
	}
	var out []string
	for _, a := range list {
		key := strings.ToLower(a.Address)
		if !seen[key] {
			out = append(out, a.String())
			seen[key] = true
		}
	}
	return out, nil
}

func (d *editor) fromAddress() string {
	if d.alias != "" {
		return d.alias
	}
	return d.account
}

// Only identities approved by the receiving provider may be used as From.
func replyAlias(m message, me string, aliases []string) string {
	for _, header := range []string{m.To, m.Cc} {
		list, _ := mail.ParseAddressList(header)
		for _, addr := range list {
			if strings.EqualFold(addr.Address, me) {
				return ""
			}
			for _, alias := range aliases {
				if strings.EqualFold(addr.Address, alias) {
					return alias
				}
			}
		}
	}
	return ""
}
func replyDraft(m message, me string, all bool, aliases ...string) (*editor, error) {
	if m.Draft || m.Sender == "" {
		return nil, errors.New("Reply unavailable · refresh mail first")
	}
	target := m.ReplyTo
	if target == "" {
		target = m.Sender
	}
	seen := map[string]bool{strings.ToLower(me): true}
	for _, alias := range aliases {
		seen[strings.ToLower(alias)] = true
	}
	to, err := addresses(target, seen)
	if err != nil {
		return nil, err
	}
	var cc string
	if all || to == "" {
		extra, e := addresses(m.To, seen)
		if e != nil {
			return nil, e
		}
		if to == "" {
			to = extra
		} else if extra != "" {
			cc = extra
		}
	}
	if all {
		extra, e := addresses(m.Cc, seen)
		if e != nil {
			return nil, e
		}
		cc = appendHeader(cc, extra)
	}
	if to == "" {
		to, cc = cc, ""
	}
	subject := clean(m.Subject)
	if subject == "(no subject)" {
		subject = ""
	}
	if !strings.HasPrefix(strings.ToLower(subject), "re:") {
		subject = "Re: " + subject
	}
	title := "Reply"
	if all {
		title = "Reply All"
	}
	return &editor{title: title, account: me, alias: replyAlias(m, me, aliases), fixedFrom: true, fields: [4]string{to, cc, subject, ""}, field: 3, thread: m.ThreadID, parent: m.MessageID, refs: m.References, original: subject}, nil
}

var messageIDPattern = regexp.MustCompile(`^<[^<>\s\x00-\x1f\x7f]+>$`)

type outgoing struct {
	to, cc string
	Raw    string `json:"raw"`
	Thread string `json:"threadId,omitempty"`
}

func (d editor) encode(me string) (outgoing, error) {
	seen := map[string]bool{}
	to, err := addressParts(d.fields[0], seen)
	if err != nil || len(to) == 0 {
		return outgoing{}, errors.New("Check To address")
	}
	cc, err := addressParts(d.fields[1], seen)
	if err != nil {
		return outgoing{}, errors.New("Check Cc address")
	}
	from, err := addresses(me, map[string]bool{})
	if err != nil || from == "" {
		return outgoing{}, errors.New("Missing account · restart")
	}
	subject := d.fields[2]
	if clean(subject) != subject || len(subject) > 800 {
		return outgoing{}, errors.New("Check subject")
	}
	if len(d.images) == 0 && strings.TrimSpace(strings.TrimSuffix(d.fields[3], d.footer)) == "" {
		return outgoing{}, errors.New("Empty message")
	}
	var buf bytes.Buffer
	fmt.Fprintf(&buf, "From: %s\r\nTo: %s\r\n", from, strings.Join(to, ",\r\n "))
	if len(cc) != 0 {
		fmt.Fprintf(&buf, "Cc: %s\r\n", strings.Join(cc, ",\r\n "))
	}
	fmt.Fprintf(&buf, "Subject: %s\r\n", mime.QEncoding.Encode("utf-8", subject))
	out := outgoing{to: strings.Join(to, ", "), cc: strings.Join(cc, ", ")}
	if subject == d.original && d.thread != "" && validID.MatchString(d.thread) && messageIDPattern.MatchString(d.parent) {
		out.Thread = d.thread
		fmt.Fprintf(&buf, "In-Reply-To: %s\r\nReferences:", d.parent)
		for _, id := range strings.Fields(d.refs) {
			if messageIDPattern.MatchString(id) && id != d.parent {
				fmt.Fprintf(&buf, "\r\n %s", id)
			}
		}
		fmt.Fprintf(&buf, "\r\n %s\r\n", d.parent)
	}
	buf.WriteString("MIME-Version: 1.0\r\n")
	boundary := ""
	if len(d.images) > 0 {
		boundary = multipart.NewWriter(&buf).Boundary()
		fmt.Fprintf(&buf, "Content-Type: multipart/mixed; boundary=%q\r\n\r\n--%s\r\n", boundary, boundary)
	}
	writePart := func(headers string, data []byte) {
		buf.WriteString(headers + "\r\nContent-Transfer-Encoding: base64\r\n\r\n")
		for len(data) > 0 {
			n := min(57, len(data))
			buf.WriteString(base64.StdEncoding.EncodeToString(data[:n]) + "\r\n")
			data = data[n:]
		}
	}
	writePart("Content-Type: text/plain; charset=UTF-8", []byte(strings.ReplaceAll(d.fields[3], "\n", "\r\n")))
	for i, image := range d.images {
		fmt.Fprintf(&buf, "--%s\r\n", boundary)
		writePart(fmt.Sprintf("Content-Type: image/png\r\nContent-Disposition: attachment; filename=\"image-%d.png\"", i+1), image)
	}
	if boundary != "" {
		fmt.Fprintf(&buf, "--%s--\r\n", boundary)
	}
	out.Raw = base64.RawURLEncoding.EncodeToString(buf.Bytes())
	return out, nil
}

func (g gmail) send(ctx context.Context, out outgoing) error {
	body, err := json.Marshal(out)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, "https://gmail.googleapis.com/gmail/v1/users/me/messages/send", bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Content-Type", "application/json")
	if g.token != "" {
		req.Header.Set("Authorization", "Bearer "+g.token)
	}
	unknown := errors.New("Delivery uncertain · check Sent before retrying")
	res, err := g.client.Do(req)
	if err != nil {
		return unknown
	}
	defer res.Body.Close()
	if res.StatusCode >= 400 && res.StatusCode < 500 {
		return fmt.Errorf("Gmail HTTP %d · draft retained", res.StatusCode)
	}
	var ack struct{ ID string }
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&ack) != nil || ack.ID == "" {
		return unknown
	}
	return nil
}
