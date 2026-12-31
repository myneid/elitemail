package main

import (
	tea "charm.land/bubbletea/v2"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

func TestAlertActions(t *testing.T) {
	for _, tc := range []struct{ label, wire, method string }{{"archive", "A", "modify"}, {"delete", "D", "trash"}} {
		t.Run(tc.label, func(t *testing.T) {
			s := &screen{ctx: t.Context(), model: model{live: true, writable: true, mail: []message{{ID: "other", Inbox: true}}}}
			b := s.use("fake", "unit@example.org")
			b.write = true
			calls := 0
			b.client().Transport = fake(func(r *http.Request) (*http.Response, error) {
				calls++
				if r.Method != "POST" || r.URL.Path != "/gmail/v1/users/me/messages/target/"+tc.method {
					t.Fatal(r.Method, r.URL.Path)
				}
				return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(`{"id":"target"}`))}, nil
			})
			x := mailCheck{account: b.email, target: "target", preview: "Unit test"}
			s.privateAlerts = true
			if _, ok := s.arrival(x, "")().(tea.RawMsg); !ok {
				t.Fatal("private action")
			}
			s.privateAlerts = false
			b.write = false
			if _, ok := s.arrival(x, x.preview)().(tea.RawMsg); !ok {
				t.Fatal("read only action")
			}
			b.write = true
			helper := os.Getenv("ELITEMAIL_WINK_TEST")
			if helper == "" {
				t.Setenv("TMPDIR", "/tmp")
				tmp := t.TempDir()
				t.Setenv("HOME", tmp)

			}
			cmds, ok := s.arrival(x, x.preview)().(tea.BatchMsg)
			if !ok || len(cmds) != 2 {
				t.Fatal("no action")
			}
			packet := cmds[0]().(tea.RawMsg).Msg.(string)
			m := regexp.MustCompile("actions=archive,delete:reply=([A-Z2-7]{26})").FindStringSubmatch(packet)
			if len(m) != 2 || strings.Contains(packet, "target") {
				t.Fatal("packet")
			}
			root, _ := os.UserHomeDir()
			path := filepath.Join(root, ".elitemail-alerts", "alert-"+m[1])
			if helper != "" {
				if out, err := exec.Command(helper, m[1], "elitemail."+tc.label).CombinedOutput(); err != nil {
					t.Fatal(err, string(out))
				}
			} else {
				conn, err := net.Dial("unix", path)
				if err != nil {
					t.Fatal(err)
				}
				conn.Write([]byte(tc.wire))
				conn.Close()
			}
			choice := cmds[1]().(mailChoice)
			if _, err := os.Stat(path); !os.IsNotExist(err) {
				t.Fatal("replay possible")
			}
			_, act := s.Update(choice)
			if act == nil {
				t.Fatal("ignored action")
			}
			result := act().(actionResult)
			if result.err != nil || result.thread || calls != 1 || result.id != "target" {
				t.Fatal(result)
			}
		})
	}
}
