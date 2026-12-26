package server

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"personal-memory/internal/buildinfo"
	"personal-memory/internal/memory"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/mattn/go-sqlite3"
	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"
)

type observationKey struct{}
type requestIDKey struct{}

// Only bounded classifications and measurements belong here. Never attach
// arguments, URLs, headers, error messages, sources or stored objects to a log.
type observation struct {
	code, cause string
	failed      bool
	handled     bool
	counts      map[string]any
	storage     *memory.StorageMetrics
}

func (o *observation) failure(code string, err error) {
	o.code = safeCode(code)
	o.cause = errorCause(err)
}

func observeFailure(ctx context.Context, code string, err error) {
	if o, ok := ctx.Value(observationKey{}).(*observation); ok {
		o.failure(code, err)
	}
}

func observeResult(ctx context.Context, v any) {
	if o, ok := ctx.Value(observationKey{}).(*observation); ok {
		o.counts = resultCounts(v)
	}
}

func observeHTTPFailure(w http.ResponseWriter, code string, err error) {
	if out, ok := w.(*observedWriter); ok {
		out.observation.failure(code, err)
	}
}

// LogFailure deliberately records a classification rather than err.Error().
func LogFailure(logger *slog.Logger, event string, err error) {
	logger.Error(event, "cause", errorCause(err))
}

func errorCause(err error) string {
	if err == nil {
		return "none"
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "deadline_exceeded"
	}
	if errors.Is(err, context.Canceled) {
		return "canceled"
	}
	var db sqlite3.Error
	if errors.As(err, &db) {
		switch db.Code {
		case sqlite3.ErrBusy:
			return "sqlite_busy"
		case sqlite3.ErrLocked:
			return "sqlite_locked"
		case sqlite3.ErrConstraint:
			return "sqlite_constraint"
		case sqlite3.ErrCorrupt, sqlite3.ErrNotADB:
			return "sqlite_corrupt"
		case sqlite3.ErrIoErr:
			return "sqlite_io"
		case sqlite3.ErrFull:
			return "sqlite_full"
		case sqlite3.ErrReadonly:
			return "sqlite_readonly"
		default:
			return "sqlite_other"
		}
	}
	var app *memory.Error
	if errors.As(err, &app) {
		return "application"
	}
	var network net.Error
	if errors.As(err, &network) {
		if network.Timeout() {
			return "network_timeout"
		}
		return "network"
	}
	return "internal"
}

func safeCode(code string) string {
	switch code {
	case "OK", "HTTP_ERROR", "RPC_ERROR", "INVALID_INPUT", "UNKNOWN_TOOL", "TOOL_ERROR", "INTERNAL", "UNAVAILABLE", "RESPONSE_TOO_LARGE", "RESPONSE_WRITE_FAILED", "RESPONSE_ENCODING_FAILED", "INSUFFICIENT_SCOPE",
		"INVALID_ORIGIN", "INVALID_TOKEN", "RATE_LIMITED", "BUSY", "REQUEST_TOO_LARGE", "INVALID_REQUEST", "METHOD_NOT_ALLOWED", "AUTH_REQUIRED", "LOGIN_FAILED", "WRITE_FORBIDDEN", "UNSUPPORTED",
		"BATCH_TOO_LARGE", "ENTITY_CONFLICT", "ENTITY_MERGED", "ENTITY_REFERENCED", "EXPORT_EXPIRED", "IDEMPOTENCY_CONFLICT", "IMPORT_CLOSED", "IMPORT_CONFLICT", "IMPORT_DEPENDENCY", "IMPORT_EXPIRED",
		"AMBIGUOUS_ENTITY", "INVALID_GRAPH", "INVALID_ASSERTION", "INVALID_CURSOR", "INVALID_DATE", "INVALID_ENTITY", "INVALID_IMPORT", "INVALID_PLAN", "INVALID_QUERY", "INVALID_REFERENCE", "INVALID_SOURCE", "INVALID_TYPE", "INVALID_VALUE", "LEGACY_ARCHIVE", "MEMORY_PURGED", "MIGRATION_REQUIRES_TYPE_RESTORE", "NOT_FOUND", "PLAN_APPLIED", "PLAN_EXPIRED", "PLAN_NOT_FOUND", "SESSION_LIMIT", "STALE_PLAN", "TRANSFER_TOO_LARGE", "TYPE_CONFLICT", "TYPE_LIMIT", "TYPE_MISMATCH", "TYPE_REFERENCED", "TYPE_RETIRED", "UNKNOWN_TYPE", "VERSION_CONFLICT":
		return code
	default:
		return "INTERNAL"
	}
}

// Keep the tool allowlist explicit: even an unknown tool name is untrusted text.
func knownTool(name string) bool {
	return toolAccess(name) != "unknown"
}

// toolAccess classifies the domain-v1 catalogue for request logs.
func toolAccess(name string) string {
	switch name {
	case "get_server_info", "search_entities", "search_knowledge", "read_objects", "get_schema", "query_knowledge",
		"export_graph", "plan_graph_changes", "get_graph_plan", "get_graph_history", "get_graph_overview", "get_graph_dependencies":
		return "read"
	case "record_knowledge", "correct_knowledge", "update_entity", "delete_objects", "apply_graph_changes",
		"begin_graph_import", "stage_graph_import", "commit_graph_import", "cancel_graph_transfer":
		return "write"
	}
	return "unknown"
}

func millis(d time.Duration) float64 { return float64(d) / float64(time.Millisecond) }

var loggingBuild = buildinfo.Current()

func (o *observation) emit(ctx context.Context, logger *slog.Logger, event string, started time.Time, attrs ...any) {
	result, level := "success", slog.LevelInfo
	if o.code != "" && o.code != "OK" {
		result, level = "rejected", slog.LevelWarn
		switch o.code {
		case "INTERNAL", "UNAVAILABLE", "RPC_ERROR", "TOOL_ERROR", "RESPONSE_WRITE_FAILED", "RESPONSE_ENCODING_FAILED":
			result, level = "error", slog.LevelError
		}
	} else {
		o.code = "OK"
	}
	if o.failed {
		result, level = "error", slog.LevelError
	}
	base := []any{"event_schema", 1, "request_id", ctx.Value(requestIDKey{}), "version", buildinfo.Version,
		"revision", loggingBuild.Revision, "duration_ms", millis(time.Since(started)), "result", result, "code", o.code}
	if o.cause != "" && o.cause != "none" {
		base = append(base, "cause", o.cause)
	}
	if o.storage != nil {
		m := o.storage.Snapshot()
		base = append(base, "storage_duration_ms", millis(m.Duration), "storage_calls", m.Calls, "storage_writes", m.Writes)
	}
	if o.counts != nil {
		base = append(base, "response", o.counts)
	}
	logger.Log(ctx, level, event, append(base, attrs...)...)
}

func mcpLogging(logger *slog.Logger) mcp.Middleware {
	return func(next mcp.MethodHandler) mcp.MethodHandler {
		return func(ctx context.Context, method string, req mcp.Request) (res mcp.Result, err error) {
			started := time.Now()
			if ctx.Value(requestIDKey{}) == nil {
				ctx = context.WithValue(ctx, requestIDKey{}, rand.Text())
			}
			ctx, metrics := memory.WithStorageMetrics(ctx)
			o := &observation{storage: metrics}
			ctx = context.WithValue(ctx, observationKey{}, o)
			operation, access := "protocol", "protocol"
			var shape map[string]any
			if method == "tools/call" {
				operation, access = "unknown", "unknown"
				if p, ok := req.GetParams().(*mcp.CallToolParamsRaw); ok && p != nil && knownTool(p.Name) {
					operation, access = p.Name, toolAccess(p.Name)
					var input map[string]json.RawMessage
					if json.Unmarshal(p.Arguments, &input) == nil {
						shape = queryShape(operation, input)
					}
				}
			}
			defer func() {
				if recover() != nil {
					o.code, o.cause = "INTERNAL", "panic"
					res, err = nil, &jsonrpc.Error{Code: jsonrpc.CodeInternalError, Message: "Internal error"}
				}
				if err != nil && o.code == "" {
					o.failure("RPC_ERROR", err)
					var rpcErr *jsonrpc.Error
					if errors.As(err, &rpcErr) && rpcErr.Code == jsonrpc.CodeInvalidParams {
						o.code, o.cause = "INVALID_INPUT", "validation"
					}
					if method == "tools/call" && operation == "unknown" {
						o.code = "UNKNOWN_TOOL"
					}
				}
				if r, ok := res.(*mcp.CallToolResult); ok && r != nil && r.IsError && o.code == "" {
					o.code = "TOOL_ERROR"
					if !o.handled {
						o.code, o.cause = "INVALID_INPUT", "validation"
					}
				}
				attrs := []any{"operation", operation, "access", access, "rpc_method", safeRPCMethod(method)}
				if shape != nil {
					attrs = append(attrs, "profile", shape)
				}
				if res != nil {
					if b, e := json.Marshal(res); e == nil {
						attrs = append(attrs, "result_bytes", len(b))
					} else {
						o.failure("RESPONSE_ENCODING_FAILED", e)
					}
				}
				o.emit(ctx, logger, "mcp_request", started, attrs...)
			}()
			return next(ctx, method, req)
		}
	}
}

func safeRPCMethod(method string) string {
	switch method {
	case "tools/call", "tools/list", "initialize", "ping", "notifications/initialized", "notifications/cancelled", "resources/list", "resources/templates/list", "prompts/list":
		return method
	default:
		return "other"
	}
}

// Build a finite profile using presence flags, bounded numbers and literal enums.
// Do not log unknown keys or arbitrary strings, including custom graph types.
func queryShape(operation string, in map[string]json.RawMessage) map[string]any {
	out := map[string]any{}
	filters := []string{}
	for _, key := range []string{"text", "name", "query", "id", "entity_id", "subject_id", "object_id", "context_id", "kind", "type", "graph_type", "category", "at", "from", "to", "start", "end", "period_label"} {
		if nonempty(in[key]) {
			filters = append(filters, key)
		}
	}
	out["filters"] = filters
	out["page"] = nonempty(in["cursor"]) || nonempty(in["before_version"])
	out["graph_page"] = nonempty(in["graph_cursor"])
	for _, key := range []string{"changes", "entries", "queries", "entities", "objects", "memories", "assertions", "definitions"} {
		if raw, ok := in[key]; ok {
			var items []json.RawMessage
			if json.Unmarshal(raw, &items) == nil && len(items) <= 50 {
				out[key+"_count"] = len(items)
			} else {
				out[key+"_count"] = "invalid"
			}
		}
	}
	for _, key := range []string{"limit", "graph_limit", "depth"} {
		if raw, ok := in[key]; ok {
			var n int
			if json.Unmarshal(raw, &n) == nil && n >= 0 && n <= 50 {
				out[key] = n
			} else {
				out[key] = "invalid"
			}
		}
	}
	for _, key := range []string{"include_retired"} {
		if raw, ok := in[key]; ok {
			var v bool
			if json.Unmarshal(raw, &v) == nil {
				out[key] = v
			} else {
				out[key] = "invalid"
			}
		}
	}
	if operation == "get_entity" {
		sections := []string{"identity", "memories", "assertions"}
		if raw, ok := in["sections"]; ok && string(raw) != "null" {
			var selected []string
			if json.Unmarshal(raw, &selected) != nil || len(selected) == 0 || len(selected) > 3 {
				sections = []string{"invalid"}
			} else {
				sections = []string{"identity"}
				for _, s := range selected {
					if !slices.Contains([]string{"identity", "memories", "assertions"}, s) {
						out["invalid_sections"] = true
					}
				}
				for _, s := range []string{"memories", "assertions"} {
					if slices.Contains(selected, s) {
						sections = append(sections, s)
					}
				}
			}
		}
		out["sections"] = sections
	}
	return out
}

func nonempty(raw json.RawMessage) bool {
	return len(raw) > 0 && string(raw) != "null" && string(raw) != `""` && string(raw) != "0"
}

func resultCounts(v any) map[string]any {
	page := func(n int, more bool) map[string]any { return map[string]any{"result_count": n, "has_more": more} }
	switch r := v.(type) {
	case memory.DomainPage:
		return page(len(r.Items), !r.Complete)
	case memory.DomainReadPage:
		return page(len(r.Items), !r.Complete)
	case memory.DomainReceipt:
		return page(len(r.Objects), false)
	case memory.KnowledgeResponse:
		n, failures, more := 0, 0, false
		for _, result := range r.Results {
			n += len(result.Facts) + len(result.Groups) + len(result.Memories)
			if result.Error != "" {
				failures++
			}
			more = more || result.NextCursor != ""
		}
		return map[string]any{"result_count": n, "has_more": more, "query_count": len(r.Results), "query_error_count": failures}
	case memory.Page:
		return page(len(r.Items), r.NextCursor != "")
	case memory.EntityPage:
		return page(len(r.Items), r.NextCursor != "")
	case memory.EntitySearchPage:
		return page(len(r.Items), r.NextCursor != "")
	case memory.GraphPage:
		return page(len(r.Items), r.NextCursor != "")
	case graphWebPage:
		return page(len(r.Items), r.NextCursor != "")
	case memory.SchemaPage:
		return page(len(r.Items), r.NextCursor != "")
	case memory.QualityPage:
		return page(len(r.Items), r.NextCursor != "")
	case memory.DependencyPage:
		return page(len(r.Items), r.NextCursor != "")
	case memory.HistoryPage:
		return page(len(r.Items), r.NextBeforeVersion != 0)
	case memory.GraphExport:
		return page(len(r.Entries), r.NextCursor != "")
	case memory.GraphPreview:
		return page(len(r.Impact.Effects), r.NextOffset != 0)
	case memory.EntityDetail:
		out := page(1+len(r.Memories.Items), r.Memories.NextCursor != "")
		out["identity_count"] = 1
		out["memory_count"] = len(r.Memories.Items)
		out["memories_has_more"] = r.Memories.NextCursor != ""
		if r.Assertions != nil {
			out["assertion_count"] = len(r.Assertions.Items)
			out["result_count"] = 1 + len(r.Memories.Items) + len(r.Assertions.Items)
			out["assertions_has_more"] = r.Assertions.NextCursor != ""
			out["has_more"] = r.Memories.NextCursor != "" || r.Assertions.NextCursor != ""
		}
		return out
	case graphWebProfile:
		return resultCounts(r.EntityDetail)
	case memory.Neighborhood:
		return map[string]any{"result_count": len(r.Groups), "neighbor_count": r.Total, "partial": r.Partial}
	case memory.Record, memory.Entity, memory.Assertion, memory.Deleted, memory.AssertionDetail:
		return page(1, false)
	}
	return nil
}

type observedWriter struct {
	http.ResponseWriter
	observation   *observation
	status, bytes int
}

func (w *observedWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }
func (w *observedWriter) WriteHeader(status int) {
	if status >= 100 && status < 200 {
		w.ResponseWriter.WriteHeader(status)
		return
	}
	if w.status == 0 {
		w.status = status
		w.ResponseWriter.WriteHeader(status)
	}
}
func (w *observedWriter) Write(b []byte) (int, error) {
	if w.status == 0 {
		w.WriteHeader(200)
	}
	n, err := w.ResponseWriter.Write(b)
	w.bytes += n
	if err != nil {
		w.observation.failure("RESPONSE_WRITE_FAILED", err)
	}
	return n, err
}
func (w *observedWriter) FlushError() error {
	if w.status == 0 {
		w.WriteHeader(200)
	}
	err := http.NewResponseController(w.ResponseWriter).Flush()
	if err != nil && !errors.Is(err, http.ErrNotSupported) {
		w.observation.failure("RESPONSE_WRITE_FAILED", err)
	}
	return err
}
func (w *observedWriter) Flush() { _ = w.FlushError() }

func normalizedRoute(path string) string {
	switch path {
	case sharePagePath, shareReadPath, shareListPath, sharePreviewPath, shareRevokePath, "/mcp", "/health/live", "/health/ready", "/.well-known/oauth-protected-resource", "/.well-known/oauth-protected-resource/mcp", "/graph", "/graph/", "/graph/auth/login", "/graph/auth/callback", "/graph/auth/logout", "/graph/api/session", "/graph/api/schema", "/graph/api/quality", "/graph/api/period", "/graph/api/history", "/graph/api/journal", "/graph/api/journal/tags", "/graph/api/entities", "/graph/api/write/entity", "/graph/api/write/relation", "/graph/api/write/relation/revise", "/graph/api/write/relation/properties", "/graph/api/write/attribute", "/graph/api/write/profile", "/graph/api/write/memory", "/graph/api/write/memory/revise", "/graph/api/write/memory/delete":
		return path
	}
	if strings.HasPrefix(path, "/graph/assets/") {
		return "/graph/assets/{asset}"
	}
	if strings.HasPrefix(path, "/graph/api/assertions/") {
		return "/graph/api/assertions/{id}"
	}
	if strings.HasPrefix(path, "/graph/api/entities/") {
		if strings.HasSuffix(path, "/family") {
			return "/graph/api/entities/{id}/family"
		}
		if strings.HasSuffix(path, "/neighbors") {
			return "/graph/api/entities/{id}/neighbors"
		}
		return "/graph/api/entities/{id}"
	}
	return "unknown"
}

func httpProfile(r *http.Request, route string) map[string]any {
	if !strings.HasPrefix(route, "/graph/api/") {
		return nil
	}
	q := r.URL.Query()
	in := map[string]json.RawMessage{}
	for _, key := range []string{"q", "kind", "category", "cursor", "graph_cursor", "limit", "graph_limit", "before_version", "from", "to", "start", "end"} {
		if !q.Has(key) {
			continue
		}
		name, value := key, q.Get(key)
		if key == "q" {
			name = "name"
		}
		if key == "limit" || key == "graph_limit" {
			if n, err := strconv.Atoi(value); err == nil && n >= 0 && n <= 50 {
				in[name] = json.RawMessage(strconv.Itoa(n))
			} else {
				in[name] = json.RawMessage(`"invalid"`)
			}
		} else {
			in[name], _ = json.Marshal(value)
		}
	}
	operation := ""
	if route == "/graph/api/entities/{id}" {
		operation = "get_entity"
	}
	shape := queryShape(operation, in)
	if route == "/graph/api/entities" {
		sort := q.Get("sort")
		if sort == "" {
			sort = "name"
		}
		if !slices.Contains([]string{"name", "created-desc", "created-asc", "activity-desc", "relevance"}, sort) {
			sort = "invalid"
		}
		shape["sort"] = sort
	}
	return shape
}

func httpLogging(next http.Handler, logger *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		started, route := time.Now(), normalizedRoute(r.URL.Path)
		ctx := context.WithValue(r.Context(), requestIDKey{}, rand.Text())
		ctx, metrics := memory.WithStorageMetrics(ctx)
		o := &observation{storage: metrics}
		if route == "/mcp" {
			o.storage = nil
		} // MCP operations have their own measurements.
		ctx = context.WithValue(ctx, observationKey{}, o)
		r = r.WithContext(ctx)
		out := &observedWriter{ResponseWriter: w, observation: o}
		out.Header().Set("X-Request-ID", ctx.Value(requestIDKey{}).(string))
		defer func() {
			aborted := false
			if p := recover(); p != nil {
				o.code, o.cause = "INTERNAL", "panic"
				aborted = p == http.ErrAbortHandler || out.status != 0
				if out.status == 0 && !aborted {
					writeJSON(out, 500, map[string]string{"error": "INTERNAL"})
				}
			}
			if out.status == 0 {
				out.status = 200
			}
			if out.status >= 400 && o.code == "" {
				o.code = "HTTP_ERROR"
			}
			if out.status >= 500 && o.cause == "" {
				o.cause = "internal"
			}
			o.failed = out.status >= 500 || o.cause == "panic"
			// Healthy probes and successful static assets add no useful usage signal.
			quiet := o.code == "" && out.status < 400 && (route == "/health/live" || route == "/health/ready" || route == "/graph/assets/{asset}")
			if !quiet {
				method := r.Method
				if !slices.Contains([]string{"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE", "OPTIONS"}, method) {
					method = "OTHER"
				}
				access := "other"
				if strings.HasPrefix(route, "/graph/api/") {
					access = "read"
					if strings.HasPrefix(route, "/graph/api/write/") {
						access = "write"
					}
				}
				if route == "/mcp" {
					access = "transport"
				}
				attrs := []any{"route", route, "method", method, "access", access, "status", out.status, "response_bytes", out.bytes}
				if shape := httpProfile(r, route); shape != nil {
					attrs = append(attrs, "profile", shape)
				}
				if out.status >= 500 && o.code == "HTTP_ERROR" {
					o.code = "UNAVAILABLE"
				}
				o.emit(ctx, logger, "http_request", started, attrs...)
			}
			if aborted {
				panic(http.ErrAbortHandler)
			}
		}()
		next.ServeHTTP(out, r)
	})
}
