package server

import (
	"bytes"
	"context"
	"crypto/rsa"
	"log/slog"
	"net/http"
	"path/filepath"
	"personal-memory/internal/memory"
	"testing"

	"github.com/auth0/go-jwt-middleware/v2/validator"
)

func graphHandler(t *testing.T) (Config, http.Handler, *rsa.PrivateKey, *memory.SQLite, *bytes.Buffer) {
	t.Helper()
	c, key := testAuth(t)
	s, err := memory.OpenSQLite(filepath.Join(t.TempDir(), "memory.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close(context.Background()) })
	if err = s.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	v, err := validator.New(func(context.Context) (interface{}, error) { return &key.PublicKey, nil }, validator.RS256, c.Issuer, []string{c.Resource}, validator.WithCustomClaims(func() validator.CustomClaims { return &claims{} }))
	if err != nil {
		t.Fatal(err)
	}
	logs := &bytes.Buffer{}
	return c, Handler(c, s, FromValidator(c, v), slog.New(slog.NewTextHandler(logs, nil))), key, s, logs
}

func TestSiteRootOpensWebHome(t *testing.T) {
	c, key := testAuth(t)
	s, err := memory.OpenSQLite(filepath.Join(t.TempDir(), "memory.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close(context.Background()) })
	v, err := validator.New(func(context.Context) (interface{}, error) { return &key.PublicKey, nil }, validator.RS256, c.Issuer, []string{c.Resource}, validator.WithCustomClaims(func() validator.CustomClaims { return &claims{} }))
	if err != nil {
		t.Fatal(err)
	}
	logs := slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))
	if out := graphRequest(Handler(c, s, FromValidator(c, v), logs), "GET", "/"); out.Code != http.StatusNotFound {
		t.Fatalf("root without web interface: %d", out.Code)
	}
	c.WebClientID, c.WebClientSecret = "web-client", "server-secret"
	h := Handler(c, s, FromValidator(c, v), logs)
	if out := graphRequest(h, "GET", "/"); out.Code != http.StatusFound || out.Header().Get("Location") != "/graph/" {
		t.Fatalf("root redirect: %d %q", out.Code, out.Header().Get("Location"))
	}
	if out := graphRequest(h, "GET", "/missing"); out.Code != http.StatusNotFound {
		t.Fatalf("unknown path: %d", out.Code)
	}
	if out := graphRequest(h, "POST", "/"); out.Code == http.StatusFound {
		t.Fatal("root redirect accepts POST")
	}
}
