package main

import (
	"github.com/rivo/uniseg"
	"strings"
	"time"
)

// Unknown operators remain literal text, including URLs.
func filterToken(token string) (string, string) {
	k, v, _ := strings.Cut(strings.ToLower(token), ":")
	if v != "" {
		switch k {
		case "from", "subject", "account", "after":
			return k, v
		case "is":
			if v == "starred" || v == "unread" {
				return k, v
			}
		case "has":
			if v == "attachment" {
				return k, v
			}
		}
	}
	return "", ""
}
func (m message) matches(q string) bool {
	if q == "" {
		return true
	}
	var plain []string
	for _, token := range strings.Fields(q) {
		k, v := filterToken(token)
		switch k {
		case "from":
			if !strings.Contains(strings.ToLower(m.From+" "+m.Sender), v) {
				return false
			}
		case "subject":
			if !strings.Contains(strings.ToLower(m.Subject), v) {
				return false
			}
		case "account":
			if !strings.Contains(strings.ToLower(m.Account), v) {
				return false
			}
		case "is":
			if v == "starred" && !m.Star || v == "unread" && !m.Unread {
				return false
			}
		case "has":
			if len(m.Files) == 0 {
				return false
			}
		case "after":
			t, err := time.ParseInLocation(time.DateOnly, v, time.Local)
			if err != nil || m.when().Before(t) {
				return false
			}
		default:
			plain = append(plain, token)
		}
	}
	return len(plain) == 0 || strings.Contains(strings.ToLower(m.Subject+" "+m.From+" "+m.Body), strings.Join(plain, " "))
}
func queryBar(q string, w int) string {
	var out strings.Builder
	for _, token := range strings.Split(q, " ") {
		key, _, _ := strings.Cut(token, ":")
		if k, _ := filterToken(strings.TrimSuffix(token, "▏")); k != "" {
			n := min(w, uniseg.StringWidth(key)+1)
			out.WriteString(cell(key+":", n, "key"))
			w -= n
			token = token[len(key)+1:]
		}
		n := min(w, uniseg.StringWidth(token)+1)
		out.WriteString(cell(token, n, "bar"))
		w -= n
	}
	return out.String() + cell("", w, "bar")
}
