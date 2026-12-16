package main

import (
	"context"
	"golang.org/x/net/html"
	"strings"
)

func (g gmail) signature(ctx context.Context, account string) (string, error) {
	var data struct {
		SendAs []struct{ SendAsEmail, Signature string }
	}
	if err := g.request(ctx, "settings/sendAs?fields=sendAs(sendAsEmail,signature)", &data); err != nil {
		return "", err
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
func (s *screen) signDraft() {
	if s.sigFailed {
		s.draft.status = "Gmail signature unavailable"
		return
	}
	if s.signature != "" {
		s.draft.footer = "\n\n" + s.signature
		s.draft.fields[3] = s.draft.footer
	}
}
