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
	email, label string
	g            gmail
	// write is true when this account consented to the gmail.modify scope.
	write      bool
	signature  string
	sigFailed  bool
	store      *snapshot
	custom     []folderSpec
	labelError bool
	cursor     string
	tokens     [4]string
	pending    [4]bool
	errors     [4]error
	pages      map[int]folderPage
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
		counts[strings.ToLower(shortLabel(b.email))]++
	}
	for _, b := range boxes {
		b.label = shortLabel(b.email)
		if counts[strings.ToLower(b.label)] > 1 {
			b.label = b.email
		}
	}
}

type accountRecord struct {
	Email    string `json:"email"`
	Client   string `json:"client"`
	ClientID string `json:"client_id"`
	Scope    string `json:"scope"`
	File     string `json:"file"`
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
		if r.Email != "" && r.ClientID != "" && r.Scope != "" && r.File != "" && filepath.Base(r.File) == r.File {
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
			if dir, e := sessionDir(); e == nil {
				os.Remove(filepath.Join(dir, r.File))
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
	dir, err := sessionDir()
	if err != nil {
		return nil, err
	}
	cfg, err := desktop(r.Client)
	if err != nil {
		return nil, err
	}
	cfg.Scopes = []string{r.Scope}
	if cfg.ClientID != r.ClientID {
		return nil, errors.New("OAuth client changed; sign in again")
	}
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
	sig, sigErr := b.g.signature(ctx, email)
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
	fmt.Fprintf(&b, "%d signed-in Gmail account(s):\n", len(list))
	for _, r := range list {
		access := "read-only"
		if r.Scope != readScope {
			access = "read and write"
		}
		fmt.Fprintf(&b, "  %s  ·  %s\n", r.Email, access)
	}
	return b.String()
}
