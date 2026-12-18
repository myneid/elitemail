package main

import (
	tea "charm.land/bubbletea/v2"
	"context"
	"flag"
	"fmt"
	"github.com/BurntSushi/toml"

	"os"
	"os/signal"
	"syscall"
)

func main() {
	if e := run(); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
func run() error {
	live := flag.Bool("live", false, "read Gmail with ELITEMAIL_ACCESS_TOKEN")
	config := flag.String("config", "", "optional TOML settings file")
	login := flag.String("login", "", "sign in with a Google Desktop OAuth JSON file")
	noCache := flag.Bool("no-cache", false, "do not read or write the local mail cache")
	flag.Parse()
	var opts struct {
		Hide bool `toml:"hide_sidebar"`
		Tab  int  `toml:"start_tab"`
	}
	if *config != "" {
		if _, e := toml.DecodeFile(*config, &opts); e != nil {
			return e
		}
	}
	m := demo()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer cancel()
	app := &screen{ctx: ctx, model: m}
	if *live || *login != "" {
		app.model = model{live: true}
		if *login != "" {
			g, err := signIn(ctx, *login)
			if err != nil {
				return err
			}
			app.reader = g
		} else {
			token := os.Getenv("ELITEMAIL_ACCESS_TOKEN")
			if token == "" {
				return fmt.Errorf("use -login PATH or set ELITEMAIL_ACCESS_TOKEN")
			}
			app.reader = newGmail(token)
		}
		if !*noCache {
			account, e := app.reader.account(ctx)
			root, re := os.UserCacheDir()
			if e == nil && re == nil {
				app.store, e = openStore(root, account)
			}
			if app.store != nil {
				defer app.store.db.Close()
				e = app.store.restore(&app.model)
			}
			app.cacheError = e != nil || re != nil
		}
	}
	app.hidden = opts.Hide
	app.tab = max(0, min(3, opts.Tab-1))
	_, err := tea.NewProgram(app, tea.WithContext(ctx)).Run()
	return err
}
