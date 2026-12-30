package server

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"personal-memory/internal/memory"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/modelcontextprotocol/go-sdk/auth"
)

//go:embed web
var graphAssets embed.FS

const graphSessionCookie = "__Host-memory_graph"
const graphLoginCookie = "__Host-memory_graph_login"

type graphLogin struct {
	returnTo     string
	manageSchema bool
	binding      [32]byte
	verifier     string
	expires      time.Time
}
type graphSession struct {
	expires         time.Time
	canWrite        bool
	canDelete       bool
	canManageSchema bool
}

// Browser tokens never leave the callback or reach application JavaScript. The
// opaque, server-side session records only the already validated owner's expiry.
type graphWeb struct {
	c        Config
	store    memory.Store
	verify   auth.TokenVerifier
	client   *http.Client
	mu       sync.Mutex
	pending  map[string]graphLogin
	sessions map[string]graphSession
	window   time.Time
	requests int
	slots    chan struct{}
}

const defaultGraphRequestsPerMinute = 240

func (b *graphWeb) requestLimit() int {
	if b.c.WebRequestsPerMinute > 0 {
		return b.c.WebRequestsPerMinute
	}
	return defaultGraphRequestsPerMinute
}

func newGraphWeb(c Config, store memory.Store, verify auth.TokenVerifier) *graphWeb {
	return &graphWeb{c: c, store: store, verify: verify, client: &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}, pending: map[string]graphLogin{}, sessions: map[string]graphSession{}, slots: make(chan struct{}, 8)}
}

func graphRandom() (string, error) {
	var value [32]byte
	if _, err := rand.Read(value[:]); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(value[:]), nil
}
func graphCookie(w http.ResponseWriter, name, value string, expires time.Time) {
	maxAge := -1
	if value != "" {
		maxAge = int(time.Until(expires).Seconds())
		if maxAge < 1 {
			maxAge = 1
		}
	}
	http.SetCookie(w, &http.Cookie{Name: name, Value: value, Path: "/", Secure: true, HttpOnly: true, SameSite: http.SameSiteLaxMode, Expires: expires, MaxAge: maxAge})
}
func graphError(w http.ResponseWriter, status int, code string) {
	writeJSON(w, status, map[string]string{"error": code})
}
func (b *graphWeb) pruneLocked(now time.Time) {
	for k, v := range b.pending {
		if !v.expires.After(now) {
			delete(b.pending, k)
		}
	}
	for k, v := range b.sessions {
		if !v.expires.After(now) {
			delete(b.sessions, k)
		}
	}
}
func (b *graphWeb) authenticated(r *http.Request) bool {
	cookie, err := r.Cookie(graphSessionCookie)
	if err != nil || len(cookie.Value) != 43 {
		return false
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	now := time.Now()
	b.pruneLocked(now)
	_, ok := b.sessions[cookie.Value]
	return ok
}
func (b *graphWeb) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Pragma", "no-cache")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; img-src 'self' data:; font-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'; object-src 'none'")
	w.Header().Set("Permissions-Policy", "camera=(), microphone=(), geolocation=()")
	if r.Host != b.c.Host || (r.Header.Get("Origin") != "" && r.Header.Get("Origin") != b.c.Origin) || r.Header.Get("Sec-Fetch-Site") == "cross-site" && strings.HasPrefix(r.URL.Path, "/graph/api/") {
		graphError(w, 403, "INVALID_ORIGIN")
		return
	}
	if len(r.URL.RawQuery) > 6144 || r.ContentLength > 0 && !(r.Method == http.MethodPost && graphWritePath(r.URL.Path)) {
		graphError(w, 400, "INVALID_REQUEST")
		return
	}
	if r.URL.Path == "/graph/auth/logout" {
		if r.Method != http.MethodPost {
			w.Header().Set("Allow", "POST")
			graphError(w, 405, "METHOD_NOT_ALLOWED")
			return
		}
		if r.Header.Get("Origin") != b.c.Origin {
			graphError(w, 403, "INVALID_ORIGIN")
			return
		}
		if cookie, err := r.Cookie(graphSessionCookie); err == nil {
			b.mu.Lock()
			delete(b.sessions, cookie.Value)
			b.mu.Unlock()
		}
		graphCookie(w, graphSessionCookie, "", time.Unix(1, 0))
		http.Redirect(w, r, "/graph/", http.StatusSeeOther)
		return
	}
	if r.Method != http.MethodGet && !(r.Method == http.MethodPost && graphWritePath(r.URL.Path)) {
		w.Header().Set("Allow", "GET")
		graphError(w, 405, "METHOD_NOT_ALLOWED")
		return
	}
	if r.URL.Path == "/graph" {
		target := "/graph/"
		if r.URL.RawQuery != "" {
			target += "?" + r.URL.RawQuery
		}
		http.Redirect(w, r, target, http.StatusPermanentRedirect)
		return
	}
	if r.URL.Path == "/graph/" || r.URL.Path == sharePagePath || strings.HasPrefix(r.URL.Path, "/graph/assets/") {
		b.asset(w, r)
		return
	}
	b.mu.Lock()
	now := time.Now()
	b.pruneLocked(now)
	if now.Sub(b.window) >= time.Minute {
		b.window = now
		b.requests = 0
	}
	allowed := b.requests < b.requestLimit()
	if allowed {
		b.requests++
	}
	b.mu.Unlock()
	if !allowed {
		w.Header().Set("Retry-After", "60")
		graphError(w, 429, "RATE_LIMITED")
		return
	}
	select {
	case b.slots <- struct{}{}:
		defer func() { <-b.slots }()
	default:
		w.Header().Set("Retry-After", "1")
		graphError(w, 429, "BUSY")
		return
	}
	switch r.URL.Path {
	case shareReadPath:
		b.readSharedView(w, r)
	case "/graph/auth/login":
		b.login(w, r)
	case "/graph/auth/callback":
		b.callback(w, r)
	default:
		if !strings.HasPrefix(r.URL.Path, "/graph/api/") {
			http.NotFound(w, r)
			return
		}
		if !b.authenticated(r) {
			graphError(w, 401, "AUTH_REQUIRED")
			return
		}
		if r.URL.Path == shareListPath || r.URL.Path == sharePreviewPath || r.URL.Path == shareRevokePath {
			b.manageGraphShares(w, r)
		} else if r.Method == http.MethodPost {
			b.writeAPI(w, r)
		} else {
			b.api(w, r)
		}
	}
}

// graphAssetType lists the static files served under /graph/assets/, with their content type.
// The production and local development handlers share this allowlist.
func graphAssetType(path string) (string, bool) {
	switch path {
	case "assets/app.js", "assets/theme.js", "assets/share-view.js", "assets/journal.js", "assets/gift-view.js", "assets/home-view.js", "assets/quality-view.js", "assets/graph-url.js", "assets/graph-layout.js", "assets/graph-state.js", "assets/graph-api.js", "assets/graph-editor.js", "assets/family-model.js", "assets/family-view.js", "assets/family-pdf.js", "assets/vendor/jspdf-4.2.1.umd.min.js":
		return "text/javascript; charset=utf-8", true
	case "assets/vendor/DejaVuSans.ttf":
		return "font/ttf", true
	case "assets/app.css":
		return "text/css; charset=utf-8", true
	case "assets/icon-16.png", "assets/icon-32.png", "assets/icon-180.png", "assets/icon-192.png", "assets/icon-512.png":
		return "image/png", true
	}
	return "", false
}

func (b *graphWeb) asset(w http.ResponseWriter, r *http.Request) {
	path := strings.TrimPrefix(r.URL.Path, "/graph/")
	switch path {
	case "share/":
		w.Header().Set("X-Robots-Tag", "noindex, nofollow")
		fallthrough
	case "":
		path = "index.html"
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
	default:
		contentType, ok := graphAssetType(path)
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", contentType)
	}
	data, err := graphAssets.ReadFile("web/" + path)
	if err != nil {
		http.NotFound(w, r)
		return
	}
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data)
}
func (b *graphWeb) login(w http.ResponseWriter, r *http.Request) {
	qreturn, err := graphParamsBound(r, 65536, "return_to", "manage_schema")
	if err != nil {
		graphError(w, 400, "INVALID_QUERY")
		return
	}
	returnTo := qreturn.Get("return_to")
	manageSchema := qreturn.Get("manage_schema") == "1"
	if qreturn.Get("manage_schema") != "" && qreturn.Get("manage_schema") != "1" || manageSchema && !b.c.WebWriteEnabled {
		graphError(w, 400, "INVALID_QUERY")
		return
	}
	if returnTo == "" {
		returnTo = "/graph/"
	}
	parsed, err := url.Parse(returnTo)
	if err != nil || len(returnTo) > 65536 || parsed.IsAbs() || parsed.Host != "" || parsed.Path != "/graph/" || parsed.Fragment != "" || strings.ContainsAny(returnTo, "\r\n\\") {
		graphError(w, 400, "INVALID_QUERY")
		return
	}
	state, err := graphRandom()
	if err != nil {
		graphError(w, 503, "UNAVAILABLE")
		return
	}
	binding, err := graphRandom()
	if err != nil {
		graphError(w, 503, "UNAVAILABLE")
		return
	}
	verifier, err := graphRandom()
	if err != nil {
		graphError(w, 503, "UNAVAILABLE")
		return
	}
	expires := time.Now().Add(5 * time.Minute)
	b.mu.Lock()
	if len(b.pending) >= 128 {
		b.mu.Unlock()
		graphError(w, 429, "BUSY")
		return
	}
	b.pending[state] = graphLogin{binding: sha256.Sum256([]byte(binding)), verifier: verifier, expires: expires, returnTo: returnTo, manageSchema: manageSchema}
	b.mu.Unlock()
	challenge := sha256.Sum256([]byte(verifier))
	q := url.Values{"response_type": {"code"}, "client_id": {b.c.WebClientID}, "redirect_uri": {b.c.Origin + "/graph/auth/callback"}, "audience": {b.c.Resource}, "scope": {"memory:read"}, "state": {state}, "code_challenge": {base64.RawURLEncoding.EncodeToString(challenge[:])}, "code_challenge_method": {"S256"}}
	if b.c.WebWriteEnabled {
		q.Set("scope", "memory:read memory:write memory:delete")
	}
	if manageSchema {
		q.Set("scope", "memory:read memory:write memory:delete memory:admin")
	}
	graphCookie(w, graphLoginCookie, binding, expires)
	http.Redirect(w, r, b.c.Issuer+"authorize?"+q.Encode(), http.StatusFound)
}
func (b *graphWeb) callback(w http.ResponseWriter, r *http.Request) {
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil || len(q["state"]) != 1 || len(q["code"]) != 1 || q.Get("error") != "" || len(q.Get("state")) != 43 || len(q.Get("code")) < 1 || len(q.Get("code")) > 2048 {
		graphError(w, 400, "LOGIN_FAILED")
		return
	}
	cookie, err := r.Cookie(graphLoginCookie)
	if err != nil || len(cookie.Value) != 43 {
		graphError(w, 400, "LOGIN_FAILED")
		return
	}
	binding := sha256.Sum256([]byte(cookie.Value))
	b.mu.Lock()
	login, ok := b.pending[q.Get("state")]
	if ok && subtle.ConstantTimeCompare(binding[:], login.binding[:]) == 1 {
		delete(b.pending, q.Get("state"))
	} else {
		ok = false
	}
	b.mu.Unlock()
	graphCookie(w, graphLoginCookie, "", time.Unix(1, 0))
	if !ok || !login.expires.After(time.Now()) {
		graphError(w, 400, "LOGIN_FAILED")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 8*time.Second)
	defer cancel()
	form := url.Values{"grant_type": {"authorization_code"}, "client_id": {b.c.WebClientID}, "client_secret": {b.c.WebClientSecret}, "redirect_uri": {b.c.Origin + "/graph/auth/callback"}, "code": {q.Get("code")}, "code_verifier": {login.verifier}}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, b.c.Issuer+"oauth/token", strings.NewReader(form.Encode()))
	if err != nil {
		graphError(w, 502, "LOGIN_FAILED")
		return
	}
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	response, err := b.client.Do(req)
	if err != nil {
		observeHTTPFailure(w, "LOGIN_FAILED", err)
		graphError(w, 502, "LOGIN_FAILED")
		return
	}
	defer response.Body.Close()
	var token struct {
		AccessToken string `json:"access_token"`
		TokenType   string `json:"token_type"`
		ExpiresIn   int64  `json:"expires_in"`
	}
	data, err := io.ReadAll(io.LimitReader(response.Body, 16385))
	if err != nil || len(data) > 16384 || response.StatusCode != 200 || json.Unmarshal(data, &token) != nil || !strings.EqualFold(token.TokenType, "Bearer") || token.AccessToken == "" || token.ExpiresIn <= 0 {
		graphError(w, 502, "LOGIN_FAILED")
		return
	}
	info, err := b.verify(ctx, token.AccessToken, r)
	if err != nil || info == nil || info.UserID != b.c.Subject || !info.Expiration.After(time.Now()) {
		graphError(w, 403, "LOGIN_FAILED")
		return
	}
	canRead, canWrite, canDelete, canManageSchema := false, false, false, false
	for _, scope := range info.Scopes {
		if scope == "memory:write" || scope == "memory:admin" {
			canWrite = true
		}
		if scope == "memory:read" {
			canRead = true
		}
		if scope == "memory:delete" {
			canDelete = true
		}
		if scope == "memory:admin" {
			canManageSchema = true
		}
	}
	if !canRead {
		graphError(w, 403, "LOGIN_FAILED")
		return
	}
	expires := info.Expiration
	if cap := time.Now().Add(8 * time.Hour); cap.Before(expires) {
		expires = cap
	}
	// expires_in is a further upper bound; avoid overflow from an untrusted response.
	if token.ExpiresIn < int64(time.Until(expires).Seconds()) {
		expires = time.Now().Add(time.Duration(token.ExpiresIn) * time.Second)
	}
	session, err := graphRandom()
	if err != nil {
		graphError(w, 503, "UNAVAILABLE")
		return
	}
	b.mu.Lock()
	b.pruneLocked(time.Now())
	if len(b.sessions) >= 128 {
		b.mu.Unlock()
		graphError(w, 429, "BUSY")
		return
	}
	if old, err := r.Cookie(graphSessionCookie); err == nil {
		delete(b.sessions, old.Value)
	}
	b.sessions[session] = graphSession{expires: expires, canWrite: b.c.WebWriteEnabled && canWrite, canDelete: b.c.WebWriteEnabled && canWrite && canDelete, canManageSchema: b.c.WebWriteEnabled && login.manageSchema && canManageSchema}
	b.mu.Unlock()
	graphCookie(w, graphSessionCookie, session, expires)
	http.Redirect(w, r, login.returnTo, http.StatusSeeOther)
}

func graphParams(r *http.Request, allowed ...string) (url.Values, error) {
	return graphParamsBound(r, 2048, allowed...)
}

func graphParamsBound(r *http.Request, maxLength int, allowed ...string) (url.Values, error) {
	q, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		return nil, memory.Fail("INVALID_QUERY", "Invalid query.")
	}
	known := map[string]bool{}
	for _, key := range allowed {
		known[key] = true
	}
	for key, values := range q {
		if !known[key] || len(values) != 1 || len(values[0]) > maxLength {
			return nil, memory.Fail("INVALID_QUERY", "Invalid query.")
		}
	}
	return q, nil
}
func graphLimit(q url.Values, key string, fallback int) (int, error) {
	if q.Get(key) == "" {
		return fallback, nil
	}
	n, err := strconv.Atoi(q.Get(key))
	if err != nil || n < 1 || n > 50 {
		return 0, memory.Fail("INVALID_QUERY", "Page size must be 1–50.")
	}
	return n, nil
}
func graphResult(w http.ResponseWriter, v any, err error) {
	if err == nil {
		writeJSON(w, 200, v)
		return
	}
	code := memory.Code(err)
	observeHTTPFailure(w, code, err)
	status := 400
	if code == "NOT_FOUND" {
		status = 404
	} else if code == "UNAVAILABLE" {
		status = 503
	}
	graphError(w, status, code)
}

// JavaScript cannot faithfully represent every JSON number. Keep the store's
// exact numeric spelling alongside the compatible assertion payload for display.
type graphWebAssertion struct {
	memory.Assertion
	ValueDisplay string `json:"value_display,omitempty"`
}
type graphWebPage struct {
	Items      []graphWebAssertion `json:"items"`
	NextCursor string              `json:"next_cursor,omitempty"`
}
type graphWebProfile struct {
	memory.EntityDetail
	Assertions *graphWebPage `json:"assertions,omitempty"`
}

func graphProfile(detail memory.EntityDetail) graphWebProfile {
	out := graphWebProfile{EntityDetail: detail}
	if detail.Assertions == nil {
		return out
	}
	out.Assertions = &graphWebPage{Items: []graphWebAssertion{}, NextCursor: detail.Assertions.NextCursor}
	for _, a := range detail.Assertions.Items {
		item := graphWebAssertion{Assertion: a}
		if a.Kind == "attribute" {
			value, err := json.Marshal(a.Value)
			if err == nil && len(value) > 0 && ((value[0] >= '0' && value[0] <= '9') || value[0] == '-') {
				item.ValueDisplay = string(value)
			}
		}
		out.Assertions.Items = append(out.Assertions.Items, item)
	}
	return out
}

// Keep numeric attribute values exact when a browser parses historical JSON.
func graphHistoryPage(page memory.HistoryPage, category string) memory.HistoryPage {
	if category != "assertion" {
		return page
	}
	display := func(value any) string {
		raw, err := json.Marshal(value)
		if err == nil && len(raw) > 0 && ((raw[0] >= '0' && raw[0] <= '9') || raw[0] == '-') {
			return string(raw)
		}
		return ""
	}
	if current, ok := page.Current.(memory.Assertion); ok {
		page.Current = graphWebAssertion{Assertion: current, ValueDisplay: display(current.Value)}
	}
	for i := range page.Items {
		if payload, ok := page.Items[i].Payload.(map[string]any); ok {
			if value := display(payload["value"]); value != "" {
				payload["value_display"] = value
			}
		}
	}
	return page
}

func (b *graphWeb) api(w http.ResponseWriter, r *http.Request) {
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
	defer cancel()
	if r.URL.Path == "/graph/api/session" {
		if _, err := graphParams(r); err != nil {
			graphResult(w, nil, err)
			return
		}
		writeJSON(w, 200, map[string]bool{"authenticated": true, "can_write": b.writable(r), "can_delete": b.deletable(r), "can_manage_schema": b.schemaWritable(r)})
		return
	}
	switch {
	case r.URL.Path == "/graph/api/journal":
		q, err := graphParams(r, "q", "entity_id", "tag", "kind", "content", "from", "to", "period", "focus", "calendar_month", "cursor", "limit")
		if err != nil {
			graphResult(w, nil, err)
			return
		}
		limit, err := graphLimit(q, "limit", 30)
		if err != nil {
			graphResult(w, nil, err)
			return
		}
		reader, ok := b.store.(memory.JournalReader)
		if !ok {
			graphError(w, 501, "UNSUPPORTED")
			return
		}
		page, err := reader.Journal(ctx, b.c.Subject, memory.JournalQuery{Text: q.Get("q"), EntityID: q.Get("entity_id"), Tag: q.Get("tag"), Kind: q.Get("kind"), Content: q.Get("content"), From: q.Get("from"), To: q.Get("to"), Period: q.Get("period"), Focus: q.Get("focus"), CalendarMonth: q.Get("calendar_month"), Cursor: q.Get("cursor"), Limit: limit})
		graphResult(w, page, err)
	case r.URL.Path == "/graph/api/journal/tags":
		q, err := graphParams(r, "q")
		if err != nil {
			graphResult(w, nil, err)
			return
		}
		reader, ok := b.store.(memory.JournalReader)
		if !ok {
			graphError(w, 501, "UNSUPPORTED")
			return
		}
		tags, err := reader.JournalTags(ctx, b.c.Subject, q.Get("q"))
		graphResult(w, tags, err)
	case r.URL.Path == "/graph/api/exploration":
		q, err := graphParamsBound(r, 32768, "id", "filter", "cursor", "at")
		if err != nil || !memory.ValidID(q.Get("id")) || len(q.Get("filter")) > 32768 {
			graphError(w, 400, "INVALID_QUERY")
			return
		}
		filters := memory.ExplorationFilters{}
		decoder := json.NewDecoder(strings.NewReader(q.Get("filter")))
		decoder.DisallowUnknownFields()
		if !strings.HasPrefix(strings.TrimSpace(q.Get("filter")), "{") || !json.Valid([]byte(q.Get("filter"))) || decoder.Decode(&filters) != nil {
			graphError(w, 400, "INVALID_QUERY")
			return
		}
		store, ok := b.store.(memory.EntityProfileReader)
		if !ok {
			graphError(w, 501, "UNSUPPORTED")
			return
		}
		page, err := store.EntityProfile(ctx, b.c.Subject, memory.EntityProfileQuery{ID: q.Get("id"), Sections: []string{"assertions"}, GraphCursor: q.Get("cursor"), GraphLimit: 50, Exploration: &filters, At: q.Get("at")})
		graphResult(w, graphProfile(page), err)
	case r.URL.Path == "/graph/api/schema":
		q, err := graphParams(r, "category", "cursor", "limit")
		if err != nil {
			graphResult(w, nil, err)
			return
		}
		limit, err := graphLimit(q, "limit", 50)
		if err != nil {
			graphResult(w, nil, err)
			return
		}
		store, ok := b.store.(memory.GraphStore)
		if !ok {
			graphError(w, 501, "UNSUPPORTED")
			return
		}
		page, err := store.GraphSchema(ctx, b.c.Subject, memory.SchemaQuery{Category: q.Get("category"), Cursor: q.Get("cursor"), Limit: limit})
		graphResult(w, page, err)
	case r.URL.Path == "/graph/api/quality":
		q, err := graphParams(r, "category", "cursor", "limit")
		if err != nil {
			graphResult(w, nil, err)
			return
		}
		limit, err := graphLimit(q, "limit", 20)
		if err != nil {
			graphResult(w, nil, err)
			return
		}
		reader, ok := b.store.(interface {
			GraphQuality(context.Context, string, memory.QualityQuery) (memory.QualityPage, error)
		})
		if !ok {
			graphError(w, 501, "UNSUPPORTED")
			return
		}
		page, err := reader.GraphQuality(ctx, b.c.Subject, memory.QualityQuery{Category: q.Get("category"), Cursor: q.Get("cursor"), Limit: limit})
		graphResult(w, page, err)
	case r.URL.Path == "/graph/api/period":
		q, err := graphParams(r, "from", "to")
		if err != nil {
			graphResult(w, nil, err)
			return
		}
		start, end, _, err := memory.Period(q.Get("from"))
		if err != nil {
			graphError(w, 400, "INVALID_DATE")
			return
		}
		if raw := q.Get("to"); raw != "" {
			_, end, _, err = memory.Period(raw)
			if err != nil {
				graphError(w, 400, "INVALID_DATE")
				return
			}
		}
		a, _ := time.Parse(time.RFC3339, start)
		z, _ := time.Parse(time.RFC3339, end)
		if !z.After(a) {
			graphError(w, 400, "INVALID_DATE")
			return
		}
		writeJSON(w, 200, map[string]string{"start": start, "end": end})
	case r.URL.Path == "/graph/api/history":
		q, err := graphParams(r, "category", "id", "before_version", "limit")
		if err != nil {
			graphResult(w, nil, err)
			return
		}
		category, id := q.Get("category"), q.Get("id")
		if !memory.ValidID(id) || (category != "entity" && category != "assertion" && category != "memory") {
			graphError(w, 400, "INVALID_QUERY")
			return
		}
		limit, err := graphLimit(q, "limit", 5)
		if err != nil {
			graphResult(w, nil, err)
			return
		}
		var before int64
		if raw := q.Get("before_version"); raw != "" {
			before, err = strconv.ParseInt(raw, 10, 64)
			if err != nil || before < 1 {
				graphError(w, 400, "INVALID_QUERY")
				return
			}
		}
		reader, ok := b.store.(interface {
			GraphHistory(context.Context, string, memory.HistoryQuery) (memory.HistoryPage, error)
		})
		if !ok {
			graphError(w, 501, "UNSUPPORTED")
			return
		}
		page, err := reader.GraphHistory(ctx, b.c.Subject, memory.HistoryQuery{Category: category, ID: id, BeforeVersion: before, Limit: limit})
		graphResult(w, graphHistoryPage(page, category), err)
	case r.URL.Path == "/graph/api/entities":
		q, err := graphParams(r, "q", "kind", "cursor", "limit", "sort")
		if err != nil {
			graphResult(w, nil, err)
			return
		}
		limit, err := graphLimit(q, "limit", 20)
		if err != nil {
			graphResult(w, nil, err)
			return
		}
		query := memory.EntityQuery{Name: q.Get("q"), Kind: q.Get("kind"), Cursor: q.Get("cursor"), Limit: limit}
		order := q.Get("sort")
		if order != "" {
			if order != "name" && order != "created-desc" && order != "created-asc" && order != "activity-desc" && order != "relevance" {
				graphError(w, 400, "INVALID_QUERY")
				return
			}
			reader, ok := b.store.(interface {
				EntitySearch(context.Context, string, memory.EntityQuery, string) (memory.EntitySearchPage, error)
			})
			if ok {
				page, err := reader.EntitySearch(ctx, b.c.Subject, query, order)
				graphResult(w, page, err)
				return
			}
			if order != "name" {
				graphError(w, 501, "UNSUPPORTED")
				return
			}
		}
		page, err := b.store.Entities(ctx, b.c.Subject, query)
		graphResult(w, page, err)
	case strings.HasPrefix(r.URL.Path, "/graph/api/assertions/"):
		id := strings.TrimPrefix(r.URL.Path, "/graph/api/assertions/")
		if _, err := graphParams(r); err != nil || !memory.ValidID(id) {
			graphError(w, 400, "INVALID_QUERY")
			return
		}
		store, ok := b.store.(memory.GraphStore)
		if !ok {
			graphError(w, 501, "UNSUPPORTED")
			return
		}
		out, err := store.GetAssertion(ctx, b.c.Subject, id)
		graphResult(w, out, err)
	case strings.HasPrefix(r.URL.Path, "/graph/api/entities/"):
		id := strings.TrimPrefix(r.URL.Path, "/graph/api/entities/")
		if strings.HasSuffix(id, "/family") {
			id = strings.TrimSuffix(id, "/family")
			q, err := graphParams(r, "after")
			if err != nil || !memory.ValidID(id) || (q.Get("after") != "" && !memory.ValidID(q.Get("after"))) {
				graphError(w, 400, "INVALID_QUERY")
				return
			}
			reader, ok := b.store.(memory.FamilyReader)
			if !ok {
				graphError(w, 501, "UNSUPPORTED")
				return
			}
			page, err := reader.FamilyPage(ctx, b.c.Subject, id, q.Get("after"))
			graphResult(w, page, err)
			return
		}
		if strings.HasSuffix(id, "/neighbors") {
			id = strings.TrimSuffix(id, "/neighbors")
			if _, err := graphParams(r); err != nil || !memory.ValidID(id) {
				graphError(w, 400, "INVALID_QUERY")
				return
			}
			reader, ok := b.store.(interface {
				EntityNeighborhood(context.Context, string, string) (memory.Neighborhood, error)
			})
			if !ok {
				graphError(w, 501, "UNSUPPORTED")
				return
			}
			result, err := reader.EntityNeighborhood(ctx, b.c.Subject, id)
			graphResult(w, result, err)
			return
		}
		if !memory.ValidID(id) {
			graphError(w, 400, "INVALID_QUERY")
			return
		}
		q, err := graphParams(r, "cursor", "graph_cursor", "limit", "graph_limit")
		if err != nil {
			graphResult(w, nil, err)
			return
		}
		limit, err := graphLimit(q, "limit", 20)
		if err != nil {
			graphResult(w, nil, err)
			return
		}
		graphLimit, err := graphLimit(q, "graph_limit", 20)
		if err != nil {
			graphResult(w, nil, err)
			return
		}
		store, ok := b.store.(memory.EntityProfileReader)
		if !ok {
			graphError(w, 501, "UNSUPPORTED")
			return
		}
		detail, err := store.EntityProfile(ctx, b.c.Subject, memory.EntityProfileQuery{ID: id, Cursor: q.Get("cursor"), GraphCursor: q.Get("graph_cursor"), Limit: limit, GraphLimit: graphLimit})
		graphResult(w, graphProfile(detail), err)
	default:
		http.NotFound(w, r)
	}
}
