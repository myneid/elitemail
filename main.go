package main

import (
	tea "charm.land/bubbletea/v2"
	"context"
	"flag"
	"fmt"
	"github.com/BurntSushi/toml"

	"os"
	"os/signal"
	"strings"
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
	noBrowser := flag.Bool("no-browser", os.Getenv("SSH_CONNECTION") != "" || os.Getenv("SSH_TTY") != "", "print Google sign-in link and paste redirect URL (automatic over SSH)")
	reauth := flag.Bool("reauth", false, "choose a new Google account with -login")
	login := flag.String("login", "", "sign in with a Google Desktop OAuth JSON file")
	noCache := flag.Bool("no-cache", false, "do not read or write the local mail cache")
	worker := flag.String("preview-worker", "", "absolute path to persistent offline HTML helper")
	renderer := flag.String("renderer", "", "absolute path to trusted local HTML helper")
	kitty := flag.Bool("kitty", false, "force Kitty graphics for HTML")
	remote := flag.Bool("remote-images", false, "load remote images on opening a message")
	write := flag.Bool("write", false, "enable mark-read on selection, sending, archive and Trash (default on with -login; -write=false for read-only)")
	privateAlerts := flag.Bool("private-alerts", false, "use generic new-mail alerts without sender or subject")
	flag.Parse()
	if *login != "" {
		explicit := false
		flag.Visit(func(f *flag.Flag) {
			if f.Name == "write" {
				explicit = true
			}
		})
		if !explicit {
			*write = true
		}
	}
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
	if *renderer != "" && !strings.HasPrefix(*renderer, "/") {
		return fmt.Errorf("renderer needs an absolute path")
	}
	app.privateAlerts = *privateAlerts
	app.helper = *renderer
	if *worker != "" {
		if !strings.HasPrefix(*worker, "/") || *renderer == "" {
			return fmt.Errorf("preview worker requires absolute path and -renderer")
		}
		app.worker = &previewWorker{path: *worker}
		defer func() { cancel(); app.worker.close() }()
	}
	app.remote = *remote
	if *live || *login != "" {
		app.model = model{live: true, writable: *write}
		if *login != "" {
			g, err := signIn(ctx, *login, *write, *reauth, *noBrowser)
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
		account, e := app.reader.account(ctx)
		app.account = account
		if e == nil {
			var sigErr error
			app.signature, sigErr = app.reader.signature(ctx, account)
			app.sigFailed = sigErr != nil
		}
		if !*noCache {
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
	options := []tea.ProgramOption{tea.WithContext(ctx)}
	if *kitty {
		options = append(options, tea.WithImageProtocol(tea.ImageProtocolKitty))
	}
	_, err := tea.NewProgram(app, options...).Run()
	return err
}
