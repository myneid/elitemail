package main

import "testing"

func TestRemoteRedirect(t *testing.T) {
	const base = "http://127.0.0.1:12345/callback"
	code, err := redirectCode(base+"?state=s&code=4%2Fabc%2B&scope=gmail\r\n", base, "s")
	if err != nil || code != "4/abc+" {
		t.Fatal(code, err)
	}
	for _, raw := range []string{"code", "http://localhost:12345/callback?state=s&code=c", base + "?state=x&code=c", base + "?state=s&error=access_denied", base + "?state=s", base + "?state=s&code=c&code=d", base + "?state=s&state=x&code=c", base + "?state=s&code=%zz"} {
		if c, e := redirectCode(raw, base, "s"); e == nil || c != "" {
			t.Errorf("accepted %q", raw)
		}
	}
}
