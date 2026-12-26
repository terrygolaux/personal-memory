package server

import (
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
	jose "gopkg.in/go-jose/go-jose.v2"
)

// Other tests inject the public key. This one exercises the production
// verifier, which fetches the issuer's keys over HTTPS.
func TestVerifierFetchesIssuerKeys(t *testing.T) {
	c, key := testAuth(t)
	other, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatal(err)
	}
	paths := make(chan string, 16)
	issuer := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths <- r.URL.Path
		_ = json.NewEncoder(w).Encode(jose.JSONWebKeySet{Keys: []jose.JSONWebKey{{Key: &key.PublicKey, KeyID: "test", Algorithm: "RS256", Use: "sig"}}})
	}))
	defer issuer.Close()
	// The verifier relies on the default transport; trust the test certificate.
	original := http.DefaultTransport
	http.DefaultTransport = issuer.Client().Transport
	t.Cleanup(func() { http.DefaultTransport = original })
	c.Issuer = issuer.URL + "/"
	verify, err := Verifier(c)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for _, tc := range []struct {
		name     string
		key      *rsa.PrivateKey
		override map[string]any
		valid    bool
	}{
		{"valid", key, nil, true},
		{"within the clock skew", key, map[string]any{"exp": now.Add(-2 * time.Second).Unix()}, true},
		{"beyond the clock skew", key, map[string]any{"exp": now.Add(-time.Minute).Unix()}, false},
		{"foreign signature", other, nil, false},
		{"other audience", key, map[string]any{"aud": "https://other.test/mcp"}, false},
		{"other owner", key, map[string]any{"sub": "other"}, false},
		{"missing issue date", key, map[string]any{"iat": nil}, false},
		{"oversized", key, map[string]any{"padding": strings.Repeat("x", 8192)}, false},
	} {
		info, err := verify(context.Background(), signed(t, tc.key, c, "memory:read memory:write", tc.override), nil)
		if !tc.valid {
			if !errors.Is(err, auth.ErrInvalidToken) || info != nil {
				t.Errorf("%s: %+v %v", tc.name, info, err)
			}
			continue
		}
		if err != nil || info.UserID != c.Subject || strings.Join(info.Scopes, " ") != "memory:read memory:write" {
			t.Errorf("%s: %+v %v", tc.name, info, err)
		}
	}
	if path := <-paths; path != "/.well-known/jwks.json" {
		t.Fatal("unexpected key endpoint", path)
	}
	// Without reachable keys, access is refused rather than granted.
	issuer.Close()
	if verify, err = Verifier(c); err != nil {
		t.Fatal(err)
	}
	if _, err = verify(context.Background(), signed(t, key, c, "memory:read", nil), nil); !errors.Is(err, auth.ErrInvalidToken) {
		t.Fatal("token accepted without issuer keys", err)
	}
}
