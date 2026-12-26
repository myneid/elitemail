package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// IMAP accounts sign in with an app password rather than OAuth, so there
// is a password to keep. It lives in a private file next to the OAuth
// refresh tokens and client secret, under the OS user config directory:
// ~/Library/Application Support/elitemail on macOS and $XDG_CONFIG_HOME
// or ~/.config/elitemail on Linux. os.UserConfigDir resolves both, so the
// layout is the same on either system.
//
// The password is stored in plain text at 0600, exactly like the refresh
// tokens already there. That is a deliberate trade for portability: the
// alternative is the macOS Keychain or libsecret, neither of which comes
// along to the other platform. Protect the directory like a password.

// tlsMode is how a connection is secured.
const (
	tlsImplicit = "tls"      // TLS from the first byte, IMAP 993 / SMTP 465
	tlsStart    = "starttls" // upgrade a plain connection, usually SMTP 587
	tlsNone     = "none"     // no encryption; only sane on a loopback relay
)

func validTLS(mode string) bool {
	return mode == tlsImplicit || mode == tlsStart || mode == tlsNone
}

// serverCreds is one host EliteMail connects to.
type serverCreds struct {
	Host string `json:"host"`
	Port int    `json:"port"`
	User string `json:"user"`
	Pass string `json:"password"`
	TLS  string `json:"tls"`
}

func (c serverCreds) complete() bool {
	return c.Host != "" && c.Port > 0 && c.Port < 65536 && c.User != "" && validTLS(c.TLS)
}

func (c serverCreds) addr() string { return fmt.Sprintf("%s:%d", c.Host, c.Port) }

// mailCreds is everything one IMAP account needs: a server to read from
// and a server to send through, since IMAP cannot send.
type mailCreds struct {
	Email string      `json:"email"`
	IMAP  serverCreds `json:"imap"`
	SMTP  serverCreds `json:"smtp"`
}

func (m mailCreds) complete() bool {
	return m.Email != "" && m.IMAP.complete() && m.SMTP.complete()
}

// defaultCreds fills in the ports and TLS modes that almost every
// provider uses, so the settings form starts from something workable.
func defaultCreds(email string) mailCreds {
	local, domain, _ := strings.Cut(email, "@")
	var incoming, outgoing string
	if local != "" && domain != "" && !strings.ContainsAny(domain, "@ \t\r\n") {
		incoming, outgoing = "imap."+domain, "smtp."+domain
	}
	return mailCreds{
		Email: email,
		IMAP:  serverCreds{Host: incoming, Port: 993, User: email, TLS: tlsImplicit},
		SMTP:  serverCreds{Host: outgoing, Port: 587, User: email, TLS: tlsStart},
	}
}

func credentialsPath() (string, error) {
	root, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(root, "elitemail", "credentials.json"), nil
}

func loadCredentials() ([]mailCreds, error) {
	path, err := credentialsPath()
	if err != nil {
		return nil, err
	}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []mailCreds
	if json.Unmarshal(data, &out) != nil {
		return nil, errors.New("server list is unreadable; remove " + path + " and add the account again")
	}
	keep := out[:0]
	for _, c := range out {
		if c.Email != "" {
			keep = append(keep, c)
		}
	}
	return keep, nil
}

// saveCredentials writes the list privately and atomically. It holds app
// passwords, so it gets the same treatment as the refresh tokens.
func saveCredentials(list []mailCreds) error {
	path, err := credentialsPath()
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	data, err := json.MarshalIndent(list, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".credentials-")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	if err := f.Chmod(0600); err != nil {
		f.Close()
		return err
	}
	_, err = f.Write(append(data, '\n'))
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

// rememberCredentials stores or replaces one account's servers.
func rememberCredentials(c mailCreds) error {
	if !c.complete() {
		return errors.New("incomplete server details")
	}
	list, err := loadCredentials()
	if err != nil {
		return err
	}
	for i, existing := range list {
		if strings.EqualFold(existing.Email, c.Email) {
			list[i] = c
			return saveCredentials(list)
		}
	}
	return saveCredentials(append(list, c))
}

// credentialsFor finds one account's servers.
func credentialsFor(email string) (mailCreds, bool) {
	list, _ := loadCredentials()
	for _, c := range list {
		if strings.EqualFold(c.Email, email) {
			return c, true
		}
	}
	return mailCreds{}, false
}

// forgetCredentials drops one account's servers and password. Signing an
// account out must not leave its password behind.
func forgetCredentials(email string) error {
	list, err := loadCredentials()
	if err != nil {
		return err
	}
	keep := make([]mailCreds, 0, len(list))
	found := false
	for _, c := range list {
		if strings.EqualFold(c.Email, email) {
			found = true
			continue
		}
		keep = append(keep, c)
	}
	if !found {
		return nil
	}
	return saveCredentials(keep)
}
