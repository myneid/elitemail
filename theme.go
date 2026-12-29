package main

import (
	"strings"

	lip "charm.land/lipgloss/v2"
	"github.com/rivo/uniseg"
)

const (
	paper  = "#101421"
	rail   = "#191E32"
	listBG = "#141A2B"
	focus  = "#303B61"
	chrome = "#202740"
	ink    = "#E7ECFA"
	soft   = "#AAB7D2"
	mint   = "#63E6C5"
	iris   = "#BCA5FF"
	honey  = "#FFD17A"
	coral  = "#FF98AB"
	sky    = "#83CEFF"
)

var tabColors = [4]string{"primary", "social", "updates", "forums"}

func tone(fg, bg string, bold bool) lip.Style {
	return lip.NewStyle().Foreground(lip.Color(fg)).Background(lip.Color(bg)).Bold(bold)
}

var palette = func() map[string]lip.Style {
	p := map[string]lip.Style{
		active: tone(paper, mint, true), accent: tone(mint, paper, true), muted: tone(soft, paper, false),
		"37": tone(ink, paper, false), "1;97": tone(ink, paper, true), "33": tone(honey, paper, true),
		"97;44": tone("#D5DEFD", focus, false), "1;97;44": tone("#FFFFFF", focus, true),
		"brand": tone(paper, iris, true), "bar": tone(ink, chrome, false), "scope": tone(iris, chrome, true),
		"side": tone("#C5CEE6", rail, false), "sideHead": tone(iris, rail, true), "sideOn": tone(mint, "#213D46", true),
		"starSide": tone(honey, rail, false), "unreadSide": tone(mint, rail, false), "trashSide": tone(coral, rail, false), "settings": tone(sky, rail, false),
		"listBold": tone(ink, listBG, true), "list": tone(ink, listBG, false), "listHead": tone(sky, listBG, true), "summary": tone(soft, listBG, false),
		"unread": tone(mint, listBG, true), "unreadOn": tone(mint, focus, true),
		"star": tone(honey, listBG, true), "starOn": tone(honey, focus, true),
		"tag": tone(iris, listBG, false), "tagOn": tone("#E1CBFF", focus, true),
		"readerTag": tone(iris, paper, true), "subject": tone(honey, paper, true), "sender": tone(mint, paper, true),
		"rule": tone("#3B4869", paper, false), "link": tone(sky, paper, false), "quote": tone(soft, paper, false),
		"key": tone(mint, chrome, true), "warning": tone(paper, coral, true),
	}
	for i, c := range []string{mint, iris, honey, coral} {
		p[tabColors[i]] = tone(c, rail, true)
		p[tabColors[i]+"-on"] = tone(paper, c, true)
	}
	return p
}()

func paint(style, text string) string { return palette[style].Render(text) }

// Reserve the star column before clipping long sender names.
func senderRow(v message, w int, selected bool) string {
	marker, name, dot, star := "   ", "list", "unread", "star"
	if v.Unread {
		marker = " ● "
		name = "unread"
	}
	if selected {
		name, dot, star = "1;97;44", "unreadOn", "starOn"
		if !v.Unread {
			marker = " ▸ "
		}
	}
	tail := ""
	if v.Star {
		tail = cell("★ ", 2, star)
		w -= 2
	}
	return cell(marker, 3, dot) + cell(v.participants(), w-3, name) + tail
}

// Keep whole shortcuts on narrow terminals. Double spaces separate groups.
func shortcutBar(hint string, w int) string {
	var out strings.Builder
	for _, group := range strings.Split(strings.TrimSpace(hint), "  ") {
		group = strings.TrimSpace(group)
		if group == "" {
			continue
		}
		n := uniseg.StringWidth(group)
		if n+1 > w {
			break
		}
		key, label, _ := strings.Cut(group, " ")
		out.WriteString(paint("key", " "+key))
		if label != "" {
			out.WriteString(paint("bar", " "+label))
		}
		w -= n + 1
		if w > 0 {
			out.WriteString(paint("bar", " "))
			w--
		}
	}
	return out.String() + cell("", w, "bar")
}
