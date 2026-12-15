package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"golang.org/x/oauth2"
	"net"
	"net/http"
	"os"
	"os/exec"
	"runtime"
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
func signIn(parent context.Context, path string, write, reauth bool) (gmail, error) {
	cfg, err := desktop(path)
	if write {
		cfg.Scopes = []string{"https://www.googleapis.com/auth/gmail.modify"}
	}
	if err != nil {
		return gmail{}, err
	}
	file, err := sessionPath(cfg, path)
	if err != nil {
		return gmail{}, err
	}
	if !reauth {
		t, err := resume(parent, cfg, file)
		if err != nil {
			return gmail{}, err
		}
		if t != nil {
			return signedClient(parent, cfg, file, t), nil
		}
	}
	l, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return gmail{}, err
	}
	cfg.RedirectURL = "http://" + l.Addr().String() + "/callback"
	state, verifier := oauth2.GenerateVerifier(), oauth2.GenerateVerifier()
	ch := make(chan string, 1)
	srv := http.Server{Handler: callback(state, ch), ReadHeaderTimeout: 5 * time.Second}
	defer srv.Close()
	go srv.Serve(l)
	url := cfg.AuthCodeURL(state, oauth2.S256ChallengeOption(verifier), oauth2.AccessTypeOffline, oauth2.SetAuthURLParam("prompt", "consent select_account"))
	open := "xdg-open"
	if runtime.GOOS == "darwin" {
		open = "open"
	}
	fmt.Fprintln(os.Stderr, "Sign in with Google in your browser. Waiting up to three minutes…")
	ctx, cancel := context.WithTimeout(parent, 3*time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, open, url)
	if err := cmd.Start(); err != nil {
		fmt.Fprintln(os.Stderr, "Open this URL on this computer:", url)
	} else {
		go cmd.Wait()
	}
	select {
	case <-ctx.Done():
		return gmail{}, ctx.Err()
	case code := <-ch:
		if code == "" {
			return gmail{}, errors.New("sign-in cancelled")
		}
		token, err := cfg.Exchange(ctx, code, oauth2.VerifierOption(verifier))
		if err != nil {
			return gmail{}, errors.New("Google OAuth exchange failed")
		}
		if err := saveRefresh(file, token.RefreshToken); err != nil {
			return gmail{}, err
		}
		return signedClient(parent, cfg, file, token), nil
	}
}
