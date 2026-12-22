package server

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"github.com/modelcontextprotocol/go-sdk/auth"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	"log/slog"
	"personal-memory/internal/buildinfo"
	"personal-memory/internal/memory"
	"slices"
	"time"
)

func boolean(b bool) *bool { return &b }
func register[In any](s *mcp.Server, c Config, logger *slog.Logger, name, description, scope string, destructive bool, fn func(context.Context, string, In) (any, error), adminAlternative ...bool) {
	read := scope == "memory:read" || name == "plan_graph_changes" || name == "export_graph" || name == "get_graph_plan"
	schemes := []any{map[string]any{"type": "oauth2", "scopes": []string{scope}}}
	allowAdmin := len(adminAlternative) > 0 && adminAlternative[0]
	if allowAdmin {
		schemes = append(schemes, map[string]any{"type": "oauth2", "scopes": []string{"memory:admin"}})
	}
	tool := &mcp.Tool{Name: name, Description: description, Annotations: &mcp.ToolAnnotations{ReadOnlyHint: read, IdempotentHint: name != "plan_graph_changes", DestructiveHint: boolean(destructive), OpenWorldHint: boolean(false)}, Meta: mcp.Meta{"securitySchemes": schemes}}
	tool.OutputSchema = domainOutputSchema(name)
	outputContract := resolveOutputSchema(tool.OutputSchema)
	tool.InputSchema = domainInputSchema(name)
	mcp.AddTool(s, tool, func(ctx context.Context, req *mcp.CallToolRequest, a In) (*mcp.CallToolResult, any, error) {
		if o, ok := ctx.Value(observationKey{}).(*observation); ok {
			o.handled = true
		}
		principal := auth.TokenInfoFromContext(ctx)
		if req.Extra != nil && req.Extra.TokenInfo != nil {
			principal = req.Extra.TokenInfo
		}
		if principal == nil || principal.UserID != c.Subject || (!slices.Contains(principal.Scopes, scope) && !(allowAdmin && slices.Contains(principal.Scopes, "memory:admin"))) {
			observeFailure(ctx, "INSUFFICIENT_SCOPE", nil)
			challenge := `Bearer resource_metadata="` + c.MetadataURL + `", scope="` + scope + `", error="insufficient_scope"`
			out := map[string]any{"error": "INSUFFICIENT_SCOPE", "message": "Authorize the permission required by this tool."}
			return &mcp.CallToolResult{IsError: true, Meta: mcp.Meta{"mcp/www_authenticate": []string{challenge}}}, out, nil
		}
		// Schema validation remains in the SDK. Decode the original arguments again
		// because its default application coerces opaque numeric values to float64.
		if req.Params != nil && len(req.Params.Arguments) > 0 {
			var exact In
			decoder := json.NewDecoder(bytes.NewReader(req.Params.Arguments))
			decoder.UseNumber()
			decoder.DisallowUnknownFields()
			if err := decoder.Decode(&exact); err != nil {
				observeFailure(ctx, "INVALID_INPUT", nil)
				return &mcp.CallToolResult{IsError: true}, map[string]any{"error": "INVALID_INPUT", "message": "Arguments do not match the tool contract."}, nil
			}
			a = exact
		}
		ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
		defer cancel()
		out, e := fn(ctx, principal.UserID, a)
		if e != nil {
			code := memory.Code(e)
			message := "The operation could not complete; retry shortly using the same request key for a write."
			var app *memory.Error
			if errors.As(e, &app) {
				message = app.Message
			}
			message = domainErrorMessage(code, message)
			observeFailure(ctx, code, e)
			failure := map[string]any{"error": code, "message": message}
			if app != nil && app.Details != nil {
				failure["details"] = app.Details
			}
			return &mcp.CallToolResult{IsError: true}, failure, nil
		}
		b, e := json.Marshal(out)
		if e != nil {
			observeFailure(ctx, "INTERNAL", e)
			return &mcp.CallToolResult{IsError: true}, map[string]any{"error": "INTERNAL"}, nil
		}
		if len(b) > 64000 {
			observeFailure(ctx, "RESPONSE_TOO_LARGE", nil)
			return &mcp.CallToolResult{IsError: true}, map[string]any{"error": "RESPONSE_TOO_LARGE", "message": "Reduce the page size."}, nil
		}
		// Validate a disposable representation, then send the original bytes in
		// both MCP representations. Validation must never alter stored evidence.
		var validation any
		if e = json.Unmarshal(b, &validation); e != nil || outputContract.Validate(validation) != nil {
			observeFailure(ctx, "INTERNAL", e)
			return &mcp.CallToolResult{IsError: true}, map[string]any{"error": "INTERNAL"}, nil
		}
		observeResult(ctx, out)
		return &mcp.CallToolResult{StructuredContent: json.RawMessage(b), Content: []mcp.Content{&mcp.TextContent{Text: string(b)}}}, nil, nil
	})
}

// ServerInfo keeps application provenance distinct from the connected storage schema.
type ServerInfo struct {
	buildinfo.Info
	Catalog       string `json:"catalog,omitempty"`
	SchemaVersion *int   `json:"schema_version" jsonschema:"Connected graph schema version; null when the backend has no graph schema."`
}

// MCP serves the domain-v1 catalogue, the only supported MCP contract.
func MCP(c Config, store memory.Store, logger *slog.Logger) *mcp.Server {
	return domainMCP(c, store, logger)
}
