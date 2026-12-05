package server

import (
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"testing"
	"testing/fstest"
	"time"
)

// restartable runs a server on dir; calling it again after stop is a restart.
func restartable(t *testing.T, dir string, jar *cookiejar.Jar) (*Server, *client, func()) {
	t.Helper()
	srv, err := New(Config{DataDir: dir, KeysDir: dir + "/keys", SessionTimeout: time.Hour},
		fstest.MapFS{"index.html": {Data: []byte("hi")}})
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(srv.Handler())
	c := newClient(t, ts.URL)
	c.c.Jar = jar
	return srv, c, func() { ts.Close(); srv.Close() }
}

func signedIn(c *client) bool {
	_, out := c.do("GET", "/api/state", nil)
	return out["user"] != nil
}

func TestSessionsAcrossRestart(t *testing.T) {
	dir := t.TempDir()
	jar, _ := cookiejar.New(nil)
	// Cookies ignore ports, so the jar follows the server to its new address.
	srv, c, stop := restartable(t, dir, jar)
	if code, out := c.do("POST", "/api/setup", credentials{"owner", "a long enough password"}); code != 200 {
		t.Fatalf("setup: %d %v", code, out)
	}
	stop()

	// Off by default.
	srv, c, stop = restartable(t, dir, jar)
	if signedIn(c) {
		t.Fatal("signed in after a restart with the setting off")
	}
	c.do("POST", "/api/login", credentials{"owner", "a long enough password"})
	if code, _ := c.do("POST", "/api/admin/keep-sessions", map[string]bool{"enabled": true}); code != 200 {
		t.Fatalf("turn on: %d", code)
	}
	if code, out := c.do("POST", "/api/commands", map[string]string{"name": "up", "body": "uptime"}); code != 200 {
		t.Fatalf("add command: %d %v", code, out)
	}
	stop()

	// The sign-in comes back, vault key included.
	srv, c, stop = restartable(t, dir, jar)
	if !signedIn(c) {
		t.Fatal("signed out by a restart with the setting on")
	}
	u, _ := url.Parse(c.url)
	var token string
	for _, k := range jar.Cookies(u) {
		if k.Name == cookieSession {
			token = k.Value
		}
	}
	se, ok := srv.sess.get(token, time.Hour)
	if !ok || len(se.vk) != 32 {
		t.Fatal("vault key not restored")
	}
	if _, ok := srv.sess.get(newToken(), time.Hour); ok {
		t.Fatal("unknown cookie accepted")
	}
	stop()

	// A saved sign-in older than the idle timeout is not restored.
	srv, c, stop = restartable(t, dir, jar)
	if _, ok := srv.sess.get(token, 0); ok {
		t.Fatal("expired session restored")
	}
	if signedIn(c) {
		t.Fatal("expired session was kept")
	}
	c.do("POST", "/api/login", credentials{"owner", "a long enough password"})
	// Signing out forgets it.
	c.do("POST", "/api/logout", map[string]any{})
	jar.SetCookies(u, nil)
	stop()
	srv, _, stop = restartable(t, dir, jar)
	if _, ok := srv.sess.get(token, time.Hour); ok {
		t.Fatal("signed-out session restored")
	}

	// Signing out everywhere also forgets sign-ins not used since the restart.
	other, _ := cookiejar.New(nil)
	stop()
	srv, c, stop = restartable(t, dir, other)
	c.do("POST", "/api/login", credentials{"owner", "a long enough password"})
	stop()
	srv, c, stop = restartable(t, dir, jar)
	c.do("POST", "/api/login", credentials{"owner", "a long enough password"})
	c.do("POST", "/api/logout-all", map[string]any{})
	stop()
	_, c, stop = restartable(t, dir, other)
	if signedIn(c) {
		t.Fatal("signed in after signing out everywhere")
	}

	// Turning it off forgets everything.
	c.do("POST", "/api/login", credentials{"owner", "a long enough password"})
	c.do("POST", "/api/admin/keep-sessions", map[string]bool{"enabled": false})
	stop()
	_, c, stop = restartable(t, dir, other)
	defer stop()
	if signedIn(c) {
		t.Fatal("signed in after turning the setting off")
	}
}
