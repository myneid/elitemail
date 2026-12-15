package main

import (
	"bufio"
	"context"
	"flag"
	"fmt"
	"github.com/BurntSushi/toml"
	"golang.org/x/term"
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
	updates := make(chan batch, 4)
	token := os.Getenv("ELITEMAIL_ACCESS_TOKEN")
	if *live {
		if token == "" {
			return fmt.Errorf("set ELITEMAIL_ACCESS_TOKEN to a Gmail read-only OAuth access token")
		}
		m = model{live: true, pending: [4]bool{true, true, true, true}}
	}
	m.hidden = opts.Hide
	m.tab = max(0, min(3, opts.Tab-1))
	if !term.IsTerminal(1) {
		return fmt.Errorf("interactive terminal required")
	}
	old, e := term.MakeRaw(0)
	if e != nil {
		return e
	}
	defer term.Restore(0, old)
	fmt.Print("\x1b[?1049h\x1b[?25l")
	defer fmt.Print("\x1b[?25h\x1b[?1049l")
	if *live {
		go newGmail(token).load(ctx, updates)
	}
	resize := make(chan os.Signal, 1)
	signal.Notify(resize, syscall.SIGWINCH)
	defer signal.Stop(resize)
	keys := make(chan rune)
	go func() {
		defer close(keys)
		r := bufio.NewReader(os.Stdin)
		for {
			k, _, e := r.ReadRune()
			if e != nil {
				return
			}
			keys <- k
		}
	}()
	for {
		w, h, e := term.GetSize(1)
		if e != nil {
			return e
		}
		fmt.Print(m.view(w, h))
		select {
		case <-ctx.Done():
			return nil
		case <-resize:
		case b := <-updates:
			m.pending[b.tab] = false
			m.errors[b.tab] = b.err
			m.mail = append(m.mail, b.mail...)
		case k, ok := <-keys:
			if !ok || m.key(k) {
				return nil
			}
		}
	}
}
