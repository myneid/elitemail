package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"net/mail"
	"net/smtp"
	"net/textproto"
	"strings"
	"time"
)

func (p imapProvider) send(ctx context.Context, out outgoing) error {
	raw, err := base64.RawURLEncoding.DecodeString(out.Raw)
	if err != nil {
		return err
	}
	var recipients []string
	for _, field := range []string{out.to, out.cc} {
		if field == "" {
			continue
		}
		list, err := mail.ParseAddressList(field)
		if err != nil {
			return err
		}
		for _, a := range list {
			recipients = append(recipients, a.Address)
		}
	}
	if len(recipients) == 0 {
		return errors.New("missing recipients")
	}
	s := p.SMTP
	conn, cfg, done, err := s.connect(ctx, p.roots)
	if err != nil {
		return err
	}
	defer done()
	c, err := smtp.NewClient(conn, s.Host)
	if err != nil {
		return err
	}
	defer c.Close()
	if s.TLS == tlsStart {
		if err = c.StartTLS(cfg); err != nil {
			return err
		}
	}
	if err = c.Auth(smtp.PlainAuth("", s.User, s.Pass, s.Host)); err != nil {
		return errors.New("SMTP authentication failed")
	}
	if err = c.Mail(p.Email); err != nil {
		return err
	}
	for _, rcpt := range recipients {
		if err = c.Rcpt(rcpt); err != nil {
			return err
		}
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	_, domain, _ := strings.Cut(p.Email, "@")
	if _, err = fmt.Fprintf(w, "Date: %s\r\nMessage-ID: <%s@%s>\r\n", time.Now().Format(time.RFC1123Z), rand.Text(), domain); err != nil {
		return err
	}
	if _, err = w.Write(raw); err != nil {
		return err
	}
	if err = w.Close(); err != nil {
		var rejected *textproto.Error
		if errors.As(err, &rejected) {
			return err
		}
		return errors.New("SMTP delivery uncertain; verify before retrying")
	}
	// DATA was accepted. A failed QUIT must not prompt duplicate delivery.
	c.Quit()
	return nil
}
