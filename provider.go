package main

import "context"

// provider is everything EliteMail needs from a mail account. Gmail over
// its REST API is one implementation; IMAP with SMTP for sending is the
// next. Each account holds its own provider, so two accounts on different
// protocols can be open at once and a reply always travels back out the
// way its message came in.
//
// Anything protocol-specific belongs behind this interface. Gmail labels,
// search syntax and history cursors must not leak into the model or the
// UI, because IMAP has none of them.
type provider interface {
	// account reports the signed-in address, which is also how EliteMail
	// verifies a restored login is still the account it expects.
	account(ctx context.Context) (string, error)

	// signature is the account's server-side signature. IMAP has no such
	// thing, so an implementation without one returns an empty string and
	// the signature set in account settings is used instead.
	signature(ctx context.Context, account string) (string, error)

	// load fetches the inbox for every tab, sending one batch per tab so a
	// slow tab never blocks the rest.
	load(ctx context.Context, account string, out chan<- batch)

	// labels lists the account's own folders, beyond the standard set.
	labels(ctx context.Context, account string) labelsResult

	// getFolder reads one page of a folder. An empty token starts at the
	// newest message; the returned page carries the token for the next.
	getFolder(ctx context.Context, f folderSpec, token, account string) folderPage

	// category reads one page of an inbox tab. Providers without tabs put
	// everything in the first one.
	category(ctx context.Context, i int, token, account string) folderPage

	// send delivers a composed message.
	send(ctx context.Context, out outgoing) error

	// change archives or trashes a message or a whole thread.
	change(ctx context.Context, id string, thread, trash bool) error

	// markRead clears the unread state of one message.
	markRead(ctx context.Context, id string) error

	// changes reports new mail since a cursor. An empty cursor returns the
	// current position without reporting anything as new, so the first
	// check after start-up stays quiet. The cursor is opaque: Gmail uses a
	// history ID where IMAP would track a UID.
	changes(ctx context.Context, cursor string, previews bool) mailCheck

	// notificationText summarises arrived messages for a new-mail alert.
	notificationText(ctx context.Context, ids []string) string
}

// gmail is the Gmail REST implementation of provider.
var _ provider = gmail{}
