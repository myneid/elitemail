package main

import (
	"context"
	"errors"
)

// IMAP accounts are recognised and their servers and app password are
// stored, but the client itself is not written yet. Opening one fails
// with a clear reason rather than falling through to the OAuth path and
// complaining about a missing Google client.
//
// When the client lands it implements provider and is constructed here
// from the saved credentials.
func openIMAP(ctx context.Context, r accountRecord) (*mailbox, error) {
	c, ok := credentialsFor(r.Email)
	if !ok {
		return nil, errors.New("no server details saved for " + r.Email)
	}
	if !c.complete() {
		return nil, errors.New("server details for " + r.Email + " are incomplete")
	}
	return nil, errors.New("IMAP support is not finished yet for " + r.Email)
}
