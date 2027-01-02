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
	if len(os.Args) > 1 {
		switch os.Args[1] {
		case "mcp":
			return serveMail(os.Stdin, os.Stdout)
		case "query":
			return queryCLI(os.Args[2:])
		}
	}
	saved := flag.Bool("saved", false, "open saved IMAP and Gmail accounts")
	incoming := flag.String("add-imap", "", "register an IMAP email address")
	ih := flag.String("imap-host", "", "IMAP server hostname (TLS port 993)")
	sh := flag.String("smtp-host", "", "SMTP server hostname")
	sp := flag.Int("smtp-port", 587, "SMTP: 587 STARTTLS or 465 implicit TLS")
	live := flag.Bool("live", false, "read Gmail with ELITEMAIL_ACCESS_TOKEN")
	config := flag.String("config", "", "optional TOML settings file")
	noBrowser := flag.Bool("no-browser", os.Getenv("SSH_CONNECTION") != "" || os.Getenv("SSH_TTY") != "", "print Google sign-in link and paste redirect URL (automatic over SSH)")
	reauth := flag.Bool("reauth", false, "sign in again with -login instead of resuming")
	login := flag.String("login", "", "sign in with a Google Desktop OAuth JSON file")
	add := flag.String("add-account", "", "add another Gmail account using a Desktop OAuth JSON file")
	addSaved := flag.Bool("add", false, "add another Gmail account, reusing the saved OAuth client")
	remove := flag.String("remove-account", "", "sign out one account by address")
	list := flag.Bool("accounts", false, "list signed-in accounts and exit")
	noCache := flag.Bool("no-cache", false, "do not read or write the local mail cache")
	worker := flag.String("preview-worker", "", "absolute path to persistent offline HTML helper")
	renderer := flag.String("renderer", "", "absolute path to trusted local HTML helper")
	kitty := flag.Bool("kitty", false, "force Kitty graphics for HTML")
	remote := flag.Bool("remote-images", false, "load remote images on opening a message")
	write := flag.Bool("write", false, "enable mark-read on selection, sending, archive and Trash (default on with -login; -write=false for read-only)")
	privateAlerts := flag.Bool("private-alerts", false, "use generic new-mail alerts without sender or subject")
	flag.Parse()
	if *incoming != "" {
		return registerIMAP(*incoming, *ih, *sh, *sp)
	}
	if *saved || *login != "" || *add != "" || *addSaved {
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
	if *list {
		records, err := loadRegistry()
		if err != nil {
			return err
		}
		fmt.Print(describeAccounts(records))
		return nil
	}
	if *remove != "" {
		gone, err := forgetAccount(*remove)
		if err != nil {
			return err
		}
		if !gone {
			return fmt.Errorf("%s is not signed in", *remove)
		}
		fmt.Fprintf(os.Stderr, "Signed out %s. Its cached mail stays until you delete it.\n", *remove)
		return nil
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
	app.noCache = *noCache
	app.manualAuth = *noBrowser
	app.helper = *renderer
	if *worker != "" {
		if !strings.HasPrefix(*worker, "/") || *renderer == "" {
			return fmt.Errorf("preview worker requires absolute path and -renderer")
		}
		app.worker = &previewWorker{path: *worker}
		defer func() { cancel(); app.worker.close() }()
	}
	app.remote = *remote
	if *saved || *live || *login != "" || *add != "" || *addSaved {
		app.model = model{live: true, writable: *write}
		boxes, err := openMailboxes(ctx, *login, *add, *addSaved, *reauth, *write, *noCache, *noBrowser, *saved)
		if err != nil {
			return err
		}
		app.boxes = boxes
		for _, b := range boxes {
			if b.store == nil {
				app.cacheError = app.cacheError || !*noCache
				continue
			}
			defer b.store.db.Close()
			if b.store.restore(&app.model, b.email) != nil {
				app.cacheError = true
			}
		}
	}
	app.hidden = opts.Hide
	app.tab = max(0, min(3, opts.Tab-1))
	options := []tea.ProgramOption{tea.WithContext(ctx)}
	if *kitty {
		options = append(options, tea.WithImageProtocol(tea.ImageProtocolKitty))
	}
	if app.live {
		defer fmt.Print(primaryPacket(os.Getenv("TMUX") != "", 0))
	}
	_, err := tea.NewProgram(app, options...).Run()
	return err
}

// openMailboxes resolves every account EliteMail should open this run.
func openMailboxes(ctx context.Context, login, add string, addSaved, reauth, write, noCache, manual, saved bool) ([]*mailbox, error) {
	if !saved && login == "" && add == "" && !addSaved {
		token := os.Getenv("ELITEMAIL_ACCESS_TOKEN")
		if token == "" {
			return nil, fmt.Errorf("use -login PATH or set ELITEMAIL_ACCESS_TOKEN")
		}
		b := &mailbox{g: newGmail(token), write: write}
		if err := prepareAccount(ctx, b, noCache); err != nil && b.email == "" {
			return nil, err
		}
		labelAccounts([]*mailbox{b})
		return []*mailbox{b}, nil
	}
	records, err := loadRegistry()
	if err != nil {
		return nil, err
	}
	// -add-account and -add always ask Google for another account; -add
	// reuses the client EliteMail already remembers.
	if add != "" || addSaved {
		if _, err := addAccount(ctx, add, write, manual); err != nil {
			return nil, err
		}
		if records, err = loadRegistry(); err != nil {
			return nil, err
		}
	}
	if login != "" {
		known := false
		for _, r := range records {
			if r.Client == absPath(login) && r.Scope == scopeFor(write) {
				known = true
			}
		}
		if reauth || !known {
			// Adopt an existing single-account session before asking Google.
			if !reauth && len(records) == 0 {
				if b, e := adoptLegacy(ctx, login, write); e == nil && b != nil {
					records, err = loadRegistry()
					if err != nil {
						return nil, err
					}
				}
			}
			if len(records) == 0 || reauth {
				if _, err := addAccount(ctx, login, write, manual); err != nil {
					return nil, err
				}
				if records, err = loadRegistry(); err != nil {
					return nil, err
				}
			}
		}
	}
	if len(records) == 0 {
		return nil, fmt.Errorf("no accounts saved; use -add-imap or -add-account")
	}
	boxes, failures := openAccounts(ctx, records)
	for _, f := range failures {
		fmt.Fprintln(os.Stderr, "Skipping account:", f)
	}
	if len(boxes) == 0 {
		return nil, fmt.Errorf("could not open any saved accounts")
	}
	for _, b := range boxes {
		b.write = write
		b.applySettings(recordFor(records, b.email))
		if err := prepareAccount(ctx, b, noCache); err != nil {
			fmt.Fprintln(os.Stderr, "Account setup incomplete:", b.email, err)
		}
	}
	labelAccounts(boxes)
	return boxes, nil
}
