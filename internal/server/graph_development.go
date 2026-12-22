//go:build graphdev

package server

// This local harness is absent from normal production builds. It exposes graph APIs with explicitly opt-in writes,
// and never registers MCP or OAuth endpoints.
import (
	"crypto/subtle"
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"personal-memory/internal/memory"
)

const developmentCookie = "memory_graph_development"

func GraphDevelopmentHandler(c Config, store memory.Store, assets, ticket string) (http.Handler, error) {
	host, port, err := net.SplitHostPort(c.Host)
	if err != nil || host != "127.0.0.1" || port == "" || c.Origin != "http://"+c.Host || c.Subject == "" || len(ticket) != 43 {
		return nil, fmt.Errorf("graph development requires an IPv4 loopback origin, owner and random access ticket")
	}
	if info, err := os.Stat(filepath.Join(assets, "index.html")); err != nil || !info.Mode().IsRegular() {
		return nil, fmt.Errorf("graph development assets unavailable")
	}
	cookieName := developmentCookie + "_" + port
	b := newGraphWeb(c, store, nil)
	expires := time.Now().Add(8 * time.Hour)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("X-Frame-Options", "DENY")
		// The local browser annotation overlay injects a stylesheet. Keep scripts external-only.
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; style-src-attr 'none'; connect-src 'self'; img-src 'self' data:; font-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'; object-src 'none'")
		w.Header().Set("X-Memory-Environment", "development")
		if r.Host != c.Host || (r.Header.Get("Origin") != "" && r.Header.Get("Origin") != c.Origin) {
			graphError(w, 403, "INVALID_ORIGIN")
			return
		}
		if r.URL.Path == "/health/ready" && r.Method == http.MethodGet {
			if err := store.Ping(r.Context()); err != nil {
				graphError(w, 503, "NOT_READY")
				return
			}
			writeJSON(w, 200, map[string]string{"status": "ready", "environment": "development"})
			return
		}
		if r.URL.Path == "/dev/login" && r.Method == http.MethodGet {
			params, err := graphParams(r, "token")
			if err != nil || !expires.After(time.Now()) || subtle.ConstantTimeCompare([]byte(params.Get("token")), []byte(ticket)) != 1 {
				graphError(w, 403, "DEV_ACCESS_REQUIRED")
				return
			}
			b.mu.Lock()
			b.sessions[ticket] = graphSession{expires: expires, canWrite: c.WebWriteEnabled, canDelete: c.WebWriteEnabled, canManageSchema: c.WebWriteEnabled}
			b.mu.Unlock()
			http.SetCookie(w, &http.Cookie{Name: cookieName, Value: ticket, Path: "/", HttpOnly: true, SameSite: http.SameSiteStrictMode, Expires: expires})
			http.Redirect(w, r, "/graph/", http.StatusSeeOther)
			return
		}
		if !strings.HasPrefix(r.URL.Path, "/graph/") && r.URL.Path != "/graph" {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
			graphError(w, 403, "INVALID_ORIGIN")
			return
		}
		if r.URL.Path == shareReadPath {
			b.ServeHTTP(w, r)
			return
		}
		file, contentType, ok := "", "", false
		switch r.URL.Path {
		case "/graph/", sharePagePath:
			file, contentType = "index.html", "text/html; charset=utf-8"
		default:
			if contentType, ok = graphAssetType(strings.TrimPrefix(r.URL.Path, "/graph/")); ok {
				file = strings.TrimPrefix(r.URL.Path, "/graph/")
			}
		}
		// Static assets and the guest shell contain no owner data. Both preview
		// and guest pages load data via their respective API gates.
		public := r.URL.Path == sharePagePath || strings.HasPrefix(r.URL.Path, "/graph/assets/")
		serveAsset := func() {
			data, err := os.ReadFile(filepath.Join(assets, file))
			if err != nil {
				graphError(w, 503, "ASSETS_UNAVAILABLE")
				return
			}
			if file == "index.html" {
				label := "Développement · copie de production"
				if c.WebWriteEnabled {
					label = "Édition locale · copie de production"
				}
				data = []byte(strings.Replace(string(data), "Explorateur de graphe", label, 1))
			}
			if r.URL.Path == sharePagePath {
				w.Header().Set("X-Robots-Tag", "noindex, nofollow")
			}
			w.Header().Set("Content-Type", contentType)
			_, _ = w.Write(data)
			return
		}
		if public && file != "" && r.Method == http.MethodGet {
			serveAsset()
			return
		}
		cookie, err := r.Cookie(cookieName)
		if err != nil || subtle.ConstantTimeCompare([]byte(cookie.Value), []byte(ticket)) != 1 {
			graphError(w, 401, "DEV_ACCESS_REQUIRED")
			return
		}
		clone := r.Clone(r.Context())
		clone.Header.Del("Cookie")
		clone.AddCookie(&http.Cookie{Name: graphSessionCookie, Value: ticket})
		if !b.authenticated(clone) {
			graphError(w, 401, "DEV_ACCESS_REQUIRED")
			return
		}
		if r.URL.Path == "/graph/auth/logout" {
			if r.Method != http.MethodPost || r.Header.Get("Origin") != c.Origin {
				graphError(w, 403, "INVALID_ORIGIN")
				return
			}
			b.mu.Lock()
			delete(b.sessions, ticket)
			b.mu.Unlock()
			http.SetCookie(w, &http.Cookie{Name: cookieName, Path: "/", MaxAge: -1, HttpOnly: true, SameSite: http.SameSiteStrictMode})
			w.WriteHeader(http.StatusNoContent)
			return
		}
		if strings.HasPrefix(r.URL.Path, "/graph/auth/") {
			http.NotFound(w, r)
			return
		}
		if file != "" && r.Method == http.MethodGet {
			serveAsset()
			return
		}
		b.ServeHTTP(w, clone)
	}), nil
}
