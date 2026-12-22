//go:build graphdev

package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"personal-memory/internal/memory"
)

type developmentStore struct{ memory.Store }

func (developmentStore) Ping(context.Context) error { return nil }

func TestGraphDevelopmentServesCurrentModules(t *testing.T) {
	assets := t.TempDir()
	if err := os.Mkdir(filepath.Join(assets, "assets"), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(assets, "index.html"), []byte("<html></html>"), 0600); err != nil {
		t.Fatal(err)
	}
	ticket := strings.Repeat("m", 43)
	c := Config{Host: "127.0.0.1:13001", Origin: "http://127.0.0.1:13001", Subject: "fixture"}
	h, err := GraphDevelopmentHandler(c, developmentStore{}, assets, ticket)
	if err != nil {
		t.Fatal(err)
	}
	login := httptest.NewRecorder()
	h.ServeHTTP(login, httptest.NewRequest("GET", c.Origin+"/dev/login?token="+ticket, nil))
	cookie := login.Result().Cookies()[0]
	for _, module := range []string{"graph-editor.js", "gift-view.js", "share-view.js"} {
		for _, content := range []string{"// before local changes", "// after local changes"} {
			if err := os.WriteFile(filepath.Join(assets, "assets", module), []byte(content), 0600); err != nil {
				t.Fatal(err)
			}
			r := httptest.NewRequest("GET", c.Origin+"/graph/assets/"+module, nil)
			r.AddCookie(cookie)
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != 200 || w.Body.String() != content {
				t.Fatalf("development server served an embedded/stale module %s: %d %q", module, w.Code, w.Body.String())
			}
		}
	}
}

func TestGraphDevelopmentBoundaries(t *testing.T) {
	ticket := strings.Repeat("s", 43)
	c := Config{Host: "127.0.0.1:13001", Origin: "http://127.0.0.1:13001", Subject: "fixture"}
	for _, host := range []string{"0.0.0.0:13001", "192.168.1.2:13001", "example.com:13001"} {
		bad := c
		bad.Host, bad.Origin = host, "http://"+host
		if _, err := GraphDevelopmentHandler(bad, developmentStore{}, "web", ticket); err == nil {
			t.Fatalf("non-loopback accepted: %s", host)
		}
	}
	h, err := GraphDevelopmentHandler(c, developmentStore{}, "web", ticket)
	if err != nil {
		t.Fatal(err)
	}
	request := func(method, path, origin string, cookie *http.Cookie) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, c.Origin+path, nil)
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	if w := request("GET", "/graph/api/session", "", nil); w.Code != 401 {
		t.Fatalf("anonymous API: %d", w.Code)
	}
	for path, want := range map[string]int{sharePagePath: 200, shareReadPath: 404, shareListPath: 401, "/graph/": 401} {
		if w := request("GET", path, "", nil); w.Code != want {
			t.Fatalf("anonymous %s: %d != %d", path, w.Code, want)
		}
	}
	if w := request("GET", "/dev/login?token=wrong", "", nil); w.Code != 403 {
		t.Fatal("invalid ticket accepted")
	}
	login := request("GET", "/dev/login?token="+ticket, "", nil)
	if login.Code != 303 || len(login.Result().Cookies()) != 1 {
		t.Fatal("local login failed")
	}
	cookie := login.Result().Cookies()[0]
	if !cookie.HttpOnly || cookie.SameSite != http.SameSiteStrictMode {
		t.Fatal("unsafe development cookie")
	}
	for path, want := range map[string]int{"/graph/api/session": 200, "/graph/": 200, "/mcp": 404, "/graph/auth/callback": 404, "/graph/api/admin": 404} {
		w := request("GET", path, "", cookie)
		if w.Code != want {
			t.Fatalf("%s: %d != %d", path, w.Code, want)
		}
		if path == "/graph/" && (!strings.Contains(w.Body.String(), "Développement · copie de production") || w.Header().Get("Content-Security-Policy") == "") {
			t.Fatal("development banner or CSP missing")
		}
		if path == "/graph/" {
			csp := w.Header().Get("Content-Security-Policy")
			for _, directive := range []string{"script-src 'self';", "style-src 'self' 'unsafe-inline';", "style-src-attr 'none';"} {
				if !strings.Contains(csp, directive) {
					t.Fatalf("development annotation CSP missing %q", directive)
				}
			}
		}
	}
	if w := request("GET", "/graph/api/session", "https://evil.test", cookie); w.Code != 403 {
		t.Fatal("cross-origin request accepted")
	}
	r := httptest.NewRequest("GET", c.Origin+"/graph/api/session", nil)
	r.AddCookie(cookie)
	r.Header.Set("Sec-Fetch-Site", "cross-site")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatal("cross-site request accepted")
	}
	if w := request("POST", "/graph/auth/logout", c.Origin, cookie); w.Code != 204 {
		t.Fatal("logout failed")
	}
	if w := request("GET", "/graph/api/session", "", cookie); w.Code != 401 {
		t.Fatal("revoked cookie accepted")
	}
}
