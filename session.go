package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"golang.org/x/oauth2"
)

// accountSessionFile keys a refresh token by account, so several Gmail
// logins sharing one OAuth client never overwrite each other.
func accountSessionFile(cfg oauth2.Config, email string) string {
	key := sha256.Sum256([]byte(strings.ToLower(email) + "\x00" + cfg.ClientID + "\x00" + cfg.Scopes[0]))
	return fmt.Sprintf("%x.refresh", key)
}

func sessionPath(cfg oauth2.Config, client string) (string, error) {
	root, err := os.UserConfigDir()
	if err != nil {
		return "", err
	}
	abs, err := filepath.Abs(client)
	if err != nil {
		return "", err
	}
	key := sha256.Sum256([]byte(abs + "\x00" + cfg.ClientID + "\x00" + cfg.Scopes[0]))
	return filepath.Join(root, "elitemail", "sessions", fmt.Sprintf("%x.refresh", key)), nil
}

func saveRefresh(path, value string) error {
	if value == "" {
		return errors.New("Google did not return a refresh token; retry with -reauth")
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	f, err := os.CreateTemp(dir, ".refresh-")
	if err != nil {
		return err
	}
	_, err = f.WriteString(value)
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	return os.Rename(f.Name(), path)
}

type savedSource struct {
	mu         sync.Mutex
	source     oauth2.TokenSource
	path, last string
}

func (s *savedSource) Token() (*oauth2.Token, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	t, err := s.source.Token()
	if err != nil {
		return nil, err
	}
	if t.RefreshToken != "" && t.RefreshToken != s.last {
		if err := saveRefresh(s.path, t.RefreshToken); err != nil {
			return nil, err
		}
		s.last = t.RefreshToken
	}
	return t, nil
}

func resume(ctx context.Context, cfg oauth2.Config, path string) (*oauth2.Token, error) {
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	if len(b) == 0 {
		return nil, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	s := savedSource{source: cfg.TokenSource(ctx, &oauth2.Token{RefreshToken: string(b)}), path: path, last: string(b)}
	t, err := s.Token()
	var e *oauth2.RetrieveError
	if errors.As(err, &e) && e.ErrorCode == "invalid_grant" {
		return nil, nil
	}
	if err != nil {
		return nil, errors.New("could not refresh Gmail login; check connection and retry, or use -reauth")
	}
	return t, nil
}
func signedClient(ctx context.Context, cfg oauth2.Config, path string, t *oauth2.Token) gmail {
	g := newGmail("")
	g.client.Transport = &oauth2.Transport{Source: &savedSource{source: cfg.TokenSource(ctx, t), path: path, last: t.RefreshToken}}
	return g
}
