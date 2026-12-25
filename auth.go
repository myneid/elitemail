package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/charmbracelet/x/term"
	"golang.org/x/oauth2"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const readScope = "https://www.googleapis.com/auth/gmail.readonly"

func desktop(path string) (oauth2.Config, error) {
	var f struct {
		Installed struct {
			ID     string `json:"client_id"`
			Secret string `json:"client_secret"`
		} `json:"installed"`
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return oauth2.Config{}, err
	}
	if json.Unmarshal(data, &f) != nil || f.Installed.ID == "" || f.Installed.Secret == "" {
		return oauth2.Config{}, errors.New("expected a Google Desktop OAuth client JSON file")
	}
	return oauth2.Config{ClientID: f.Installed.ID, ClientSecret: f.Installed.Secret, Scopes: []string{readScope}, Endpoint: oauth2.Endpoint{AuthURL: "https://accounts.google.com/o/oauth2/v2/auth", TokenURL: "https://oauth2.googleapis.com/token", AuthStyle: oauth2.AuthStyleInParams}}, nil
}
func callback(state string, ch chan<- string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if r.URL.Path != "/callback" || r.Method != "GET" || r.URL.Query().Get("state") != state {
			http.Error(w, "Invalid sign-in request", 400)
			return
		}
		code := r.URL.Query().Get("code")
		select {
		case ch <- code:
		default:
		}
		fmt.Fprintln(w, "Return to EliteMail to check sign-in.")
	}
}

// addAccount runs a fresh Google consent and registers the result as an
// additional account. Existing accounts are left untouched.
func addAccount(parent context.Context, path string, write, manual bool) (*mailbox, error) {
	cfg, err := desktop(path)
	if err != nil {
		return nil, err
	}
	cfg.Scopes = []string{scopeFor(write)}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	token, err := consent(parent, cfg, manual)
	if err != nil {
		return nil, err
	}
	if token.RefreshToken == "" {
		return nil, errors.New("Google did not return a refresh token; try again")
	}
	dir, err := sessionDir()
	if err != nil {
		return nil, err
	}
	// Ask Gmail which account consented before choosing its token file.
	probe := newGmail(token.AccessToken)
	email, err := probe.account(parent)
	if err != nil {
		return nil, errors.New("signed in, but Gmail did not return the account address")
	}
	name := accountSessionFile(cfg, email)
	file := filepath.Join(dir, name)
	if err := saveRefresh(file, token.RefreshToken); err != nil {
		return nil, err
	}
	record := accountRecord{Email: email, Client: abs, ClientID: cfg.ClientID, Scope: cfg.Scopes[0], File: name}
	if err := rememberAccount(record); err != nil {
		return nil, err
	}
	return &mailbox{email: email, g: signedClient(parent, cfg, file, token)}, nil
}

// adoptLegacy migrates the original single-account session file into the
// account registry, so an existing login keeps working after upgrading.
func adoptLegacy(parent context.Context, path string, write bool) (*mailbox, error) {
	cfg, err := desktop(path)
	if err != nil {
		return nil, err
	}
	cfg.Scopes = []string{scopeFor(write)}
	abs, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	legacy, err := sessionPath(cfg, path)
	if err != nil {
		return nil, err
	}
	t, err := resume(parent, cfg, legacy)
	if err != nil || t == nil {
		return nil, err
	}
	b := &mailbox{g: signedClient(parent, cfg, legacy, t)}
	email, err := b.g.account(parent)
	if err != nil {
		return nil, err
	}
	b.email = email
	dir, err := sessionDir()
	if err != nil {
		return nil, err
	}
	name := accountSessionFile(cfg, email)
	data, err := os.ReadFile(legacy)
	if err != nil {
		return nil, err
	}
	if err := saveRefresh(filepath.Join(dir, name), string(data)); err != nil {
		return nil, err
	}
	return b, rememberAccount(accountRecord{Email: email, Client: abs, ClientID: cfg.ClientID, Scope: cfg.Scopes[0], File: name})
}

func consent(parent context.Context, cfg oauth2.Config, manual bool) (*oauth2.Token, error) {
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return nil, err
	}
	cfg.RedirectURL = "http://" + l.Addr().String() + "/callback"
	state, verifier := oauth2.GenerateVerifier(), oauth2.GenerateVerifier()
	defer l.Close()
	link := cfg.AuthCodeURL(state, oauth2.S256ChallengeOption(verifier), oauth2.AccessTypeOffline, oauth2.SetAuthURLParam("prompt", "consent select_account"))
	ctx, cancel := context.WithTimeout(parent, 3*time.Minute)
	defer cancel()
	fmt.Fprintln(os.Stderr, "Sign in with Google within three minutes:\n"+link)
	var code string
	if manual {
		// Only need the ephemeral redirect address, not a local server.
		l.Close()
		code, err = manualCode(ctx, cfg.RedirectURL, state)
		if err != nil {
			return nil, err
		}
	} else {
		ch := make(chan string, 1)
		srv := http.Server{Handler: callback(state, ch), ReadHeaderTimeout: 5 * time.Second}
		defer srv.Close()
		go srv.Serve(l)
		open := "xdg-open"
		if runtime.GOOS == "darwin" {
			open = "open"
		}
		fmt.Fprintln(os.Stderr, "Use the link on this machine, or restart with -no-browser for another device.")
		cmd := exec.CommandContext(ctx, open, link)
		if cmd.Start() == nil {
			go cmd.Wait()
		}
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case code = <-ch:
		}
	}
	if code == "" {
		return nil, errors.New("sign-in cancelled")
	}
	token, err := cfg.Exchange(ctx, code, oauth2.VerifierOption(verifier))
	if err != nil {
		return nil, errors.New("Google OAuth exchange failed")
	}
	return token, nil
}

func redirectCode(raw, redirect, state string) (string, error) {
	base, query, ok := strings.Cut(strings.TrimSpace(raw), "?")
	q, err := url.ParseQuery(query)
	if !ok || base != redirect || strings.Contains(query, "#") || err != nil || len(q["state"]) != 1 || q.Get("state") != state {
		return "", errors.New("redirect does not match this login")
	}
	if q.Has("error") {
		return "", errors.New("sign-in cancelled")
	}
	if len(q["code"]) != 1 || q.Get("code") == "" {
		return "", errors.New("missing or ambiguous sign-in code")
	}
	return q.Get("code"), nil
}

func manualCode(ctx context.Context, redirect, state string) (string, error) {
	fmt.Fprintf(os.Stderr, "Open the link on your device. After Google redirects, a connection error is expected.\nPaste the entire address starting with %s and press Enter (keep it private): ", redirect)
	fd := os.Stdin.Fd()
	tty := term.IsTerminal(fd)
	if tty {
		old, err := term.GetState(fd)
		if err != nil {
			return "", err
		}
		// Restore echo even on timeout or Ctrl-C; login errors exit the app.
		defer term.Restore(fd, old)
		defer fmt.Fprintln(os.Stderr)
	}
	input := make(chan string, 1)
	go func() {
		var line []byte
		var err error
		if tty {
			line, err = term.ReadPassword(fd)
		} else {
			line, err = bufio.NewReader(io.LimitReader(os.Stdin, 16384)).ReadBytes('\n')
		}
		if err != nil && err != io.EOF {
			line = nil
		}
		input <- string(line)
	}()
	select {
	case <-ctx.Done():
		return "", ctx.Err()
	case line := <-input:
		return redirectCode(line, redirect, state)
	}
}
