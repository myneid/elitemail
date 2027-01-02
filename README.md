# EliteMail

An independent, keyboard-driven Gmail and IMAP client for macOS and Linux. MIT licensed.
Early Go preview. No account, browser or network access needed for the demo.

## Build

Use Go 1.26+ and run:

    go test ./...
    go build -o bin/elitemail .
    ./bin/elitemail

Optional: make cross builds static Linux and native macOS binaries for amd64
and arm64. Local binaries are unsigned; this is not a packaged release.

## IMAP and SMTP (preview)

Use your provider's actual hostnames. The terminal prompts for one app password
without echoing it. Both servers use your full email address as the username.

    ./bin/elitemail -add-imap me@example.org -imap-host imap.example.org -smtp-host smtp.example.org
    ./bin/elitemail -saved -write=false

Registration saves locally without testing the login. Run with `-saved` to
open all registered accounts with writes enabled where permitted. IMAP uses
TLS on 993. SMTP uses STARTTLS on 587 or implicit TLS with `-smtp-port 465`
and AUTH PLAIN inside TLS. Passwords are **plaintext** in credentials.json
(mode 0600) under the elitemail user config directory. Protect backups too.

IMAP inbox messages appear individually in Primary, 25 per page. Previews
use the first 1 MiB of each message. Starred and Unread filter the inbox.
Browse other mailboxes by name. Archive and Trash require server MOVE support
and matching folders. Gmail-only categories and conversation grouping are
not available for IMAP. SMTP does not append a separate Sent copy; whether
one appears depends on your provider.

## Conversations

Gmail thread IDs group related replies into one row. A count appears beside
the participants. The newest message opens first; click a collapsed header or
use [ for older and ] for newer replies. Search includes earlier messages.
Live lists load up to 50 conversations per page. Scroll down or use j or Down
to load more automatically near the bottom. Use n to page manually, including
when filtering loaded mail.
Unread badges count loaded conversations, not individual replies. Archive and
Trash target the whole thread when you select a list row. Select an individual reply with a click or [ / ] to act on just that message. Click the list row again to return to thread mode. Try “Review notes” in the offline demo.

## Inbox and local search

At 34 or more rows, the list groups messages by local calendar day or week.
Lists at least 36 columns wide also show snippets at that height. Press
**D** to toggle compact rows without badges or snippets. Press **Z** to
fold or expand quoted lines starting with > in the plain-text reader.

Press / and type a query such as `from:nina account:work has:attachment`
or `subject:invoice is:unread after:2026-12-01`. Filters take one word each;
`is:starred` also works. The date includes the specified local day. All
terms must match the same reply. Search only covers loaded messages in
the current view. Attachment names come from available MIME metadata;
IMAP previews can stop before later attachments. No files are downloaded
on demand by this feature.

## Keys

- 1–4 or Tab: Primary, Social, Updates, Forums
- H (Shift+h): toggle all headers for the focused message. Scroll with j/k. Press H again to restore the body.
- In write mode, selecting or opening a message marks that message alone as read. Passive previews and refreshes do not. Use -write=false for read-only login.
- j/k or arrow keys: select a message; Enter to read, j/k to scroll, Esc to return
- b: toggle folders on wide screens; f: cycle folders. Live mode includes All Mail, Sent, Trash and custom Gmail labels. Click All Tags or press t to expand custom labels. Scroll over the sidebar to reveal more. Press w for a full-width reader; Esc returns to the list.
- /: filter the current view; Enter applies, Esc clears
- Click a tab, folder or message to select it. Scroll over the list or reader.
- R: refresh categories or the selected folder; n: next page; 0: combined Inbox. New mail checks run every 30 seconds. Lists also refresh every five minutes when at the top and not reading, searching or editing.
- m: next account; Alt+0–9: jump to an account, where Alt+0 is every account merged
- , (comma): open account settings; Esc or , closes it
- q: quit outside search

At fewer than 69 columns, Enter switches from list to reader.
Optional TOML: pass -config PATH with start_tab = 1 and hide_sidebar = false.

## Accounts

EliteMail signs in to several Gmail accounts at once. Each keeps its own
refresh token, cache, folders and paging state; nothing is shared. The
sidebar lists every account above the folders, plus **All accounts** for a
merged view. Press m to step through them or Alt+0–9 to jump, where Alt+0
is the merged view. While accounts are mixed, each row and the reader show
which account a message arrived on.

Replies are pinned to the account that received the message: the From
header names that account and the signature is that account's. Ctrl+F in a
new message cycles the From address; a reply keeps its account.

### Settings

Press `,` or click **⚙ Settings** in the sidebar for the account modal. It
is the only place accounts change while EliteMail is running, and every
edit is written to the account list on disk.

- ↑↓ select, Enter edit, a add, x sign out, Esc close.
- **Add** signs in with Google. Pick read-only or read + write and press
  Enter; EliteMail reuses the OAuth client it is already set up with, so
  there is no file to find. If the browser does not open, the modal shows
  the link to use. Esc cancels, and Ctrl+O signs in through a different
  OAuth client. Only a first run has to name a client JSON file, after
  which it is remembered. Adding an account over SSH needs `-add` with
  `-no-browser`, because that flow reads the pasted redirect from the
  terminal.
- **Shown as** renames the account in the sidebar and in message tags. Left
  empty it falls back to the part of the address before the @, using the
  whole address when two accounts would otherwise look the same.
- **Signature** replaces the signature Gmail reports for that address. Left
  empty EliteMail uses Gmail's. It applies to new mail and replies sent
  from that account.
- **Ctrl+U** re-runs Google consent for the selected account, which is the
  only way to change the access it granted. The label and signature are
  kept and the mail on screen stays put.
- **x** signs an account out: its saved login is removed from this machine
  and its mail leaves the view. Cached mail stays on disk until deleted.
  The last open account cannot be signed out from inside the app.

The same operations are available before start-up: `-add` adds an account
with the remembered client, `-add-account PATH` adds one through a specific
client JSON file, `-remove-account ADDRESS` signs one out and `-accounts`
lists them.

EliteMail stores the Desktop OAuth client in `elitemail/clients.json` under
the OS user config directory, privately (0600), alongside the refresh
tokens. It holds a client secret, so protect that directory like a
password. Remembering it is also why a saved login keeps working after the
downloaded client JSON is moved or deleted.

## Experimental Gmail reader

Use a Google OAuth **Desktop** client JSON file kept outside the repository.
On a computer with a browser, run:

    ./bin/elitemail -login /path/to/desktop-client.json

The app opens the system browser and receives the authorization code on a
temporary loopback listener. Use the browser on that machine for automatic completion. Desktop login defaults to gmail.modify for sending, archive and Trash. Use -write=false for gmail.readonly. EliteMail saves only the refresh token in a private plaintext file (0600) under the OS user config directory in elitemail/sessions, separately per client path, client ID and scope. Protect this directory like a password. Use -reauth with -login to replace the saved login or switch accounts. The Desktop OAuth client itself is remembered in elitemail/clients.json, also 0600, so later accounts need no client file and a saved login survives that file being moved.
Over SSH (automatic), or with `-login PATH -no-browser`, open the printed link
on a trusted device. After consent, the browser should fail to connect to
127.0.0.1. Copy the entire URL from its address bar into EliteMail and press
Enter within three minutes. The terminal hides the paste. Keep both links
private. Use `-no-browser=false` to request normal local login over SSH.
Saved sessions still resume unless you add `-reauth`.

For a headless host, an existing short-lived Gmail read-only OAuth token in
ELITEMAIL_ACCESS_TOKEN also works with ./bin/elitemail -live. Avoid pasting
credentials in shell history, screenshots or issue reports.

By default live mode writes **unencrypted message bodies and metadata**
to a per-account SQLite database under the OS user cache directory in
elitemail/. Use -no-cache to skip disk reads and writes, including on shared
machines. This does not erase previous cache files. Sign-in and a profile
lookup precede cache loading; this is not an offline login. After loading
cached rows the app refreshes in the background. A failed category keeps
its last good snapshot. Demo mode does not read this cache.

By default the Gmail adapter uses GET only, up to eight conversations per category.

### Optional actions

Run with -login PATH for write access. The first time, Google may ask for consent.
Token-only -live stays read-only by default. With -live -write the supplied token must already have that permission.

- a or the Archive button removes INBOX from the selection. Archived mail remains in All Mail.
- d or the Trash button asks before moving the selected thread or message to Trash. Press y to confirm or Esc to cancel.
- No permanent delete. Thread actions are blocked if a loaded member is a draft or trashed.
- Trash and Archive work while mail syncs or folders load. Messages move only after the server confirms the action.

Inbox counts cover loaded messages. Other folders fetch their own pages of eight. Search filters the loaded view. External images are off by default. HTML-only messages show
snippets unless a renderer is configured.

## Optional HTML preview

Pass -renderer /absolute/path/to/helper to enable a trusted local renderer.
The helper receives private HTML on stdin. The one-shot helper is not bundled.
Its arguments are width and height in cells, zero-based page, and a 0/1
remote-image flag. It returns JSON with a base64 PNG, Last (zero-based),
Loaded (image count), optional Rows (rendered height in terminal cells, up to 100 for scrolling), and Links (URL, Label and Boxes of [left,top,right,bottom]
in page-relative cells). Use -kitty to force Kitty graphics.
Remote images require -remote-images or I and opening a message; image
requests can reveal that you opened it. Use a helper that enforces this policy.

Optional macOS acceleration: build with
`swiftc -O renderer/Preview.swift -o renderer/preview-webkit` and supply
`-preview-worker "$PWD/renderer/preview-worker"` alongside `-renderer`.
The bridge requires Homebrew Python and the existing Posttab richmail,
mailimages and maillinks modules in ~/dev/posttab. It receives private HTML
over stdin, renders offline only, and warms up to two neighboring messages
in each direction. Remote images and fallback use the one-shot helper.
Preview cache: up to 16 entries or 96 MiB of estimated image and HTML data.
Set ELITEMAIL_TEST_WORKER and ELITEMAIL_TEST_RENDERER to absolute helper
paths to exercise both renderers in Go tests.

- h: switch between text and HTML; Enter then j/k: scroll HTML; PgUp/PgDown move by a screen
- Click a link or press l to inspect the destination, j/k to change selection,
  Enter to open in the host browser, Esc to cancel.

## Roadmap

Full mailbox search, bundled cross-platform HTML rendering,
accessible themes and signed distribution.

## New mail

While running in live mode, EliteMail checks Gmail history every 30 seconds
(backing off on errors). Startup establishes a silent baseline. A batch of
new incoming inbox messages triggers one OSC 7501 status notification,
then clears only the EliteMail status. The terminal controls notification
delivery. Previews include sender and subject for up to three arrivals, newest first.
Only headers are fetched for notifications, never message bodies. Previews may
appear on a lock screen. Use -private-alerts to skip header lookups and emit
only "New mail". The app never contacts a notification relay directly.
Inside tmux, OSC forwarding requires passthrough and an attached terminal.

### Writing mail

Press **c** to compose. Press **r** in the list or reader to start Reply All.
**Ctrl+R** toggles between Reply and Reply All while editing. Each mode
remembers its own To/Cc edits. **Enter** in the reader also starts Reply All. Use **[** or **]** to select a message first.
Reply honors Reply-To. Reply All adds the other To/Cc addresses in Cc,
excluding your signed-in address and duplicates. Check any aliases yourself.

Tab / Shift+Tab moves between To, Cc, Subject and the plain-text body.
In To or Cc, type part of a name or email. Use ↑/↓ to choose, Enter or Tab
to insert, or Esc to hide suggestions. Separate addresses with commas.
Suggestions learn from incoming senders and sent To/Cc recipients loaded
for the From account, including successful sends. Open Sent and page back
to learn older contacts. Names and addresses stay in the local account
cache (memory only with -no-cache). No directory or server lookup. Esc cancels; confirm with y to discard edits.
Drafts live in memory only and are lost on exit. In writable sessions,
Ctrl+S reviews the outgoing message, arrows scroll, Esc returns to editing,
and **y** confirms sending. Changing the reply subject starts a new thread.

### Primary unread count
Live sessions send a silent OSC 7501 extension on the first complete total,
on changes, on the first complete poll at least a minute after the last
update, and with zero on normal exit. Repeating unchanged totals repairs
missed badges without extra mail requests or arrival alerts:
`state=count:id=elitemail-primary:app=EliteMail:count=12`.
The total counts messages, not threads, across all open accounts: Gmail
`in:inbox category:primary is:unread` and IMAP INBOX UNSEEN. Counts follow
mail polls, not the visible page. Failed checks retain the last displayed
total. The Primary tab uses the same live message count for the selected
accounts, falling back to loaded threads until a complete count is ready.
Ordinary arrival alerts are unchanged. Start a compatible StageManager
listener in the trusted mail pane before launching EliteMail.

### Wink mail actions
A single identified arrival with previews and write access can include
`actions=archive,delete:reply=<nonce>` in its OSC 7501 done packet. The local
Wink client sends A (archive) or D (move to Trash) to a one-shot Unix socket
in the private `~/.elitemail-alerts` directory. The first reply within five minutes
targets the original account and message, never a thread or the current row.
Keep EliteMail running. Multi-message and private alerts remain informational.
Older terminals can ignore these fields. No keyboard input is used.

## Read-only assistant tools

Build with `go build -o elitemail-ai .` and put the binary on PATH. Use
the same OS user as EliteMail. Sign in and sync in the regular UI first.
The normal binary also accepts these subcommands as its first argument.

```sh
elitemail-ai query --json list_accounts
elitemail-ai query --json sync_status
elitemail-ai query --json check_inbox '{"unread":true,"limit":5}'
elitemail-ai query --json search_email '{"subject":"invoice","after":"2026-01-01"}'
```

Copy [skills/elitemail](skills/elitemail/SKILL.md) into a compatible skill
directory (e.g. an OpenClaw workspace's skills/ or ~/.claude/skills/).
The skill describes all eight tools. For local stdio MCP clients such as
Claude Desktop, adapt this example to your client and restart the client:

```json
{"mcpServers":{"elitemail":{
  "command":"/absolute/path/to/elitemail-ai",
  "args":["mcp"],
  "env":{"ELITEMAIL_AI_ACCOUNTS":"me@example.org"}
}}}
```

A hosted assistant such as ChatGPT needs a compatible local runtime or
separately secured connector. This is not an HTTP service. Don't publish
a raw stdio bridge. The skill alone does not grant access to your Mac.

- The comma-separated account allowlist defaults to all saved accounts;
  an explicitly empty value allows none. This limits the process, not a
  client with independent shell access. Use trusted clients only: returned
  content may reach their model provider.
- Reads open SQLite in read-only mode. Snapshots can be stale or partial,
  include earlier replies, and exclude drafts, spam and trash. No HTML
  rendering. Plain bodies may be snippets and are capped at 32,000
  characters per message. Cache mtime includes unrelated database writes.
- Only get_attachment can contact providers. It fails closed unless the
  operator sets ELITEMAIL_AI_DOWNLOADS=1 at launch. This permits client-
  initiated downloads without a second prompt; require client approval.
  Uses existing login (may refresh tokens), Gmail GET or IMAP read-only
  selection and BODY.PEEK. Returns base64, never writes attachments.
  Limit: 1 MiB decoded, IMAP source message up to 4 MiB; only attachments
  visible in cached metadata are addressable. IMAP size 0 may mean unknown.
