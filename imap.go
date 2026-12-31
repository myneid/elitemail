package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"github.com/charmbracelet/x/term"
	"github.com/emersion/go-imap/v2"
	"github.com/emersion/go-imap/v2/imapclient"
	"net"
	"net/mail"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
)

type imapProvider struct {
	mailCreds
	roots *x509.CertPool
}

var _ provider = imapProvider{}

func validateServers(c mailCreds) error {
	a, err := mail.ParseAddress(c.Email)
	if err != nil || a.Address != c.Email || !c.complete() {
		return errors.New("invalid email or incomplete server details")
	}
	for _, s := range []serverCreds{c.IMAP, c.SMTP} {
		if s.TLS == tlsNone || s.Pass == "" {
			return errors.New("IMAP and SMTP require TLS or STARTTLS and app passwords")
		}
	}
	return nil
}

func openIMAP(_ context.Context, r accountRecord) (*mailbox, error) {
	c, ok := credentialsFor(r.Email)
	if !ok {
		return nil, errors.New("no server details saved for " + r.Email)
	}
	if err := validateServers(c); err != nil {
		return nil, err
	}
	return &mailbox{email: r.Email, g: imapProvider{mailCreds: c}}, nil
}

// Bound the entire operation, including greeting and protocol negotiation.
// Cancellation closes the underlying socket even during a blocked read.
func (s serverCreds) connect(ctx context.Context, roots *x509.CertPool) (net.Conn, *tls.Config, func(), error) {
	if s.TLS != tlsImplicit && s.TLS != tlsStart {
		return nil, nil, nil, errors.New("unencrypted mail connections disabled")
	}
	ctx, cancel := context.WithTimeout(ctx, 45*time.Second)
	raw, err := new(net.Dialer).DialContext(ctx, "tcp", net.JoinHostPort(s.Host, strconv.Itoa(s.Port)))
	if err != nil {
		cancel()
		return nil, nil, nil, err
	}
	stop := context.AfterFunc(ctx, func() { raw.Close() })
	done := func() { stop(); cancel(); raw.Close() }
	cfg := &tls.Config{RootCAs: roots, ServerName: s.Host, MinVersion: tls.VersionTLS12}
	if s.TLS == tlsImplicit {
		conn := tls.Client(raw, cfg)
		if err := conn.HandshakeContext(ctx); err != nil {
			done()
			return nil, nil, nil, err
		}
		return conn, cfg, done, nil
	}
	return raw, cfg, done, nil
}

func (p imapProvider) session(ctx context.Context, fn func(*imapclient.Client) error) error {
	s := p.IMAP
	conn, cfg, done, err := s.connect(ctx, p.roots)
	if err != nil {
		return err
	}
	defer done()
	var c *imapclient.Client
	if s.TLS == tlsStart {
		c, err = imapclient.NewStartTLS(conn, &imapclient.Options{TLSConfig: cfg})
		if err != nil {
			return err
		}
	} else {
		c = imapclient.New(conn, nil)
	}
	defer c.Close()
	if err = c.Login(s.User, s.Pass).Wait(); err != nil {
		return errors.New("IMAP login failed")
	}
	return fn(c)
}
func (p imapProvider) account(ctx context.Context) (string, error) {
	return p.Email, p.session(ctx, func(c *imapclient.Client) error { return nil })
}
func (p imapProvider) signature(context.Context, string) (string, error) { return "", nil }
func (p imapProvider) load(ctx context.Context, account string, out chan<- batch) {
	for i := range tabs {
		page := p.category(ctx, i, "", account)
		select {
		case out <- batch{account: account, tab: i, next: page.next, mail: page.mail, err: page.err}:
		case <-ctx.Done():
			return
		}
	}
}
func (p imapProvider) category(ctx context.Context, i int, token, account string) folderPage {
	if i != 0 {
		return folderPage{}
	}
	return p.getFolder(ctx, system[0], token, account)
}
func (p imapProvider) labels(ctx context.Context, account string) labelsResult {
	res := labelsResult{account: account}
	res.err = p.session(ctx, func(c *imapclient.Client) error {
		boxes, err := c.List("", "*", nil).Collect()
		if err != nil {
			return err
		}
		for _, b := range boxes {
			if strings.EqualFold(b.Mailbox, "INBOX") || noSelect(b) {
				continue
			}
			res.items = append(res.items, folderSpec{name: clean(b.Mailbox), id: b.Mailbox})
		}
		return nil
	})
	return res
}
func (p imapProvider) changes(ctx context.Context, cursor string, previews bool) mailCheck {
	var result mailCheck
	result.err = p.session(ctx, func(c *imapclient.Client) error {
		n, statusErr := unseen(c)
		result.primary = &primaryResult{n: n, err: statusErr}
		d, err := examine(c, "INBOX")
		if err != nil {
			return err
		}
		if d.UIDNext == 0 {
			return errors.New("IMAP server omitted UIDNEXT")
		}
		result.cursor = fmt.Sprintf("%d:%d", d.UIDValidity, d.UIDNext)
		var epoch, next uint32
		if n, _ := fmt.Sscanf(cursor, "%d:%d", &epoch, &next); n == 2 && epoch == d.UIDValidity && next > 0 && next < uint32(d.UIDNext) {
			result.arrived = true
			if previews {
				result.preview = p.notificationText(ctx, nil)
				if next+1 == uint32(d.UIDNext) {
					items, e := c.Fetch(imap.UIDSetNum(imap.UID(next)), &imap.FetchOptions{UID: true, Flags: true, Envelope: true}).Collect()
					if e == nil && len(items) == 1 && uint32(items[0].UID) == next && items[0].Envelope != nil && !slices.Contains(items[0].Flags, imap.FlagDraft) && !slices.Contains(items[0].Flags, imap.FlagDeleted) {
						env := items[0].Envelope
						if len(env.From) > 0 {
							result.preview = bellField(env.From[0].Addr(), 48) + " — " + bellField(env.Subject, 108)
							result.target = base64.RawURLEncoding.EncodeToString([]byte(fmt.Sprintf("%d:%d:INBOX", epoch, next)))
						}
					}
				}
			}
		}
		return nil
	})
	return result
}
func (p imapProvider) notificationText(context.Context, []string) string { return "New mail" }

// Require explicit hostnames rather than sending credentials to guessed hosts.
func registerIMAP(email, incoming, outgoing string, port int) error {
	if incoming == "" || outgoing == "" || (port != 587 && port != 465) {
		return errors.New("supply -imap-host and -smtp-host; SMTP port must be 587 or 465")
	}
	existing, err := findAccount(email)
	if err != nil {
		return err
	}
	rec := accountRecord{Email: email, Kind: kindIMAP}
	if existing != nil {
		if !existing.imap() {
			return errors.New("address already registered with Google")
		}
		rec = *existing
	}
	c := defaultCreds(rec.Email)
	c.IMAP.Host = incoming
	c.SMTP.Host = outgoing
	c.SMTP.Port = port
	if port == 465 {
		c.SMTP.TLS = tlsImplicit
	}
	fmt.Fprintf(os.Stderr, "App password for %s (%s and %s): ", email, c.IMAP.addr(), c.SMTP.addr())
	password, err := term.ReadPassword(os.Stdin.Fd())
	fmt.Fprintln(os.Stderr)
	if err != nil {
		return err
	}
	c.IMAP.Pass = string(password)
	c.SMTP.Pass = string(password)
	if err = validateServers(c); err != nil {
		return err
	}
	if err = rememberCredentials(c); err != nil {
		return err
	}
	if err = rememberAccount(rec); err != nil {
		return err
	}
	fmt.Fprintln(os.Stderr, "Saved locally. Run elitemail -saved to connect.")
	return nil
}
