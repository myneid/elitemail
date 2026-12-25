package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/oauth2"
)

// EliteMail remembers the Google Desktop OAuth client it was set up with,
// so a second account is a plain sign-in rather than another hunt for the
// client JSON file. Remembering it also means a saved login survives that
// downloaded file being moved or deleted, which used to break every
// account on the next start.

// oauthClient is one registered Desktop OAuth client.
type oauthClient struct {
	ID     string `json:"client_id"`
	Secret string `json:"client_secret"`
	// Source records where the client JSON came from, for the settings
	// modal to show. It is never required to sign in.
	Source string `json:"source,omitempty"`
}

func (c oauthClient) valid() bool { return c.ID != "" && c.Secret != "" }

// short identifies a client in the UI without printing the whole ID.
func (c oauthClient) short() string {
	id, _, _ := strings.Cut(c.ID, ".apps.googleusercontent.com")
	if n := strings.LastIndex(id, "-"); n >= 0 && n+1 < len(id) {
		return id[n+1:]
	}
	if len(id) > 12 {
		return id[:12]
	}
	return id
}

// config turns a client into an OAuth config for one access level.
func (c oauthClient) config(write bool) oauth2.Config {
	return oauth2.Config{
		ClientID:     c.ID,
		ClientSecret: c.Secret,
		Scopes:       []string{scopeFor(write)},
		Endpoint: oauth2.Endpoint{
			AuthURL:   "https://accounts.google.com/o/oauth2/v2/auth",
			TokenURL:  "https://oauth2.googleapis.com/token",
			AuthStyle: oauth2.AuthStyleInParams,
		},
	}
}

func clientsPath() (string, error) {
	root, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(root, "elitemail", "clients.json"), nil
}

func loadClients() ([]oauthClient, error) {
	path, err := clientsPath()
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
	var out []oauthClient
	if json.Unmarshal(data, &out) != nil {
		return nil, errors.New("OAuth client list is unreadable; remove " + path + " and sign in again")
	}
	keep := out[:0]
	for _, c := range out {
		if c.valid() {
			keep = append(keep, c)
		}
	}
	return keep, nil
}

// saveClients writes the client list privately and atomically. It holds a
// client secret, so it gets the same treatment as the refresh tokens.
func saveClients(list []oauthClient) error {
	path, err := clientsPath()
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
	f, err := os.CreateTemp(dir, ".clients-")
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

func rememberClient(c oauthClient) error {
	if !c.valid() {
		return errors.New("incomplete OAuth client")
	}
	list, err := loadClients()
	if err != nil {
		return err
	}
	for i, existing := range list {
		if existing.ID == c.ID {
			list[i] = c
			return saveClients(list)
		}
	}
	return saveClients(append(list, c))
}

func clientByID(id string) (oauthClient, bool) {
	list, _ := loadClients()
	for _, c := range list {
		if c.ID == id {
			return c, true
		}
	}
	return oauthClient{}, false
}

// knownClient is the client a new account should reuse. Accounts already
// signed in decide it, so adding an account uses the same registration as
// the rest rather than whichever client was saved first.
func knownClient() (oauthClient, bool) {
	if records, err := loadRegistry(); err == nil {
		for _, r := range records {
			if c, ok := clientByID(r.ClientID); ok {
				return c, true
			}
		}
	}
	list, _ := loadClients()
	if len(list) > 0 {
		return list[0], true
	}
	return oauthClient{}, false
}

// desktopClient reads a Google Desktop OAuth client JSON file.
func desktopClient(path string) (oauthClient, error) {
	var f struct {
		Installed struct {
			ID     string `json:"client_id"`
			Secret string `json:"client_secret"`
		} `json:"installed"`
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return oauthClient{}, err
	}
	if json.Unmarshal(data, &f) != nil || f.Installed.ID == "" || f.Installed.Secret == "" {
		return oauthClient{}, errors.New("expected a Google Desktop OAuth client JSON file")
	}
	return oauthClient{ID: f.Installed.ID, Secret: f.Installed.Secret, Source: absPath(path)}, nil
}

// resolveClient finds the credentials for a saved account: the remembered
// client first, then the JSON file it was originally set up from. Reading
// that file also remembers it, so the file is only needed once.
func resolveClient(r accountRecord) (oauthClient, error) {
	if c, ok := clientByID(r.ClientID); ok {
		return c, nil
	}
	if r.Client == "" {
		return oauthClient{}, errors.New("no saved OAuth client for " + r.Email + "; sign in again")
	}
	c, err := desktopClient(r.Client)
	if err != nil {
		return oauthClient{}, err
	}
	if c.ID != r.ClientID {
		return oauthClient{}, errors.New("OAuth client changed; sign in again")
	}
	// Best effort: a read-only config directory must not break the login.
	_ = rememberClient(c)
	return c, nil
}
