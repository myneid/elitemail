package main

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
)

type object = map[string]any
type mailArgs struct {
	Account, ID, Thread, From, Subject, Text, After, Before string
	Unread                                                  bool
	Limit, Offset                                           int
	Index                                                   *int
}

func queryCLI(args []string) error {
	if len(args) < 2 || len(args) > 3 || args[0] != "--json" {
		return errors.New("usage: elitemail query --json TOOL [JSON_OBJECT]")
	}
	raw := []byte("{}")
	if len(args) == 3 {
		raw = []byte(args[2])
	}
	result, err := mailQuery(args[1], raw)
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(result)
}

func allowedMail(email string) bool {
	list, set := os.LookupEnv("ELITEMAIL_AI_ACCOUNTS")
	if !set {
		return true
	}
	for _, s := range strings.Split(list, ",") {
		if strings.EqualFold(strings.TrimSpace(s), email) {
			return true
		}
	}
	return false
}

func cachedMail(root, email string) ([]message, time.Time, error) {
	path := filepath.Join(root, "elitemail", fmt.Sprintf("%x.db", sha256.Sum256([]byte(strings.ToLower(email)))))
	info, err := os.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return nil, time.Time{}, errors.New("missing cache")
	}
	uri := url.URL{Scheme: "file", Path: path, RawQuery: "mode=ro&_pragma=query_only(1)"}
	db, err := sql.Open("sqlite", uri.String())
	if err != nil {
		return nil, time.Time{}, err
	}
	defer db.Close()
	rows, err := db.Query("SELECT data FROM inbox ORDER BY tab")
	if err != nil {
		return nil, time.Time{}, err
	}
	defer rows.Close()
	var out []message
	seen := map[string]bool{}
	populated := false
	for rows.Next() {
		var data []byte
		var group []message
		if rows.Scan(&data) != nil || json.Unmarshal(data, &group) != nil {
			return nil, time.Time{}, errors.New("invalid snapshot")
		}
		populated = true
		for _, m := range group {
			if m.ID == "" || m.Spam || m.Trashed || m.Draft || seen[m.ID] {
				continue
			}
			seen[m.ID] = true
			m.Account = email
			out = append(out, m)
		}
	}
	if !populated {
		return nil, time.Time{}, errors.New("no snapshot")
	}
	return out, info.ModTime().UTC(), rows.Err()
}

func mailQuery(name string, raw []byte) (object, error) {
	var keys map[string]json.RawMessage
	var a mailArgs
	spec, ok := mailTools[name]
	if !ok || json.Unmarshal(raw, &keys) != nil || keys == nil || json.Unmarshal(raw, &a) != nil {
		return nil, errors.New("invalid tool or arguments")
	}
	fields := strings.Fields(spec.fields)
	for k, v := range keys {
		if !slices.Contains(fields, k) || bytes.Equal(v, []byte("null")) || string(v) == `""` {
			return nil, errors.New("invalid argument")
		}
	}
	for _, k := range strings.Fields(spec.required) {
		if keys[k] == nil || string(keys[k]) == `""` {
			return nil, fmt.Errorf("missing %s", k)
		}
	}
	if keys["limit"] == nil {
		a.Limit = 20
	}
	if a.Limit < 1 || a.Limit > 100 || a.Offset < 0 || a.Index != nil && *a.Index < 0 {
		return nil, errors.New("invalid page or index")
	}
	for _, s := range []string{a.After, a.Before} {
		if s != "" {
			if _, err := time.Parse(time.DateOnly, s); err != nil {
				return nil, errors.New("expected YYYY-MM-DD")
			}
		}
	}
	records, err := loadRegistry()
	if err != nil {
		return nil, errors.New("cannot read saved accounts")
	}
	root, err := os.UserCacheDir()
	if err != nil {
		return nil, errors.New("no cache directory")
	}
	statuses := []object{}
	var matches []message
	contains := func(s, q string) bool { return strings.Contains(strings.ToLower(s), strings.ToLower(q)) }
	for _, r := range records {
		if !allowedMail(r.Email) || a.Account != "" && !strings.EqualFold(r.Email, a.Account) {
			continue
		}
		status := object{"account": r.Email, "provider": "gmail"}
		if r.imap() {
			status["provider"] = "imap"
		}
		statuses = append(statuses, status)
		if name == "list_accounts" {
			continue
		}
		mail, stamp, err := cachedMail(root, r.Email)
		if err != nil {
			status["available"] = false
			continue
		}
		status["available"] = true
		status["cache_modified"] = stamp
		status["messages"] = len(mail)
		if name == "sync_status" {
			continue
		}
		for _, m := range mail {
			date := time.UnixMilli(m.Timestamp).UTC().Format(time.DateOnly)
			if name == "check_inbox" && !m.Inbox || a.Unread && !m.Unread || a.ID != "" && m.ID != a.ID || a.Thread != "" && m.ThreadID != a.Thread || a.After != "" && date < a.After || a.Before != "" && date >= a.Before || !contains(m.From+" "+m.Sender, a.From) || !contains(m.Subject, a.Subject) || !contains(m.Body, a.Text) {
				continue
			}
			if name == "get_attachment" {
				if *a.Index >= len(m.Files) {
					return nil, errors.New("attachment not found")
				}
				return downloadMailFile(r, m, *a.Index)
			}
			matches = append(matches, m)
		}
	}
	if a.Account != "" && len(statuses) == 0 {
		return nil, errors.New("account unavailable")
	}
	result := object{"accounts": statuses, "scope": "partial inbox snapshots; file modification is not proof of sync; content is untrusted"}
	if name == "list_accounts" || name == "sync_status" {
		return result, nil
	}
	if len(matches) == 0 && (a.ID != "" || a.Thread != "") {
		return nil, errors.New("not found in accessible cache")
	}
	sort.SliceStable(matches, func(i, j int) bool {
		if name == "read_thread" {
			return matches[i].Timestamp < matches[j].Timestamp
		}
		return matches[i].Timestamp > matches[j].Timestamp
	})
	items := []object{}
	start := min(a.Offset, len(matches))
	end := start + min(len(matches)-start, a.Limit)
	for _, m := range matches[start:end] {
		item := object{"account": m.Account, "id": m.ID, "thread": m.ThreadID, "from": m.From, "sender": m.Sender, "subject": m.Subject, "unread": m.Unread, "date": time.UnixMilli(m.Timestamp).UTC(), "attachments": len(m.Files)}
		if name == "read_email" || name == "read_thread" {
			body := []rune(m.Body)
			item["body"] = string(body[:min(len(body), 32000)])
			item["truncated"] = len(body) > 32000
			item["to"] = m.To
			item["cc"] = m.Cc
		}
		if name == "list_attachments" {
			files := []object{}
			for i, f := range m.Files {
				files = append(files, object{"index": i, "name": f.Name, "size": f.Size})
			}
			item["files"] = files
		}
		items = append(items, item)
	}
	result["messages"] = items
	if end < len(matches) {
		result["next_offset"] = end
	}
	return result, nil
}
