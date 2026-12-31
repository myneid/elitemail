package main

import (
	"context"
	"golang.org/x/net/html"
	"strings"
)

func (g gmail) signature(ctx context.Context, account string) (string, error) {
	return g.loadIdentities(ctx, account, nil)
}
func (g gmail) loadIdentities(ctx context.Context, account string, aliases *[]string) (string, error) {
	var data struct {
		SendAs []struct{ SendAsEmail, Signature, VerificationStatus string }
	}
	if err := g.request(ctx, "settings/sendAs?fields=sendAs(sendAsEmail,signature,verificationStatus)", &data); err != nil {
		return "", err
	}
	if aliases != nil {
		for _, a := range data.SendAs {
			if a.VerificationStatus == "accepted" && !strings.EqualFold(a.SendAsEmail, account) {
				*aliases = append(*aliases, a.SendAsEmail)
			}
		}
	}
	for _, a := range data.SendAs {
		if strings.EqualFold(a.SendAsEmail, account) && account != "" {
			root, err := html.Parse(strings.NewReader(a.Signature))
			if err != nil {
				return "", err
			}
			var b strings.Builder
			var walk func(*html.Node)
			walk = func(n *html.Node) {
				if n.Type == html.TextNode {
					b.WriteString(clean(n.Data))
					return
				}
				if n.Type == html.ElementNode {
					switch n.Data {
					case "style", "script", "head":
						return
					case "br", "div", "p", "tr":
						b.WriteByte('\n')
					}
				}
				for c := n.FirstChild; c != nil; c = c.NextSibling {
					walk(c)
				}
				if n.Type == html.ElementNode && (n.Data == "div" || n.Data == "p" || n.Data == "tr") {
					b.WriteByte('\n')
				}
			}
			walk(root)
			var lines []string
			for _, l := range strings.Split(b.String(), "\n") {
				if l = strings.TrimSpace(l); l != "" {
					lines = append(lines, l)
				}
			}
			return strings.Join(lines, "\n"), nil
		}
	}
	return "", nil
}

// signDraft applies the signature of the draft's own account, swapping out
// any signature left over from a previous From choice.
func (s *screen) signDraft() {
	d := s.draft
	if d == nil {
		return
	}
	if d.footer != "" {
		d.fields[3] = strings.TrimSuffix(d.fields[3], d.footer)
		d.footer = ""
	}
	box := s.inbox(d.account)
	if box == nil {
		d.status = "Account unavailable"
		return
	}
	if sig := box.sig(); sig != "" {
		d.footer = "\n\n" + sig
		d.fields[3] += d.footer
	} else if box.signatureMissing() {
		d.status = "Gmail signature unavailable"
	}
	if d.field == 3 {
		d.pos = min(d.pos, max(0, len(d.fields[3])-len(d.footer)))
	}
}
