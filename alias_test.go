package main

import (
	"encoding/base64"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestVerifiedReplyAlias(t *testing.T) {
	g := newGmail("mock")
	g.client.Transport = fake(func(r *http.Request) (*http.Response, error) {
		if !strings.Contains(r.URL.Query().Get("fields"), "verificationStatus") {
			t.Fatal("missing verification status")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"sendAs":[{"sendAsEmail":"me@example.org","signature":"Hi"},{"sendAsEmail":"alias@example.org","verificationStatus":"accepted"},{"sendAsEmail":"pending@example.org","verificationStatus":"pending"}]}`))}, nil
	})
	var aliases []string
	me := "me@example.org"
	if sig, e := g.loadIdentities(t.Context(), me, &aliases); e != nil || sig != "Hi" || len(aliases) != 1 {
		t.Fatal(sig, e, aliases)
	}
	m := sampleReply()
	m.To = "My Name <ALIAS@example.org>, bob@example.org"
	m.Cc = "me@example.org, alias@example.org, ann@example.org"
	for _, all := range []bool{true, false} {
		d, e := replyDraft(m, me, all, aliases...)
		if e != nil || d.account != me || d.fromAddress() != "alias@example.org" {
			t.Fatal(d, e)
		}
		want := ""
		if all {
			want = "<bob@example.org>, <ann@example.org>"
		}
		if d.fields[1] != want {
			t.Fatal(d.fields)
		}
		d.fields[3] = "reply"
		out, e := d.encode(d.fromAddress())
		raw, _ := base64.RawURLEncoding.DecodeString(out.Raw)
		if e != nil || !strings.HasPrefix(string(raw), "From: <alias@example.org>\r\n") {
			t.Fatal(e, string(raw))
		}
	}
	m.To = "pending@example.org"
	m.Cc = ""
	if replyAlias(m, me, aliases) != "" {
		t.Fatal("pending identity")
	}
	m.Cc = "alias@example.org"
	if replyAlias(m, me, aliases) == "" {
		t.Fatal("Cc identity")
	}
}
