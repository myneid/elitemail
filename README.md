# EliteMail

An independent, keyboard-driven Gmail reader for macOS and Linux. MIT licensed.
Early Go preview. No account, browser or network access needed for the demo.

## Build

Use Go 1.26+ and run:

    go test ./...
    go build -o bin/elitemail .
    ./bin/elitemail

Optional: make cross builds static Linux and native macOS binaries for amd64
and arm64. Local binaries are unsigned; this is not a packaged release.

## Keys

- 1–4 or Tab: Primary, Social, Updates, Forums
- j/k: select a message; Enter to read, j/k to scroll, Esc to return
- b: toggle folders on wide screens; f: cycle Inbox, Starred, Unread, All loaded
- /: filter the current view; Enter applies, Esc clears
- q: quit outside search

At fewer than 69 columns, Enter switches from list to reader.
Optional TOML: pass -config PATH with start_tab = 1 and hide_sidebar = false.

## Experimental Gmail reader

With a short-lived Google OAuth access token scoped to gmail.readonly in
ELITEMAIL_ACCESS_TOKEN, use ./bin/elitemail -live. Never paste credentials
into issues, command-line arguments, or committed files. Unset the variable
after use. There is no built-in sign-in or token refresh yet.

This uses Gmail GET requests only. It loads up to eight messages per category.
Counts, filters and folders cover only loaded messages. No sending, marking read,
local database or loading external images. Plain text is preferred; HTML-only
mail shows a snippet. Demo and API tests use synthetic data.

## Roadmap

Interactive OAuth, cached and threaded conversations, full mailbox search,
HTML and link handling, mouse input, accessible themes and signed distribution.
