package server

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/auth"
)

func limitedMCP(t *testing.T, verify auth.TokenVerifier) (Config, http.Handler) {
	t.Helper()
	c, _, _, store := fixture(t)
	return c, Handler(c, store, verify, slog.New(slog.NewJSONHandler(io.Discard, nil)))
}

func limitedRequest(h http.Handler, change func(*http.Request)) *httptest.ResponseRecorder {
	r := httptest.NewRequest("POST", "https://memory.test/mcp", strings.NewReader("{}"))
	r.Header.Set("Authorization", "Bearer fictional")
	if change != nil {
		change(r)
	}
	out := httptest.NewRecorder()
	h.ServeHTTP(out, r)
	return out
}

func TestMCPRateLimitAndRequestsRefusedBeforeAuthentication(t *testing.T) {
	verified := 0
	_, h := limitedMCP(t, func(context.Context, string, *http.Request) (*auth.TokenInfo, error) {
		verified++
		return nil, auth.ErrInvalidToken
	})
	for name, tc := range map[string]struct {
		code   int
		error  string
		change func(*http.Request)
	}{
		"foreign host":            {403, "INVALID_ORIGIN", func(r *http.Request) { r.Host = "evil.test" }},
		"oversized authorization": {401, "INVALID_TOKEN", func(r *http.Request) { r.Header.Set("Authorization", "Bearer "+strings.Repeat("x", 8200)) }},
	} {
		if out := limitedRequest(h, tc.change); out.Code != tc.code || !strings.Contains(out.Body.String(), tc.error) {
			t.Fatal(name, out.Code, out.Body)
		}
	}
	if verified != 0 {
		t.Fatal("refused requests reached the token verifier")
	}
	// Those requests do not consume the quota shared by legitimate clients.
	for i := range 240 {
		if out := limitedRequest(h, nil); out.Code != 401 {
			t.Fatal("request within the quota", i, out.Code, out.Body)
		}
	}
	out := limitedRequest(h, nil)
	if out.Code != 429 || out.Header().Get("Retry-After") != "60" || !strings.Contains(out.Body.String(), "RATE_LIMITED") {
		t.Fatal("quota exceeded", out.Code, out.Header(), out.Body)
	}
	if verified != 240 {
		t.Fatal("limited request reached the token verifier", verified)
	}
	health := httptest.NewRecorder()
	h.ServeHTTP(health, httptest.NewRequest("GET", "https://memory.test/health/ready", nil))
	if health.Code != 200 {
		t.Fatal("the MCP quota blocked the health check", health.Code)
	}
}

func TestMCPConcurrencyIsBoundedAndReleased(t *testing.T) {
	entered, release := make(chan struct{}, 9), make(chan struct{})
	_, h := limitedMCP(t, func(context.Context, string, *http.Request) (*auth.TokenInfo, error) {
		entered <- struct{}{}
		<-release
		return nil, auth.ErrInvalidToken
	})
	codes := make(chan int, 8)
	for range 8 {
		go func() { codes <- limitedRequest(h, nil).Code }()
	}
	for range 8 {
		<-entered
	}
	// The ninth request must be refused at once, not queued.
	out := limitedRequest(h, nil)
	close(release)
	if out.Code != 429 || out.Header().Get("Retry-After") != "1" || !strings.Contains(out.Body.String(), "BUSY") {
		t.Fatal("ninth concurrent request", out.Code, out.Header(), out.Body)
	}
	for range 8 {
		if code := <-codes; code != 401 {
			t.Fatal("admitted request", code)
		}
	}
	if out = limitedRequest(h, nil); out.Code != 401 {
		t.Fatal("slots were not released", out.Code)
	}
}
