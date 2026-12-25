package main

import (
	"errors"
	"testing"
)

func TestAccountIsolation(t *testing.T) {
	root := t.TempDir()
	open := func(email string) *snapshot {
		s, err := openStore(root, email)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.db.Close() })
		return s
	}
	a := open("a@example.org")
	if err := a.save(batch{account: "a@example.org", tab: 0, mail: demo().visible()}); err != nil {
		t.Fatal(err)
	}
	if err := a.save(batch{tab: 0, err: errors.New("offline")}); err == nil {
		t.Fatal("failed sync saved")
	}
	other := model{}
	if err := open("b@example.org").restore(&other, "b@example.org"); err != nil || len(other.mail) != 0 {
		t.Fatal("mixed accounts", err)
	}
	m := model{}
	if err := open("a@example.org").restore(&m, "a@example.org"); err != nil || len(m.mail) != 3 {
		t.Fatal("restore", err)
	}
	if err := a.save(batch{tab: 0}); err != nil {
		t.Fatal(err)
	}
	if err := a.restore(&m, "a@example.org"); err != nil || len(m.mail) != 0 {
		t.Fatal("empty refresh", err)
	}
}
