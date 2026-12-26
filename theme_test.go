package main

import (
	"github.com/charmbracelet/x/ansi"
	"strings"
	"testing"
)

func TestInboxTheme(t *testing.T) {
	m := demo()
	for _, w := range []int{32, 59, 69, 100, 124} {
		for i := range tabs {
			m.tab = i
			view := m.view(w, 19)
			for _, line := range strings.Split(view, "\r\n") {
				if ansi.StringWidth(line) != w {
					t.Fatalf("tab %d width %d: %s", i, w, ansi.Strip(line))
				}
			}
			if !strings.Contains(view, "●") && i == 0 {
				t.Fatal("missing unread marker")
			}
		}
	}
	v := message{Star: true, Unread: true, From: strings.Repeat("海", 50)}
	for _, selected := range []bool{false, true} {
		row := senderRow(v, 26, selected)
		if ansi.StringWidth(row) != 26 || !strings.HasSuffix(ansi.Strip(row), "★ ") || !strings.Contains(row, "●") {
			t.Fatal(row)
		}
	}
}

func TestShortcutBarClipsWholeGroups(t *testing.T) {
	got := shortcutBar(" j/k mail  Enter read", 16)
	if ansi.Strip(got) != " j/k mail       " {
		t.Fatal(got)
	}
	if paint("key", "j/k") == paint("bar", "j/k") {
		t.Fatal("shortcut keys lost their accent")
	}
}
