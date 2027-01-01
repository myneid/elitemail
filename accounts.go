package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// mailbox is one signed-in Gmail account with its own tokens, cache and
// paging state. Nothing here is shared between accounts: a reply, an
// archive or a mark-read always travels back to the account it came from.
type mailbox struct {
	inboxDirty   bool
	contacts     map[string]contact
	email, label string
	// g is how this account talks to its server: Gmail today, IMAP next.
	g provider
	// write is true when this account consented to the gmail.modify scope.
	write bool
	// nameOverride and sigOverride come from the account settings and win
	// over the address-derived label and the signature Gmail reports.
	nameOverride         string
	sigOverride          string
	signature            string
	aliases              []string
	sigFailed            bool
	store                *snapshot
	custom               []folderSpec
	labelError           bool
	cursor               string
	countCursor          string
	counting, countReady bool
	unreadPrimary        int
	tokens               [4]string
	pending              [4]bool
	errors               [4]error
	pages                map[int]folderPage
}

func (b *mailbox) page(i int) folderPage {
	if b.pages == nil {
		return folderPage{}
	}
	return b.pages[i]
}
func (b *mailbox) setPage(i int, p folderPage) {
	if b.pages == nil {
		b.pages = make(map[int]folderPage)
	}
	b.pages[i] = p
}

// shortLabel keeps the account column narrow; collisions fall back to the
// whole address so two accounts never render identically.
func shortLabel(email string) string {
	if local, _, ok := strings.Cut(email, "@"); ok && local != "" {
		return local
	}
	return email
}

func labelAccounts(boxes []*mailbox) {
	counts := map[string]int{}
	for _, b := range boxes {
		if b.nameOverride == "" {
			counts[strings.ToLower(shortLabel(b.email))]++
		}
	}
	for _, b := range boxes {
		// A name chosen in settings is used as written; only derived labels
		// fall back to the full address to stay distinguishable.
		if b.nameOverride != "" {
			b.label = b.nameOverride
			continue
		}
		b.label = shortLabel(b.email)
		if counts[strings.ToLower(b.label)] > 1 {
			b.label = b.email
		}
	}
}

// sig is the signature this account actually signs with: the override from
// settings when set, otherwise whatever Gmail reported.
func (b *mailbox) sig() string {
	if b.sigOverride != "" {
		return b.sigOverride
	}
	return b.signature
}

// signatureMissing reports a signature the user should know about: Gmail
// failed and no local override covers for it.
func (b *mailbox) signatureMissing() bool { return b.sigFailed && b.sigOverride == "" }

// applySettings copies the saved per-account preferences onto a mailbox.
func (b *mailbox) applySettings(r accountRecord) {
	b.nameOverride = r.Label
	b.sigOverride = r.Signature
	b.write = b.write && r.Scope != readScope
}

// Account kinds. An empty kind is Gmail, so an account list written
// before IMAP existed still loads as what it was.
const (
	kindGmail = "gmail"
	kindIMAP  = "imap"
)

type accountRecord struct {
	Email string `json:"email"`
	// Kind selects the protocol: empty or gmail for the Gmail API, imap
	// for an IMAP server with SMTP for sending.
	Kind     string `json:"kind,omitempty"`
	Client   string `json:"client"`
	ClientID string `json:"client_id"`
	Scope    string `json:"scope"`
	File     string `json:"file"`
	// Label renames the account in the sidebar and message tags.
	Label string `json:"label,omitempty"`
	// Signature replaces the one Gmail reports for this address.
	Signature string `json:"signature,omitempty"`
}

// imap reports whether this account speaks IMAP rather than the Gmail API.
func (r accountRecord) imap() bool { return r.Kind == kindIMAP }

// usable reports whether a saved record has everything its kind needs. A
// record that fails this is dropped on load, so the check must not be
// tightened without thought: it silently discards accounts.
func (r accountRecord) usable() bool {
	if r.Email == "" {
		return false
	}
	if r.imap() {
		// The servers and password live in credentials.json, keyed by
		// address, so the record itself needs nothing more.
		return true
	}
	return r.ClientID != "" && r.Scope != "" && r.File != "" && filepath.Base(r.File) == r.File
}

func (r accountRecord) writable() bool {
	// IMAP has no read-only consent to respect; the server decides.
	if r.imap() {
		return true
	}
	return r.Scope != readScope
}

// access describes the account's consented scope in the settings list.
func (r accountRecord) access() string {
	if r.imap() {
		return "IMAP"
	}
	if r.writable() {
		return "read+write"
	}
	return "read-only"
}

// name is what settings shows for the account before any renaming.
func (r accountRecord) name() string {
	if r.Label != "" {
		return r.Label
	}
	return shortLabel(r.Email)
}

func absPath(p string) string {
	abs, err := filepath.Abs(p)
	if err != nil {
		return p
	}
	return abs
}

func registryPath() (string, error) {
	root, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(root, "elitemail", "accounts.json"), nil
}

func loadRegistry() ([]accountRecord, error) {
	path, err := registryPath()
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
	var out []accountRecord
	if json.Unmarshal(data, &out) != nil {
		return nil, errors.New("account list is unreadable; remove " + path + " and sign in again")
	}
	keep := out[:0]
	for _, r := range out {
		if r.usable() {
			keep = append(keep, r)
		}
	}
	return keep, nil
}

// saveRegistry writes the account list privately and atomically.
func saveRegistry(list []accountRecord) error {
	path, err := registryPath()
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
	f, err := os.CreateTemp(dir, ".accounts-")
	if err != nil {
		return err
	}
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

func rememberAccount(r accountRecord) error {
	list, err := loadRegistry()
	if err != nil {
		return err
	}
	for i, existing := range list {
		if strings.EqualFold(existing.Email, r.Email) && existing.ClientID == r.ClientID && existing.Scope == r.Scope {
			list[i] = r
			return saveRegistry(list)
		}
	}
	return saveRegistry(append(list, r))
}

// findAccount returns the saved record for one address, or nil.
func findAccount(email string) (*accountRecord, error) {
	list, err := loadRegistry()
	if err != nil {
		return nil, err
	}
	for i := range list {
		if strings.EqualFold(list[i].Email, email) {
			return &list[i], nil
		}
	}
	return nil, nil
}

// editAccount rewrites one saved account in place. The callback only sees
// the fields settings is allowed to change, so a bad edit cannot corrupt
// the OAuth client or token file a login depends on.
func editAccount(email string, apply func(label, signature *string)) (accountRecord, error) {
	list, err := loadRegistry()
	if err != nil {
		return accountRecord{}, err
	}
	for i := range list {
		if !strings.EqualFold(list[i].Email, email) {
			continue
		}
		label, signature := list[i].Label, list[i].Signature
		apply(&label, &signature)
		list[i].Label, list[i].Signature = strings.TrimSpace(clean(label)), signature
		return list[i], saveRegistry(list)
	}
	return accountRecord{}, errors.New(email + " is not signed in")
}

func forgetAccount(email string) (bool, error) {
	list, err := loadRegistry()
	if err != nil {
		return false, err
	}
	keep := make([]accountRecord, 0, len(list))
	removed := false
	for _, r := range list {
		if strings.EqualFold(r.Email, email) {
			removed = true
			if !r.imap() && r.File != "" {
				if dir, e := sessionDir(); e == nil {
					os.Remove(filepath.Join(dir, r.File))
				}
			}
			// Signing out must not leave an app password behind.
			if r.imap() {
				if e := forgetCredentials(r.Email); e != nil {
					return false, e
				}
			}
			continue
		}
		keep = append(keep, r)
	}
	if !removed {
		return false, nil
	}
	return true, saveRegistry(keep)
}

// openAccounts restores every registered account in parallel. A single
// broken login never hides the accounts that still work.
func openAccounts(ctx context.Context, list []accountRecord) ([]*mailbox, []error) {
	boxes := make([]*mailbox, len(list))
	errs := make([]error, len(list))
	var wg sync.WaitGroup
	for i, r := range list {
		wg.Add(1)
		go func(i int, r accountRecord) {
			defer wg.Done()
			b, err := openAccount(ctx, r)
			boxes[i], errs[i] = b, err
		}(i, r)
	}
	wg.Wait()
	var live []*mailbox
	var failures []error
	for i, b := range boxes {
		if errs[i] != nil || b == nil {
			failures = append(failures, fmt.Errorf("%s: %w", list[i].Email, errs[i]))
			continue
		}
		live = append(live, b)
	}
	sort.SliceStable(live, func(i, j int) bool {
		return strings.ToLower(live[i].email) < strings.ToLower(live[j].email)
	})
	labelAccounts(live)
	return live, failures
}

func openAccount(ctx context.Context, r accountRecord) (*mailbox, error) {
	if r.imap() {
		return openIMAP(ctx, r)
	}
	dir, err := sessionDir()
	if err != nil {
		return nil, err
	}
	client, err := resolveClient(r)
	if err != nil {
		return nil, err
	}
	cfg := client.config(r.writable())
	cfg.Scopes = []string{r.Scope}
	file := filepath.Join(dir, r.File)
	t, err := resume(ctx, cfg, file)
	if err != nil {
		return nil, err
	}
	if t == nil {
		return nil, errors.New("login expired; sign in again with -add-account")
	}
	return &mailbox{email: r.Email, g: signedClient(ctx, cfg, file, t)}, nil
}

// recordFor finds one account in a loaded registry.
func recordFor(records []accountRecord, email string) accountRecord {
	for _, r := range records {
		if strings.EqualFold(r.Email, email) {
			return r
		}
	}
	return accountRecord{Email: email, Scope: readScope}
}

// prepareAccount fills in the details that need a live Gmail call: the
// verified address, the account signature and its private cache.
func prepareAccount(ctx context.Context, b *mailbox, noCache bool) error {
	email, err := b.g.account(ctx)
	if err != nil {
		return err
	}
	if b.email != "" && !strings.EqualFold(b.email, email) {
		return fmt.Errorf("expected %s but signed in as %s", b.email, email)
	}
	b.email = email
	var sig string
	var sigErr error
	if g, ok := b.g.(gmail); ok {
		b.aliases = nil
		sig, sigErr = g.loadIdentities(ctx, email, &b.aliases)
	} else {
		sig, sigErr = b.g.signature(ctx, email)
	}
	b.signature, b.sigFailed = sig, sigErr != nil
	if noCache {
		return nil
	}
	root, err := os.UserCacheDir()
	if err != nil {
		return err
	}
	b.store, err = openStore(root, email)
	return err
}

func sessionDir() (string, error) {
	root, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(root, "elitemail", "sessions"), nil
}

func scopeFor(write bool) string {
	if write {
		return "https://www.googleapis.com/auth/gmail.modify"
	}
	return readScope
}

func describeAccounts(list []accountRecord) string {
	if len(list) == 0 {
		return "No Gmail accounts are signed in. Use -add-account PATH with a Desktop OAuth client JSON file.\n"
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%d signed-in account(s):\n", len(list))
	for _, r := range list {
		fmt.Fprintf(&b, "  %s  ·  %s", r.Email, r.access())
		if r.imap() {
			if c, ok := credentialsFor(r.Email); ok {
				fmt.Fprintf(&b, "  ·  %s", c.IMAP.addr())
			} else {
				fmt.Fprint(&b, "  ·  no server details saved")
			}
		}
		if r.Label != "" {
			fmt.Fprintf(&b, "  ·  shown as %q", r.Label)
		}
		if r.Signature != "" {
			fmt.Fprint(&b, "  ·  custom signature")
		}
		fmt.Fprintln(&b)
	}
	return b.String()
}
