package server

import (
	"context"
	"encoding/json"
	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"log/slog"
	"net/http"
	"personal-memory/internal/memory"
	"strings"
	"sync"
	"time"
)

func writeJSON(w http.ResponseWriter, status int, v any) {
	if out, ok := w.(*observedWriter); ok {
		out.observation.counts = resultCounts(v)
		if failure, ok := v.(map[string]string); ok && failure["error"] != "" && out.observation.code == "" {
			out.observation.code = safeCode(failure["error"])
		}
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(v); err != nil {
		if out, ok := w.(*observedWriter); ok && out.observation.code != "RESPONSE_WRITE_FAILED" {
			out.observation.failure("RESPONSE_ENCODING_FAILED", err)
		}
	}
}
func Handler(c Config, store memory.Store, verify auth.TokenVerifier, logger *slog.Logger) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /health/live", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, map[string]string{"status": "live"}) })
	mux.HandleFunc("GET /health/ready", func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if e := store.Ping(ctx); e != nil {
			observeHTTPFailure(w, "UNAVAILABLE", e)
			writeJSON(w, 503, map[string]string{"status": "not_ready"})
			return
		}
		writeJSON(w, 200, map[string]string{"status": "ready"})
	})
	metadata := func(w http.ResponseWriter, r *http.Request) {
		writeJSON(w, 200, map[string]any{"resource": c.Resource, "authorization_servers": []string{c.Issuer}, "scopes_supported": supportedScopes(), "bearer_methods_supported": []string{"header"}, "resource_name": "Personal Memory"})
	}
	mux.HandleFunc("GET /.well-known/oauth-protected-resource", metadata)
	mux.HandleFunc("GET /.well-known/oauth-protected-resource/mcp", metadata)
	s := MCP(c, store, logger)
	transport := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
	protected := auth.RequireBearerToken(verify, &auth.RequireBearerTokenOptions{ResourceMetadataURL: c.MetadataURL, ClockSkew: 5 * time.Second})(transport)
	// Bounded global admission control: this service has a single allowed owner.
	slots := make(chan struct{}, 8)
	var mu sync.Mutex
	window := time.Now()
	count := 0
	mux.Handle("/mcp", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != c.Host || (r.Header.Get("Origin") != "" && r.Header.Get("Origin") != c.Origin) {
			writeJSON(w, 403, map[string]string{"error": "INVALID_ORIGIN"})
			return
		}
		if len(r.Header.Get("Authorization")) > 8200 {
			writeJSON(w, 401, map[string]string{"error": "INVALID_TOKEN"})
			return
		}
		mu.Lock()
		if time.Since(window) >= time.Minute {
			window = time.Now()
			count = 0
		}
		allowed := count < 240
		if allowed {
			count++
		}
		mu.Unlock()
		if !allowed {
			w.Header().Set("Retry-After", "60")
			writeJSON(w, 429, map[string]string{"error": "RATE_LIMITED"})
			return
		}
		select {
		case slots <- struct{}{}:
			defer func() { <-slots }()
		default:
			w.Header().Set("Retry-After", "1")
			writeJSON(w, 429, map[string]string{"error": "BUSY"})
			return
		}
		if r.ContentLength > 32768 {
			writeJSON(w, 413, map[string]string{"error": "REQUEST_TOO_LARGE"})
			return
		}
		r.Body = http.MaxBytesReader(w, r.Body, 32768)
		protected.ServeHTTP(w, r)
	}))
	if c.WebClientID != "" && c.WebClientSecret != "" {
		web := newGraphWeb(c, store, verify)
		mux.Handle("/graph", web)
		mux.Handle("/graph/", web)
		// The site root has no page of its own: it opens the web home page.
		mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "/graph/", http.StatusFound)
		})
	}
	return httpLogging(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		if strings.HasPrefix(r.URL.Path, "/mcp/") {
			http.NotFound(w, r)
			return
		}
		mux.ServeHTTP(w, r)
	}), logger)
}

// supportedScopes lists the scopes advertised in the protected-resource
// metadata. The store is always SQLite, which implements every capability.
func supportedScopes() []string {
	return []string{"memory:read", "memory:write", "memory:delete", "memory:admin"}
}
