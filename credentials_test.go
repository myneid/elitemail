package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func imapCreds(email string) mailCreds {
	c := defaultCreds(email)
	c.IMAP.Pass = "app-password"
	c.SMTP.Pass = "app-password"
	return c
}

// TestCredentialStore covers keeping app passwords privately and finding
// them again.
func TestCredentialStore(t *testing.T) {
	settingsHome(t)
	if list, err := loadCredentials(); err != nil || len(list) != 0 {
		t.Fatal("expected no saved servers", err, list)
	}
	if _, ok := credentialsFor("nobody@example.org"); ok {
		t.Fatal("found servers that were never saved")
	}
	c := imapCreds("me@fastmail.com")
	if err := rememberCredentials(c); err != nil {
		t.Fatal(err)
	}
	// Saving twice replaces rather than duplicating.
	c.IMAP.Port = 143
	c.IMAP.TLS = tlsStart
	if err := rememberCredentials(c); err != nil {
		t.Fatal(err)
	}
	list, err := loadCredentials()
	if err != nil || len(list) != 1 {
		t.Fatal("not stored once", err, list)
	}
	got, ok := credentialsFor("ME@FASTMAIL.COM")
	if !ok {
		t.Fatal("lookup is case sensitive")
	}
	if got.IMAP.Port != 143 || got.IMAP.TLS != tlsStart || got.IMAP.Pass != "app-password" {
		t.Fatal("not replaced", got.IMAP)
	}
	if got.IMAP.addr() != "imap.fastmail.com:143" {
		t.Fatal("address", got.IMAP.addr())
	}
	path, _ := credentialsPath()
	info, err := os.Stat(path)
	if err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("app password must stay private")
	}
	if err := forgetCredentials("me@fastmail.com"); err != nil {
		t.Fatal(err)
	}
	if _, ok := credentialsFor("me@fastmail.com"); ok {
		t.Fatal("servers survived being forgotten")
	}
	// Forgetting something absent is not an error.
	if err := forgetCredentials("me@fastmail.com"); err != nil {
		t.Fatal(err)
	}
}

// TestCredentialValidation keeps unusable server details out of the file,
// since a half-saved account fails later with a worse message.
func TestCredentialValidation(t *testing.T) {
	settingsHome(t)
	good := imapCreds("me@fastmail.com")
	for name, broken := range map[string]func(*mailCreds){
		"no host":      func(c *mailCreds) { c.IMAP.Host = "" },
		"port zero":    func(c *mailCreds) { c.IMAP.Port = 0 },
		"port too big": func(c *mailCreds) { c.SMTP.Port = 70000 },
		"no user":      func(c *mailCreds) { c.SMTP.User = "" },
		"bad tls":      func(c *mailCreds) { c.IMAP.TLS = "ssl-ish" },
		"no email":     func(c *mailCreds) { c.Email = "" },
	} {
		c := good
		broken(&c)
		if err := rememberCredentials(c); err == nil {
			t.Fatalf("accepted %s", name)
		}
	}
	if list, _ := loadCredentials(); len(list) != 0 {
		t.Fatal("a rejected account was written anyway", list)
	}
	// A password is not required to describe a server: some relays take
	// none, and the settings form saves progressively.
	if err := rememberCredentials(good); err != nil {
		t.Fatal(err)
	}
}

// TestCredentialDefaults covers the starting point the settings form offers.
func TestCredentialDefaults(t *testing.T) {
	c := defaultCreds("tanguy@fastmail.com")
	if c.IMAP.Host != "imap.fastmail.com" || c.IMAP.Port != 993 || c.IMAP.TLS != tlsImplicit {
		t.Fatal("imap defaults", c.IMAP)
	}
	if c.SMTP.Host != "smtp.fastmail.com" || c.SMTP.Port != 587 || c.SMTP.TLS != tlsStart {
		t.Fatal("smtp defaults", c.SMTP)
	}
	if c.IMAP.User != "tanguy@fastmail.com" || c.SMTP.User != "tanguy@fastmail.com" {
		t.Fatal("users default to the address", c.IMAP.User, c.SMTP.User)
	}
	// An address with no domain must not produce a host of "imap.".
	for _, email := range []string{"broken", "me@", "@example.org", "me@@example.org"} {
		c := defaultCreds(email)
		if c.IMAP.Host != "" || c.SMTP.Host != "" {
			t.Fatalf("guessed hosts for %q", email)
		}
	}
}

// TestIMAPAccountSurvivesRegistry is the bug this change fixes: the
// registry dropped any record without a Google client ID and scope, so an
// IMAP account vanished silently on load.
func TestIMAPAccountSurvivesRegistry(t *testing.T) {
	settingsHome(t)
	rec := accountRecord{Email: "me@fastmail.com", Kind: kindIMAP}
	if err := rememberAccount(rec); err != nil {
		t.Fatal(err)
	}
	list, err := loadRegistry()
	if err != nil {
		t.Fatal(err)
	}
	var found *accountRecord
	for i := range list {
		if list[i].Email == "me@fastmail.com" {
			found = &list[i]
		}
	}
	if found == nil {
		t.Fatal("IMAP account was dropped on load")
	}
	if !found.imap() || found.access() != "IMAP" || !found.writable() {
		t.Fatal("IMAP account misread", found)
	}
	// A Gmail record written before kinds existed still loads as Gmail.
	path, _ := registryPath()
	old := `[{"email":"old@gmail.com","client":"/tmp/c.json","client_id":"cid","scope":"` + readScope + `","file":"old.refresh"}]`
	if err := os.WriteFile(path, []byte(old), 0600); err != nil {
		t.Fatal(err)
	}
	list, err = loadRegistry()
	if err != nil || len(list) != 1 {
		t.Fatal("old registry rejected", err, list)
	}
	if list[0].imap() || list[0].Kind != "" || list[0].access() != "read-only" {
		t.Fatal("old record misread as IMAP", list[0])
	}
	// Records still have to be usable, or they are dropped as before.
	for _, bad := range []accountRecord{
		{Email: "", Kind: kindIMAP},
		{Email: "x@gmail.com", ClientID: "cid", Scope: readScope, File: "../escape"},
		{Email: "x@gmail.com", ClientID: "cid", Scope: readScope},
	} {
		if bad.usable() {
			t.Fatalf("kept an unusable record: %+v", bad)
		}
	}
}

// TestSignOutRemovesPassword makes sure signing out an IMAP account does
// not leave its app password on disk.
func TestSignOutRemovesPassword(t *testing.T) {
	settingsHome(t)
	if err := rememberAccount(accountRecord{Email: "me@fastmail.com", Kind: kindIMAP}); err != nil {
		t.Fatal(err)
	}
	if err := rememberCredentials(imapCreds("me@fastmail.com")); err != nil {
		t.Fatal(err)
	}
	gone, err := forgetAccount("ME@fastmail.com")
	if err != nil || !gone {
		t.Fatal("not signed out", err, gone)
	}
	if _, ok := credentialsFor("me@fastmail.com"); ok {
		t.Fatal("app password left behind after signing out")
	}
	if rec, _ := findAccount("me@fastmail.com"); rec != nil {
		t.Fatal("account still registered")
	}
	// Signing out a Gmail account must not disturb other accounts' saved
	// passwords.
	if err := rememberCredentials(imapCreds("other@fastmail.com")); err != nil {
		t.Fatal(err)
	}
	if err := rememberAccount(accountRecord{Email: "g@gmail.com", ClientID: "cid", Scope: readScope, File: "g.refresh"}); err != nil {
		t.Fatal(err)
	}
	if _, err := forgetAccount("g@gmail.com"); err != nil {
		t.Fatal(err)
	}
	if _, ok := credentialsFor("other@fastmail.com"); !ok {
		t.Fatal("unrelated password removed")
	}
}

// TestOpenIMAPReportsClearly keeps an IMAP account out of the OAuth path,
// where it would fail complaining about a missing Google client.
func TestOpenIMAPReportsClearly(t *testing.T) {
	settingsHome(t)
	rec := accountRecord{Email: "me@fastmail.com", Kind: kindIMAP}
	_, err := openAccount(context.Background(), rec)
	if err == nil {
		t.Fatal("opened an IMAP account with no servers saved")
	}
	if !strings.Contains(err.Error(), "no server details saved") {
		t.Fatalf("unhelpful error: %v", err)
	}
	if err := rememberCredentials(imapCreds("me@fastmail.com")); err != nil {
		t.Fatal(err)
	}
	_, err = openAccount(context.Background(), rec)
	if err == nil || !strings.Contains(err.Error(), "not finished") {
		t.Fatalf("expected an honest unfinished notice, got %v", err)
	}
	// Whatever it says, it must not blame a Google OAuth client.
	if strings.Contains(strings.ToLower(err.Error()), "oauth") {
		t.Fatalf("IMAP account fell through to the OAuth path: %v", err)
	}
}

// TestCredentialsPathIsPortable pins the layout both platforms share.
func TestCredentialsPathIsPortable(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	path, err := credentialsPath()
	if err != nil {
		t.Fatal(err)
	}
	root, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	// Same directory as the OAuth material, whatever the OS calls it.
	if filepath.Dir(path) != filepath.Join(root, "elitemail") {
		t.Fatal("credentials live apart from the rest", path)
	}
	reg, _ := registryPath()
	cl, _ := clientsPath()
	if filepath.Dir(reg) != filepath.Dir(path) || filepath.Dir(cl) != filepath.Dir(path) {
		t.Fatal("config files are scattered", reg, cl, path)
	}
}
