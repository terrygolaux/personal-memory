package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"personal-memory/internal/memory"
	"strings"
	"sync"
	"testing"
	"time"

	sqlite3 "github.com/mattn/go-sqlite3"
	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

const logPrivate = "PRIVATE_LOG_SENTINEL_8b19"

func logFixture(t *testing.T) (Config, *memory.SQLite, auth.TokenVerifier, *bytes.Buffer, *slog.Logger) {
	t.Helper()
	c := Config{Subject: "owner", Resource: "https://memory.test/mcp", Host: "memory.test", Origin: "https://memory.test", Issuer: "https://issuer.test/", MetadataURL: "https://memory.test/.well-known/oauth-protected-resource/mcp"}
	s, err := memory.OpenSQLite(filepath.Join(t.TempDir(), "logs.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close(context.Background()) })
	if err := s.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	verify := func(_ context.Context, token string, _ *http.Request) (*auth.TokenInfo, error) {
		scopes := []string{"memory:read"}
		if token == logPrivate {
			scopes = append(scopes, "memory:write", "memory:admin", "memory:delete")
		} else if token != "read-only" {
			return nil, auth.ErrInvalidToken
		}
		return &auth.TokenInfo{UserID: c.Subject, Scopes: scopes, Expiration: time.Now().Add(time.Hour)}, nil
	}
	buf := &bytes.Buffer{}
	return c, s, verify, buf, slog.New(slog.NewJSONHandler(buf, nil))
}

func logRows(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	var rows []map[string]any
	for _, line := range bytes.Split(bytes.TrimSpace(buf.Bytes()), []byte("\n")) {
		if len(line) == 0 {
			continue
		}
		var row map[string]any
		if err := json.Unmarshal(line, &row); err != nil {
			t.Fatalf("not JSON: %s", line)
		}
		for _, key := range []string{"time", "level", "msg", "event_schema", "request_id", "version", "revision", "duration_ms", "result", "code"} {
			if row[key] == nil {
				t.Fatalf("missing %s: %s", key, line)
			}
		}
		if row["event_schema"] != float64(1) || row["duration_ms"].(float64) < 0 {
			t.Fatal("invalid measurements", row)
		}
		rows = append(rows, row)
	}
	return rows
}

func logEvent(t *testing.T, rows []map[string]any, event string) map[string]any {
	t.Helper()
	var found map[string]any
	for _, row := range rows {
		if row["msg"] == event {
			if found != nil {
				t.Fatalf("duplicate %s", event)
			}
			found = row
		}
	}
	if found == nil {
		t.Fatalf("missing %s: %v", event, rows)
	}
	return found
}

func assertPrivateLogs(t *testing.T, buf *bytes.Buffer, extra ...string) {
	t.Helper()
	for _, secret := range append([]string{logPrivate}, extra...) {
		if secret != "" && strings.Contains(buf.String(), secret) {
			t.Fatalf("private value logged: %q", secret)
		}
	}
}

func TestLoggingMCPPaginationCorrelationAndPrivacy(t *testing.T) {
	c, s, verify, buf, logger := logFixture(t)
	var ids []string
	for _, suffix := range []string{" A", " B"} {
		e, err := createEntity(context.Background(), s, c.Subject, memory.DomainNewEntity{Kind: "person", Name: logPrivate + suffix}, memory.Source{OriginalText: logPrivate})
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, e.ID)
	}
	h := Handler(c, s, verify, logger)
	out := rpc(t, h, logPrivate, "tools/call", map[string]any{"name": "search_entities", "arguments": map[string]any{"query": logPrivate, "limit": 1}})
	if out.Code != 200 {
		t.Fatal(out.Code)
	}
	rows := logRows(t, buf)
	m, transport := logEvent(t, rows, "mcp_request"), logEvent(t, rows, "http_request")
	if len(rows) != 2 || m["operation"] != "search_entities" || m["access"] != "read" || m["result"] != "success" {
		t.Fatal(rows)
	}
	if m["request_id"] != transport["request_id"] || m["request_id"] != out.Header().Get("X-Request-ID") {
		t.Fatal("lost correlation", rows)
	}
	if transport["response_bytes"] != float64(out.Body.Len()) || m["result_bytes"].(float64) <= 0 {
		t.Fatal("wrong byte counts", rows)
	}
	if m["storage_calls"] != float64(1) || m["storage_duration_ms"].(float64) <= 0 || m["storage_duration_ms"].(float64) > m["duration_ms"].(float64) {
		t.Fatal("missing storage measurement", m)
	}
	if transport["storage_duration_ms"] != nil {
		t.Fatal("MCP transport misrepresented as storage operation")
	}
	profile := m["profile"].(map[string]any)
	if profile["limit"] != float64(1) || profile["page"] != false {
		t.Fatal(profile)
	}
	counts := m["response"].(map[string]any)
	if counts["result_count"] != float64(1) || counts["has_more"] != true {
		t.Fatal(counts)
	}
	var reply struct {
		Result struct {
			Structured memory.DomainPage `json:"structuredContent"`
		} `json:"result"`
	}
	if json.Unmarshal(out.Body.Bytes(), &reply) != nil || reply.Result.Structured.NextCursor == "" {
		t.Fatal("missing cursor")
	}
	cursor, firstID := reply.Result.Structured.NextCursor, m["request_id"]
	assertPrivateLogs(t, buf, append(ids, cursor)...)
	buf.Reset()
	rpc(t, h, logPrivate, "tools/call", map[string]any{"name": "search_entities", "arguments": map[string]any{"query": logPrivate, "limit": 1, "cursor": cursor}})
	m = logEvent(t, logRows(t, buf), "mcp_request")
	if m["profile"].(map[string]any)["page"] != true || m["request_id"] == firstID {
		t.Fatal("continuation not distinguishable", m)
	}
	assertPrivateLogs(t, buf, append(ids, cursor)...)

	buf.Reset()
	rpc(t, h, logPrivate, "tools/call", map[string]any{"name": "read_objects", "arguments": map[string]any{"objects": []map[string]any{{"category": "entity", "id": ids[0]}}}})
	m = logEvent(t, logRows(t, buf), "mcp_request")
	if m["operation"] != "read_objects" || m["access"] != "read" || m["result"] != "success" || m["response"].(map[string]any)["result_count"] != float64(1) {
		t.Fatal("targeted read not measured", m)
	}
	assertPrivateLogs(t, buf, ids...)
}

type logSearchFailure struct {
	*memory.SQLite
	mode string
}

func (s logSearchFailure) DomainSearch(context.Context, string, memory.DomainSearch) (memory.DomainPage, error) {
	switch s.mode {
	case "timeout":
		return memory.DomainPage{}, fmt.Errorf("%s: %w", logPrivate, context.DeadlineExceeded)
	case "large":
		return memory.DomainPage{Items: []memory.DomainObject{{Category: "memory", ID: memory.UUID(), Version: 1, Data: strings.Repeat(logPrivate, 6000)}}, Scope: map[string]any{}, Complete: true}, nil
	case "panic":
		panic(logPrivate)
	}
	return memory.DomainPage{Items: []memory.DomainObject{}, Scope: map[string]any{}, Complete: true}, nil
}

func TestLoggingMCPFailureCoverage(t *testing.T) {
	c, s, verify, buf, logger := logFixture(t)
	for _, tc := range []struct {
		name, token, operation, mode, code, level string
		input                                     any
	}{
		{"scope", "read-only", "record_knowledge", "", "INSUFFICIENT_SCOPE", "WARN", map[string]any{"request_key": memory.UUID(), "memories": []any{map[string]any{"kind": "fact", "text": logPrivate}}, "source": map[string]any{"original_text": logPrivate}}},
		{"schema", logPrivate, "search_knowledge", "", "INVALID_INPUT", "WARN", map[string]any{"limit": logPrivate, "text": logPrivate}},
		{"unknown", logPrivate, logPrivate, "", "UNKNOWN_TOOL", "WARN", map[string]any{"name": logPrivate}},
		{"timeout", logPrivate, "search_knowledge", "timeout", "UNAVAILABLE", "ERROR", map[string]any{"text": logPrivate}},
		{"large", logPrivate, "search_knowledge", "large", "RESPONSE_TOO_LARGE", "WARN", map[string]any{"text": "fictional"}},
		{"panic", logPrivate, "search_knowledge", "panic", "INTERNAL", "ERROR", map[string]any{"text": "fictional"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			buf.Reset()
			var store memory.Store = s
			if tc.mode != "" {
				store = logSearchFailure{SQLite: s, mode: tc.mode}
			}
			h := Handler(c, store, verify, logger)
			out := rpc(t, h, tc.token, "tools/call", map[string]any{"name": tc.operation, "arguments": tc.input})
			m := logEvent(t, logRows(t, buf), "mcp_request")
			if m["code"] != tc.code || m["level"] != tc.level || m["result"] == "success" {
				t.Fatal(m)
			}
			if tc.mode == "timeout" && m["cause"] != "deadline_exceeded" {
				t.Fatal(m)
			}
			if tc.mode == "panic" && strings.Contains(out.Body.String(), logPrivate) {
				t.Fatal("panic exposed to client")
			}
			assertPrivateLogs(t, buf)
		})
	}
	buf.Reset()
	out := rpc(t, Handler(c, s, verify, logger), logPrivate, "tools/list", map[string]any{})
	var catalog struct {
		Result struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		} `json:"result"`
	}
	if json.Unmarshal(out.Body.Bytes(), &catalog) != nil || len(catalog.Result.Tools) != 21 {
		t.Fatal("missing catalog")
	}
	for _, tool := range catalog.Result.Tools {
		if !knownTool(tool.Name) || toolAccess(tool.Name) == "unknown" {
			t.Fatalf("tool %s missing from logging contract", tool.Name)
		}
	}
}

func TestLoggingWebReadsWritesAndOAuthPrivacy(t *testing.T) {
	c, s, verify, buf, logger := logFixture(t)
	c.WebWriteEnabled = true
	b := newGraphWeb(c, s, verify)
	h := httpLogging(b, logger)
	session := strings.Repeat("s", 43)
	b.sessions[session] = graphSession{expires: time.Now().Add(time.Hour), canWrite: true}
	cookie := &http.Cookie{Name: graphSessionCookie, Value: session}
	e, err := createEntity(context.Background(), s, c.Subject, memory.DomainNewEntity{Kind: "person", Name: logPrivate}, memory.Source{OriginalText: logPrivate})
	if err != nil {
		t.Fatal(err)
	}
	out := graphRequest(h, "GET", "/graph/api/entities?q="+logPrivate+"&limit=1&sort=created-desc", cookie)
	row := logEvent(t, logRows(t, buf), "http_request")
	if out.Code != 200 || row["response"].(map[string]any)["result_count"] != float64(1) || row["storage_calls"] != float64(1) {
		t.Fatal(row)
	}
	if row["profile"].(map[string]any)["sort"] != "created-desc" || row["access"] != "read" {
		t.Fatal(row)
	}
	assertPrivateLogs(t, buf, e.ID, session)
	buf.Reset()
	graphRequest(h, "GET", "/graph/api/entities/"+e.ID, cookie)
	row = logEvent(t, logRows(t, buf), "http_request")
	if row["route"] != "/graph/api/entities/{id}" {
		t.Fatal(row)
	}
	assertPrivateLogs(t, buf, e.ID)
	for _, version := range []int{1, 1} {
		buf.Reset()
		input := memory.EntityUpdate{RequestKey: memory.UUID(), ID: e.ID, ExpectedVersion: int64(version), GivenNames: testGivenNames(logPrivate + " renamed"), Source: memory.Source{OriginalText: logPrivate}}
		r := httptest.NewRequest("POST", c.Origin+"/graph/api/write/entity", strings.NewReader(memory.JSON(input)))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", c.Origin)
		r.AddCookie(cookie)
		out := httptest.NewRecorder()
		h.ServeHTTP(out, r)
		row := logEvent(t, logRows(t, buf), "http_request")
		if out.Code != 200 && out.Code != 409 {
			t.Fatal(out.Code)
		}
		if row["access"] != "write" || row["storage_writes"].(float64) < 1 {
			t.Fatal(row)
		}
		if out.Code == 409 && (row["code"] != "VERSION_CONFLICT" || row["level"] != "WARN") {
			t.Fatal(row)
		}
		assertPrivateLogs(t, buf, e.ID, input.RequestKey, session)
	}
	buf.Reset()
	r := httptest.NewRequest("GET", c.Origin+"/graph/auth/callback?code="+logPrivate+"&state="+logPrivate, nil)
	r.Header.Set("X-Request-ID", logPrivate)
	r.Header.Set("Authorization", "Bearer "+logPrivate)
	r.AddCookie(cookie)
	out = httptest.NewRecorder()
	h.ServeHTTP(out, r)
	row = logEvent(t, logRows(t, buf), "http_request")
	if row["code"] != "LOGIN_FAILED" || out.Header().Get("X-Request-ID") == logPrivate {
		t.Fatal(row)
	}
	assertPrivateLogs(t, buf, session)
}

type logProbeFailure struct{ *memory.SQLite }

func (logProbeFailure) Ping(context.Context) error {
	return fmt.Errorf("%s: %w", logPrivate, context.DeadlineExceeded)
}

func TestLoggingHTTPQuietPathsErrorsAndIsolation(t *testing.T) {
	c, s, verify, buf, logger := logFixture(t)
	h := Handler(c, s, verify, logger)
	for _, route := range []string{"/health/live", "/health/ready"} {
		graphRequest(h, "GET", route)
	}
	if buf.Len() != 0 {
		t.Fatal("healthy probes logged")
	}
	h = Handler(c, logProbeFailure{s}, verify, logger)
	out := graphRequest(h, "GET", "/health/ready")
	row := logEvent(t, logRows(t, buf), "http_request")
	if out.Code != 503 || row["result"] != "error" || row["cause"] != "deadline_exceeded" {
		t.Fatal(row)
	}
	assertPrivateLogs(t, buf)
	buf.Reset()
	h = Handler(c, s, verify, logger)
	out = rpc(t, h, "", "tools/list", map[string]any{})
	if out.Code != 401 || len(logRows(t, buf)) != 1 {
		t.Fatal("unauthenticated request missing")
	}
	buf.Reset()
	r := httptest.NewRequest(logPrivate, c.Origin+"/"+logPrivate+"?q="+logPrivate, nil)
	out = httptest.NewRecorder()
	h.ServeHTTP(out, r)
	row = logEvent(t, logRows(t, buf), "http_request")
	if row["route"] != "unknown" || row["method"] != "OTHER" {
		t.Fatal(row)
	}
	assertPrivateLogs(t, buf)
	buf.Reset()
	var wg sync.WaitGroup
	for range 6 {
		wg.Go(func() {
			rpc(t, h, logPrivate, "tools/call", map[string]any{"name": "search_entities", "arguments": map[string]any{}})
		})
	}
	wg.Wait()
	correlations := map[string]int{}
	for _, row := range logRows(t, buf) {
		correlations[row["request_id"].(string)]++
	}
	if len(correlations) != 6 {
		t.Fatal("requests share IDs", correlations)
	}
	for _, count := range correlations {
		if count != 2 {
			t.Fatal("missing correlation pair", correlations)
		}
	}
}

type failingLogWriter struct{ header http.Header }

func (w *failingLogWriter) Header() http.Header     { return w.header }
func (*failingLogWriter) WriteHeader(int)           {}
func (*failingLogWriter) Write([]byte) (int, error) { return 2, errors.New(logPrivate) }

func TestLoggingHTTPPanicAndPartialWrite(t *testing.T) {
	_, _, _, buf, logger := logFixture(t)
	h := httpLogging(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { panic(logPrivate) }), logger)
	out := graphRequest(h, "GET", "/graph/api/session")
	row := logEvent(t, logRows(t, buf), "http_request")
	if out.Code != 500 || row["cause"] != "panic" || row["level"] != "ERROR" {
		t.Fatal(row)
	}
	assertPrivateLogs(t, buf)
	buf.Reset()
	h = httpLogging(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, map[string]string{"text": logPrivate}) }), logger)
	h.ServeHTTP(&failingLogWriter{header: http.Header{}}, httptest.NewRequest("GET", "https://memory.test/graph/api/session", nil))
	row = logEvent(t, logRows(t, buf), "http_request")
	if row["code"] != "RESPONSE_WRITE_FAILED" || row["response_bytes"] != float64(2) || row["level"] != "ERROR" {
		t.Fatal(row)
	}
	assertPrivateLogs(t, buf)
}

func TestLoggingMCPOutputFailures(t *testing.T) {
	c, _, verify, buf, logger := logFixture(t)
	for _, output := range []any{map[string]any{"unexpected": logPrivate}, make(chan int)} {
		buf.Reset()
		s := mcp.NewServer(&mcp.Implementation{Name: "test", Version: "test"}, &mcp.ServerOptions{})
		s.AddReceivingMiddleware(mcpLogging(logger))
		register(s, c, logger, "search_knowledge", "Test output failures", "memory:read", false, func(context.Context, string, memory.DomainSearch) (any, error) { return output, nil })
		transport := mcp.NewStreamableHTTPHandler(func(*http.Request) *mcp.Server { return s }, &mcp.StreamableHTTPOptions{Stateless: true, JSONResponse: true})
		h := httpLogging(auth.RequireBearerToken(verify, nil)(transport), logger)
		out := rpc(t, h, logPrivate, "tools/call", map[string]any{"name": "search_knowledge", "arguments": map[string]any{}})
		row := logEvent(t, logRows(t, buf), "mcp_request")
		if row["code"] != "INTERNAL" || row["level"] != "ERROR" || !strings.Contains(out.Body.String(), `"isError":true`) {
			t.Fatal(row, out.Body)
		}
		assertPrivateLogs(t, buf)
	}
}

func TestLoggingProfilesBoundUntrustedValues(t *testing.T) {
	var input map[string]json.RawMessage
	if err := json.Unmarshal([]byte(`{"sections":["identity","PRIVATE_LOG_SENTINEL_8b19"],"kind":"PRIVATE_LOG_SENTINEL_8b19","graph_type":"PRIVATE_LOG_SENTINEL_8b19","limit":999999,"include_retracted":"PRIVATE_LOG_SENTINEL_8b19","cursor":"PRIVATE_LOG_SENTINEL_8b19","unknown":"PRIVATE_LOG_SENTINEL_8b19"}`), &input); err != nil {
		t.Fatal(err)
	}
	shape := queryShape("get_entity", input)
	if strings.Contains(memory.JSON(shape), logPrivate) || shape["limit"] != "invalid" || shape["include_retracted"] != nil || shape["page"] != true || shape["invalid_sections"] != true {
		t.Fatal(shape)
	}
	if safeCode(logPrivate) != "INTERNAL" || errorCause(errors.New(logPrivate)) != "internal" {
		t.Fatal("untrusted errors escaped classification")
	}
}

func TestLogFailureClassifiesErrorsWithoutTheirText(t *testing.T) {
	var app error = &memory.Error{Code: "NOT_FOUND", Message: logPrivate}
	for want, err := range map[string]error{
		"none":              nil,
		"deadline_exceeded": fmt.Errorf("%s: %w", logPrivate, context.DeadlineExceeded),
		"canceled":          fmt.Errorf("%s: %w", logPrivate, context.Canceled),
		"sqlite_busy":       fmt.Errorf("%s: %w", logPrivate, sqlite3.Error{Code: sqlite3.ErrBusy}),
		"sqlite_locked":     sqlite3.Error{Code: sqlite3.ErrLocked},
		"sqlite_constraint": sqlite3.Error{Code: sqlite3.ErrConstraint},
		"sqlite_corrupt":    sqlite3.Error{Code: sqlite3.ErrNotADB},
		"sqlite_io":         sqlite3.Error{Code: sqlite3.ErrIoErr},
		"sqlite_full":       sqlite3.Error{Code: sqlite3.ErrFull},
		"sqlite_readonly":   sqlite3.Error{Code: sqlite3.ErrReadonly},
		"sqlite_other":      sqlite3.Error{Code: sqlite3.ErrMisuse},
		"application":       app,
		"network":           &net.OpError{Op: "dial", Err: errors.New(logPrivate)},
		"network_timeout":   &net.DNSError{Err: logPrivate, IsTimeout: true},
		"internal":          errors.New(logPrivate),
	} {
		logs := &bytes.Buffer{}
		LogFailure(slog.New(slog.NewJSONHandler(logs, nil)), "startup_failed", err)
		if !strings.Contains(logs.String(), `"cause":"`+want+`"`) || strings.Contains(logs.String(), logPrivate) {
			t.Errorf("%s: %s", want, logs)
		}
	}
}
