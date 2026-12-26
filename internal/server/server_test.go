package server

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/rsa"
	"encoding/json"
	jose "gopkg.in/go-jose/go-jose.v2"
	jwt "gopkg.in/go-jose/go-jose.v2/jwt"
	"net/http"
	"net/http/httptest"
	"personal-memory/internal/memory"
	"strings"
	"testing"
	"time"
)

// webStore stands in for storage in browser tests that never reach MCP.
type webStore struct{ memory.Store }

func (webStore) Ping(context.Context) error { return nil }

func testAuth(t *testing.T) (Config, *rsa.PrivateKey) {
	t.Helper()
	key, e := rsa.GenerateKey(rand.Reader, 2048)
	if e != nil {
		t.Fatal(e)
	}
	c := Config{Resource: "https://memory.test/mcp", Issuer: "https://issuer.test/", Subject: "owner", Host: "memory.test", Origin: "https://memory.test", MetadataURL: "https://memory.test/.well-known/oauth-protected-resource/mcp", MCPCatalog: "domain-v1"}
	return c, key
}
func fixture(t *testing.T) (Config, http.Handler, *rsa.PrivateKey, *memory.SQLite) {
	t.Helper()
	c, h, key, s, _ := graphHandler(t)
	return c, h, key, s
}

// graphState fingerprints the owner's graph to prove that a call wrote nothing.
func graphState(t *testing.T, s *memory.SQLite) string {
	t.Helper()
	o, err := s.GraphOverview(context.Background(), "owner")
	if err != nil {
		t.Fatal(err)
	}
	return memory.Hash(o)
}
func signed(t *testing.T, key *rsa.PrivateKey, c Config, scope string, override map[string]any) string {
	t.Helper()
	signer, e := jose.NewSigner(jose.SigningKey{Algorithm: jose.RS256, Key: jose.JSONWebKey{Key: key, KeyID: "test"}}, nil)
	if e != nil {
		t.Fatal(e)
	}
	cl := map[string]any{"iss": c.Issuer, "aud": c.Resource, "sub": c.Subject, "iat": time.Now().Unix(), "exp": time.Now().Add(10 * time.Minute).Unix(), "scope": scope}
	for k, v := range override {
		cl[k] = v
	}
	token, e := jwt.Signed(signer).Claims(cl).CompactSerialize()
	if e != nil {
		t.Fatal(e)
	}
	return token
}
func rpc(t *testing.T, h http.Handler, token, method string, args any) *httptest.ResponseRecorder {
	t.Helper()
	body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": method, "params": args})
	r := httptest.NewRequest("POST", "https://memory.test/mcp", bytes.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json, text/event-stream")
	r.Header.Set("MCP-Protocol-Version", "2025-11-25")
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	out := httptest.NewRecorder()
	h.ServeHTTP(out, r)
	return out
}
func TestAuthenticationAndToolPermissions(t *testing.T) {
	c, h, key, store := fixture(t)
	for _, tc := range []struct {
		name     string
		override map[string]any
	}{{"other_audience", map[string]any{"aud": "https://wishlist.test/mcp"}}, {"other_owner", map[string]any{"sub": "other"}}, {"expired", map[string]any{"exp": time.Now().Add(-time.Hour).Unix()}}, {"wrong_issuer", map[string]any{"iss": "https://evil.test/"}}, {"future", map[string]any{"nbf": time.Now().Add(time.Hour).Unix()}}, {"missing_exp", map[string]any{"exp": nil}}} {
		t.Run(tc.name, func(t *testing.T) {
			out := rpc(t, h, signed(t, key, c, "memory:read", tc.override), "tools/list", map[string]any{})
			if out.Code != 401 || !strings.Contains(out.Header().Get("WWW-Authenticate"), "resource_metadata") {
				t.Fatalf("status=%d body=%s", out.Code, out.Body)
			}
		})
	}
	out := rpc(t, h, "", "tools/list", map[string]any{})
	if out.Code != 401 {
		t.Fatal(out.Code)
	}
	token := signed(t, key, c, "memory:read", map[string]any{"permissions": []string{"memory:read", "memory:write", "memory:delete"}})
	out = rpc(t, h, token, "tools/list", map[string]any{})
	if out.Code != 200 || !strings.Contains(out.Body.String(), "record_knowledge") {
		t.Fatalf("%d %s", out.Code, out.Body)
	}
	w := memory.DomainRecord{RequestKey: memory.UUID(), Memories: []memory.DomainNewMemory{{Kind: "event", MemoryContent: memory.MemoryContent{Text: "Lunch", OccurredAt: "2026-10-08"}}}, Source: memory.Source{OriginalText: "Lunch today"}}
	before := graphState(t, store)
	out = rpc(t, h, token, "tools/call", map[string]any{"name": "record_knowledge", "arguments": w})
	if graphState(t, store) != before || !strings.Contains(out.Body.String(), "INSUFFICIENT_SCOPE") {
		t.Fatalf("unauthorized write: %s", out.Body)
	}
	out = rpc(t, h, signed(t, key, c, "memory:admin", nil), "tools/call", map[string]any{"name": "record_knowledge", "arguments": w})
	if out.Code != 200 || graphState(t, store) == before || strings.Contains(out.Body.String(), `"isError":true`) {
		t.Fatalf("authorized write failed: %d %s", out.Code, out.Body)
	}
}
func TestUnknownFieldsAndOriginRejected(t *testing.T) {
	c, h, key, store := fixture(t)
	token := signed(t, key, c, "memory:admin", nil)
	before := graphState(t, store)
	out := rpc(t, h, token, "tools/call", map[string]any{"name": "record_knowledge", "arguments": map[string]any{"request_key": memory.UUID(), "memories": []any{map[string]any{"kind": "event", "text": "Hi", "occurred_at": "2026-10-08"}}, "source": map[string]any{"original_text": "Hi"}, "owner": "other"}})
	if graphState(t, store) != before || !strings.Contains(out.Body.String(), `"isError":true`) {
		t.Fatalf("unknown owner accepted: %s", out.Body)
	}
	r := httptest.NewRequest("POST", "https://memory.test/mcp", nil)
	r.Header.Set("Origin", "https://evil.test")
	r.Header.Set("Authorization", "Bearer "+token)
	response := httptest.NewRecorder()
	h.ServeHTTP(response, r)
	if response.Code != 403 {
		t.Fatal(response.Code)
	}
	r = httptest.NewRequest("POST", "https://memory.test/mcp", strings.NewReader(strings.Repeat("a", 32769)))
	response = httptest.NewRecorder()
	h.ServeHTTP(response, r)
	if response.Code != 413 {
		t.Fatal(response.Code)
	}
}
