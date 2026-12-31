package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	_ "modernc.org/sqlite"
	"os"
	"path/filepath"
	"strings"
)

type snapshot struct{ db *sql.DB }

func openStore(root, account string) (*snapshot, error) {
	if account == "" {
		return nil, errors.New("missing cache account")
	}
	dir := filepath.Join(root, "elitemail")
	if err := os.MkdirAll(dir, 0700); err != nil {
		return nil, err
	}
	st, err := os.Lstat(dir)
	if err != nil || !st.IsDir() || st.Mode().Perm()&0077 != 0 {
		return nil, errors.New("cache directory must be private")
	}
	name := fmt.Sprintf("%x.db", sha256.Sum256([]byte(strings.ToLower(account))))
	path := filepath.Join(dir, name)
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0600)
	if err != nil {
		return nil, err
	}
	f.Close()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if _, err = db.Exec("CREATE TABLE IF NOT EXISTS inbox(tab INTEGER PRIMARY KEY, data BLOB NOT NULL); CREATE TABLE IF NOT EXISTS contacts(address TEXT PRIMARY KEY COLLATE NOCASE,name TEXT NOT NULL,sent INTEGER NOT NULL,recent INTEGER NOT NULL)"); err != nil {
		db.Close()
		return nil, err
	}
	return &snapshot{db}, nil
}
func (s *snapshot) save(b batch) error {
	if b.err != nil {
		return b.err
	}
	data, err := json.Marshal(b.mail)
	if err != nil {
		return err
	}
	_, err = s.db.Exec("INSERT OR REPLACE INTO inbox(tab,data) VALUES (?,?)", b.tab, data)
	return err
}

// restore reloads one account's cached inbox and stamps every message with
// the account it belongs to.
func (s *snapshot) restore(m *model, account string) error {
	rows, err := s.db.Query("SELECT tab,data FROM inbox ORDER BY tab")
	if err != nil {
		return err
	}
	defer rows.Close()
	var batches []batch
	for rows.Next() {
		var b batch
		var data []byte
		if err = rows.Scan(&b.tab, &data); err != nil {
			return err
		}
		if b.tab < 0 || b.tab >= len(tabs) || json.Unmarshal(data, &b.mail) != nil {
			return errors.New("invalid cache")
		}
		b.account = account
		for i := range b.mail {
			b.mail[i].Account = account
		}
		batches = append(batches, b)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	// Release the single SQLite connection before updating contacts.
	for _, b := range batches {
		m.apply(b)
		m.cached = true
	}
	return rows.Err()
}
func (g gmail) account(ctx context.Context) (string, error) {
	var profile struct{ EmailAddress string }
	err := g.request(ctx, "profile", &profile)
	return profile.EmailAddress, err
}
