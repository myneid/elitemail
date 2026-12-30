package main

import (
	"bufio"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"fmt"
	"net"
	"net/http/httptest"
	"net/textproto"
	"strings"
	"testing"
	"time"

	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapserver"
	"github.com/emersion/go-imap/v2/imapserver/imapmemserver"
)

func testMailTLS(t *testing.T) (imapProvider, net.Listener, *tls.Config) {
	t.Helper()
	server := httptest.NewTLSServer(nil)
	defer server.Close()
	roots := x509.NewCertPool()
	roots.AddCert(server.Certificate())
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	p := imapProvider{mailCreds: imapCreds("me@example.org"), roots: roots}
	for _, s := range []*serverCreds{&p.IMAP, &p.SMTP} {
		s.Host = "127.0.0.1"
		s.Port = ln.Addr().(*net.TCPAddr).Port
	}
	return p, ln, &tls.Config{Certificates: server.TLS.Certificates}
}

func TestIMAPLocalTLS(t *testing.T) {
	p, ln, cfg := testMailTLS(t)
	mem := imapmemserver.New()
	u := imapmemserver.NewUser(p.Email, p.IMAP.Pass)
	mem.AddUser(u)
	for _, box := range []string{"INBOX", "Archive", "Trash"} {
		if err := u.Create(box, nil); err != nil {
			t.Fatal(err)
		}
	}
	srv := imapserver.New(&imapserver.Options{Caps: imap.CapSet{imap.CapIMAP4rev1: {}, imap.CapMove: {}}, NewSession: func(*imapserver.Conn) (imapserver.Session, *imapserver.GreetingData, error) {
		return mem.NewSession(), nil, nil
	}})
	go srv.Serve(tls.NewListener(ln, cfg))
	defer srv.Close()
	ctx := t.Context()
	before := p.changes(ctx, "", false)
	if before.err != nil || before.arrived {
		t.Fatal(before)
	}
	for i := 0; i < 26; i++ {
		raw := fmt.Sprintf("From: Alice <alice@example.org>\r\nTo: me@example.org\r\nSubject: hello %d\r\nMessage-ID: <%d@example.org>\r\nContent-Type: text/plain\r\n\r\nbody", i, i)
		if _, err := u.Append("INBOX", strings.NewReader(raw), &imap.AppendOptions{Time: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	if after := p.changes(ctx, before.cursor, false); !after.arrived || after.primary == nil || after.primary.err != nil || after.primary.n != 26 {
		t.Fatal(after)
	}
	page := p.category(ctx, 0, "", p.Email)
	if page.err != nil || len(page.mail) != 25 || page.next == "" {
		t.Fatal(page.err, len(page.mail), page.next)
	}
	m := page.mail[0]
	if !m.Inbox || !m.Unread || m.From != "Alice" || m.Body != "body" || m.Tab != 0 {
		t.Fatal(m)
	}
	if next := p.category(ctx, 0, page.next, p.Email); next.err != nil || len(next.mail) != 1 || next.mail[0].Subject != "hello 0" {
		t.Fatal(next)
	}
	stale := base64.RawURLEncoding.EncodeToString([]byte("999:1:INBOX"))
	if err := p.markRead(ctx, stale); err == nil || !strings.Contains(err.Error(), "folder changed") {
		t.Fatal("stale ID not rejected", err)
	}
	if err := p.markRead(ctx, m.ID); err != nil {
		t.Fatal(err)
	}
	unread := p.getFolder(ctx, system[2], "", p.Email)
	if unread.err != nil || len(unread.mail) != 25 || unread.next != "" {
		t.Fatal("unexpected unread count", len(unread.mail), unread.err)
	}
	if err := p.change(ctx, m.ID, true, false); err != nil {
		t.Fatal(err)
	}
	archived := p.getFolder(ctx, folderSpec{id: "Archive"}, "", p.Email)
	if archived.err != nil || len(archived.mail) != 1 || archived.mail[0].Unread {
		t.Fatal(archived)
	}
	if err := p.change(ctx, archived.mail[0].ID, false, true); err != nil {
		t.Fatal(err)
	}
	if trash := p.getFolder(ctx, system[9], "", p.Email); len(trash.mail) != 1 {
		t.Fatal(trash)
	}
}

func TestSMTPLocalStartTLS(t *testing.T) {
	p, ln, cfg := testMailTLS(t)
	done := make(chan error, 1)
	go func() { done <- receiveSMTP(ln, cfg) }()
	var d editor
	d.fields[0] = "alice@example.org"
	d.fields[1] = "bob@example.org"
	d.fields[2] = "hello"
	d.fields[3] = "test body"
	out, err := d.encode(p.Email)
	if err != nil {
		t.Fatal(err)
	}
	err = p.send(t.Context(), out)
	if e := <-done; e != nil {
		t.Fatal(e)
	}
	if err != nil {
		t.Fatal(err)
	}
}

func receiveSMTP(ln net.Listener, cfg *tls.Config) error {
	conn, err := ln.Accept()
	if err != nil {
		return err
	}
	defer conn.Close()
	conn.SetDeadline(time.Now().Add(5 * time.Second))
	r := textproto.NewReader(bufio.NewReader(conn))
	fmt.Fprint(conn, "220 test ESMTP\r\n")
	for _, pair := range [][2]string{
		{"EHLO ", "250-test\r\n250 STARTTLS"},
		{"STARTTLS", "220 go"},
		{"EHLO ", "250-test\r\n250 AUTH PLAIN"},
		{"AUTH PLAIN ", "235 OK"},
		{"MAIL FROM:<me@example.org>", "250 OK"},
		{"RCPT TO:<alice@example.org>", "250 OK"},
		{"RCPT TO:<bob@example.org>", "250 OK"},
		{"DATA", "354 go"},
	} {
		line, err := r.ReadLine()
		if err != nil {
			return err
		}
		if !strings.HasPrefix(line, pair[0]) {
			return fmt.Errorf("expected %s", pair[0])
		}
		fmt.Fprintf(conn, "%s\r\n", pair[1])
		if line == "STARTTLS" {
			conn = tls.Server(conn, cfg)
			r = textproto.NewReader(bufio.NewReader(conn))
		}
	}
	data, err := r.ReadDotBytes()
	if err != nil {
		return err
	}
	for _, header := range []string{"Message-ID: <", "Date: ", "Subject: hello", "dGVzdCBib2R5"} {
		if !strings.Contains(string(data), header) {
			return fmt.Errorf("missing %s", header)
		}
	}
	fmt.Fprint(conn, "250 accepted\r\n")
	_, err = r.ReadLine()
	fmt.Fprint(conn, "221 bye\r\n")
	return err
}

func TestRejectPlaintextMail(t *testing.T) {
	c := imapCreds("me@example.org")
	c.SMTP.TLS = tlsNone
	if validateServers(c) == nil {
		t.Fatal("accepted insecure SMTP")
	}
	c.SMTP.TLS = tlsStart
	c.IMAP.TLS = tlsNone
	if validateServers(c) == nil {
		t.Fatal("accepted insecure IMAP")
	}
}
