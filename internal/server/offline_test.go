package server

import (
	"net/http/cookiejar"
	"strings"
	"testing"
)

func TestOfflineCopy(t *testing.T) {
	jar, _ := cookiejar.New(nil)
	_, c, stop := restartable(t, t.TempDir(), jar)
	defer stop()
	pw := "a long enough password"
	c.do("POST", "/api/setup", credentials{"owner", pw})
	if code, out := c.do("POST", "/api/identities/generate", map[string]string{"name": "laptop", "kind": "ed25519"}); code != 200 {
		t.Fatalf("key: %d %v", code, out)
	}
	if code, out := c.do("POST", "/api/hosts", map[string]any{"name": "pi", "address": "10.0.0.2", "port": 22,
		"username": "pi", "auth": "password", "password": "host secret", "protocol": "ssh"}); code != 200 {
		t.Fatalf("host: %d %v", code, out)
	}
	body := map[string]string{"password": pw}
	if code, _ := c.do("POST", "/api/offline-copy", body); code != 403 {
		t.Fatalf("off by default: got %d", code)
	}
	if code, _ := c.do("POST", "/api/admin/offline-copy", map[string]bool{"enabled": true}); code != 200 {
		t.Fatalf("turn on: %d", code)
	}
	if code, _ := c.do("POST", "/api/offline-copy", map[string]string{"password": "wrong"}); code != 401 {
		t.Fatalf("wrong password: got %d", code)
	}
	code, out := c.do("POST", "/api/offline-copy", body)
	if code != 200 {
		t.Fatalf("copy: %d %v", code, out)
	}
	host := out["hosts"].([]any)[0].(map[string]any)
	key := out["keys"].([]any)[0].(map[string]any)
	if host["password"] != "host secret" || !strings.Contains(key["private_key"].(string), "PRIVATE KEY") {
		t.Fatalf("secrets missing: %v", host)
	}
}
