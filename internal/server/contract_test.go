package server

import (
	"bytes"
	"context"
	"crypto/rsa"
	"encoding/json"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"personal-memory/internal/memory"
	"regexp"
	"sort"
	"strings"
	"testing"

	"github.com/auth0/go-jwt-middleware/v2/validator"
)

// Explicit opt-in export for documentation; normal test runs write only fixtures
// under t.TempDir. These artifacts contain schemas/examples, never stored data.
func domainArtifact(t *testing.T, name string, raw []byte) {
	t.Helper()
	dir := os.Getenv("MEMORY_CONTRACT_ARTIFACT_DIR")
	if dir == "" {
		return
	}
	var pretty bytes.Buffer
	if err := json.Indent(&pretty, raw, "", "  "); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name), append(pretty.Bytes(), '\n'), 0644); err != nil {
		t.Fatal(err)
	}
}

func domainHandler(t *testing.T, catalog string) (Config, http.Handler, *rsa.PrivateKey, *memory.SQLite, *bytes.Buffer) {
	t.Helper()
	c, _, key, s, _ := graphHandler(t)
	c.MCPCatalog = catalog
	v, err := validator.New(func(context.Context) (interface{}, error) { return &key.PublicKey, nil }, validator.RS256, c.Issuer, []string{c.Resource}, validator.WithCustomClaims(func() validator.CustomClaims { return &claims{} }))
	if err != nil {
		t.Fatal(err)
	}
	logs := &bytes.Buffer{}
	return c, Handler(c, s, FromValidator(c, v), slog.New(slog.NewJSONHandler(logs, nil))), key, s, logs
}
func domainCall(t *testing.T, h http.Handler, token, name string, args, out any) string {
	t.Helper()
	r := rpc(t, h, token, "tools/call", map[string]any{"name": name, "arguments": args})
	var b struct {
		Result struct {
			IsError bool            `json:"isError"`
			Data    json.RawMessage `json:"structuredContent"`
			Content []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
		Error json.RawMessage `json:"error"`
	}
	if err := json.Unmarshal(r.Body.Bytes(), &b); err != nil {
		t.Fatal(err)
	}
	if r.Code != 200 || len(b.Error) > 0 || b.Result.IsError {
		return r.Body.String()
	}
	if out != nil {
		if err := json.Unmarshal(b.Result.Data, out); err != nil {
			t.Fatal(name, err, r.Body)
		}
	}
	if len(b.Result.Content) != 1 || b.Result.Content[0].Text != string(b.Result.Data) {
		t.Fatal("MCP representations differ", r.Body)
	}
	return ""
}
func TestDomainMCPHTTPContractScopesSchemasAndPrivacy(t *testing.T) {
	c, h, key, s, logs := domainHandler(t, "domain-v1")
	admin := signed(t, key, c, "memory:admin", nil)
	read := signed(t, key, c, "memory:read", nil)
	listing := rpc(t, h, read, "tools/list", map[string]any{})
	domainArtifact(t, "domain-v1-tools.json", listing.Body.Bytes())
	for _, absent := range []string{"get_graph_schema", "get_memory", "admin-v1"} {
		if regexp.MustCompile(`\b` + regexp.QuoteMeta(absent) + `\b`).Match(listing.Body.Bytes()) {
			t.Fatal("catalogue refers to absent tool/profile", absent)
		}
	}
	var catalog struct {
		Result struct {
			Tools []struct {
				Name   string         `json:"name"`
				Input  map[string]any `json:"inputSchema"`
				Output map[string]any `json:"outputSchema"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(listing.Body.Bytes(), &catalog); err != nil {
		t.Fatal(err)
	}
	names := []string{}
	for _, tool := range catalog.Result.Tools {
		names = append(names, tool.Name)
		if tool.Input["type"] != "object" || tool.Output["type"] != "object" {
			t.Fatal("non-object schema root", tool.Name)
		}
		_ = resolveOutputSchema(tool.Output)
	}
	sort.Strings(names)
	want := []string{"apply_graph_changes", "begin_graph_import", "cancel_graph_transfer", "commit_graph_import", "correct_knowledge", "delete_objects", "export_graph", "get_graph_dependencies", "get_graph_history", "get_graph_overview", "get_graph_plan", "get_schema", "get_server_info", "plan_graph_changes", "query_knowledge", "read_objects", "record_knowledge", "search_entities", "search_knowledge", "stage_graph_import", "update_entity"}
	if memory.JSON(names) != memory.JSON(want) {
		t.Fatal("unexpected catalogue", names)
	}
	input := `{"request_key":"22222222-2222-4222-8222-222222222222","entities":[{"ref":"sub","create":{"name":"Abonnement Fictif","kind":"device"}}],"definitions":[{"category":"attribute","name":"PRICE","description":"Prix fictif","subject_kinds":["device"],"value_type":"number"}],"assertions":[{"ref":"price","kind":"attribute","type":"PRICE","subject_id":"$sub","value":9007199254740993}],"source":{"original_text":"PRIVATE_DOMAIN_HTTP_PROOF_712"}}`
	domainArtifact(t, "record-example.json", []byte(input))
	for _, scope := range []string{"memory:read", "memory:write", "memory:delete", "memory:read memory:write memory:delete"} {
		if failure := domainCall(t, h, signed(t, key, c, scope, nil), "record_knowledge", json.RawMessage(input), nil); !strings.Contains(failure, "INSUFFICIENT_SCOPE") {
			t.Fatal("record scope bypass", scope, failure)
		}
	}
	var receipt memory.DomainReceipt
	if failure := domainCall(t, h, admin, "record_knowledge", json.RawMessage(input), &receipt); failure != "" {
		t.Fatal(failure)
	}
	price, entity := "", ""
	for _, o := range receipt.Objects {
		if o.Ref == "price" {
			price = o.ID
		}
		if o.Ref == "sub" {
			entity = o.ID
		}
	}
	var search memory.DomainPage
	if failure := domainCall(t, h, read, "search_knowledge", map[string]any{"entity": map[string]any{"name": "Abonnement Fictif"}}, &search); failure != "" || len(search.Items) != 1 {
		t.Fatal("unified search", failure, memory.JSON(search))
	}
	raw := rpc(t, h, read, "tools/call", map[string]any{"name": "read_objects", "arguments": memory.DomainRead{Objects: []memory.DomainRef{{Category: "assertion", ID: price}}}})
	if !strings.Contains(raw.Body.String(), "9007199254740993") {
		t.Fatal("HTTP rounded opaque scalar", raw.Body)
	}
	patch := map[string]any{"request_key": memory.UUID(), "changes": []any{map[string]any{"category": "assertion", "id": price, "expected_version": 1, "patch": map[string]any{"value": 0, "valid_from": nil}}}, "change_source": map[string]any{"original_text": "Correction fictive à zéro"}}
	if failure := domainCall(t, h, signed(t, key, c, "memory:write", nil), "correct_knowledge", patch, nil); !strings.Contains(failure, "INSUFFICIENT_SCOPE") {
		t.Fatal(failure)
	}
	if failure := domainCall(t, h, admin, "correct_knowledge", patch, &receipt); failure != "" {
		t.Fatal("partial patch schema", failure)
	}
	for _, args := range []any{map[string]any{"objects": []any{map[string]any{"category": "assertion", "id": price}}, "owner": "other"}, map[string]any{"objects": []any{map[string]any{"category": "type", "id": price}}}} {
		if failure := domainCall(t, h, read, "read_objects", args, nil); failure == "" {
			t.Fatal("invalid read accepted")
		}
	}
	patch["request_key"] = memory.UUID()
	patch["changes"] = []any{map[string]any{"category": "assertion", "id": price, "expected_version": 2, "patch": map[string]any{"source": map[string]any{"original_text": "replacement"}}}}
	if failure := domainCall(t, h, admin, "correct_knowledge", patch, nil); failure == "" {
		t.Fatal("source patch accepted")
	}
	update := memory.DomainEntityUpdate{RequestKey: memory.UUID(), ID: entity, ExpectedVersion: 1, AddAliases: []string{"Alias fictif"}, Source: memory.Source{OriginalText: "Fictional alias"}}
	if failure := domainCall(t, h, signed(t, key, c, "memory:write", nil), "update_entity", update, &receipt); failure != "" {
		t.Fatal(failure)
	}
	del := memory.DomainDelete{RequestKey: memory.UUID(), Objects: []memory.DomainDeleteTarget{{Category: "assertion", ID: price, ExpectedVersion: 2}}}
	if failure := domainCall(t, h, signed(t, key, c, "memory:write", nil), "delete_objects", del, nil); !strings.Contains(failure, "INSUFFICIENT_SCOPE") {
		t.Fatal(failure)
	}
	if failure := domainCall(t, h, signed(t, key, c, "memory:delete", nil), "delete_objects", del, &receipt); failure != "" {
		t.Fatal(failure)
	}
	if failure := domainCall(t, h, admin, "record_knowledge", json.RawMessage(input), nil); !strings.Contains(failure, "MEMORY_PURGED") {
		t.Fatal("purged creation replay", failure)
	}
	var info ServerInfo
	if failure := domainCall(t, h, read, "get_server_info", map[string]any{}, &info); failure != "" || info.Catalog != "domain-v1" || info.SchemaVersion == nil || *info.SchemaVersion != memory.GraphStorageSchemaVersion {
		t.Fatal("catalog identity", failure, info)
	}
	var schema memory.SchemaPage
	if failure := domainCall(t, h, read, "get_schema", map[string]any{}, &schema); failure != "" {
		t.Fatal(failure)
	}
	var queries memory.KnowledgeResponse
	if failure := domainCall(t, h, read, "query_knowledge", memory.KnowledgeRequest{Queries: []memory.KnowledgeQuery{{Key: "count", Match: []memory.KnowledgeMatch{{Types: []string{"PRICE"}}}, Aggregate: "count"}}}, &queries); failure != "" {
		t.Fatal(failure)
	}
	if strings.Contains(logs.String(), "PRIVATE_DOMAIN_HTTP_PROOF_712") || strings.Contains(logs.String(), admin) || strings.Contains(logs.String(), "Abonnement Fictif") {
		t.Fatal("private content leaked to logs")
	}
	if !strings.Contains(logs.String(), `"operation":"search_knowledge"`) {
		t.Fatal("unknown tool classification", logs.String())
	}
	version, err := s.GraphSchemaVersion(context.Background())
	if err != nil || version != memory.GraphStorageSchemaVersion {
		t.Fatal("schema changed", version, err)
	}
	t.Logf("domain-v1 tools/list HTTP JSON: %d bytes; tools=%d", listing.Body.Len(), len(names))
}

func TestDomainCatalogConfigurationAndAdministration(t *testing.T) {
	t.Setenv("MEMORY_MCP_RESOURCE_URL", "https://memory.test/mcp")
	t.Setenv("MEMORY_OAUTH_ISSUER", "https://issuer.test/")
	t.Setenv("MEMORY_ALLOWED_SUBJECT", "owner")
	t.Setenv("MEMORY_STORE", "sqlite")
	for _, catalog := range []string{"", "domain-v1"} {
		t.Setenv("MEMORY_MCP_CATALOG", catalog)
		c, err := Load()
		if err != nil || c.MCPCatalog != "domain-v1" {
			t.Fatal("domain-v1 is not the catalogue", catalog, c.MCPCatalog, err)
		}
	}
	for _, catalog := range []string{"legacy", "admin-v1", "invalid"} {
		t.Setenv("MEMORY_MCP_CATALOG", catalog)
		if _, err := Load(); err == nil {
			t.Fatal("removed or invalid catalogue accepted", catalog)
		}
	}
	c, h, key, _, _ := domainHandler(t, "domain-v1")
	token := signed(t, key, c, "memory:admin", nil)
	r := rpc(t, h, token, "tools/list", map[string]any{})
	var listing struct {
		Result struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(r.Body.Bytes(), &listing); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, tool := range listing.Result.Tools {
		seen[tool.Name] = true
	}
	for _, name := range []string{"plan_graph_changes", "apply_graph_changes", "get_graph_history", "export_graph", "begin_graph_import", "stage_graph_import", "commit_graph_import", "cancel_graph_transfer", "get_graph_overview", "get_graph_dependencies", "get_graph_plan"} {
		if !seen[name] {
			t.Fatal("missing admin capability", name)
		}
	}
	var plan memory.GraphPreview
	if failure := domainCall(t, h, token, "plan_graph_changes", memory.ChangeSet{Source: memory.Source{OriginalText: "Fictional administrative preview"}, Changes: []memory.GraphChange{{Action: "create_entity", Kind: "person", Name: "Admin Démo"}}}, &plan); failure != "" {
		t.Fatal("admin plan", failure)
	}
	if failure := domainCall(t, h, token, "apply_graph_changes", map[string]any{"request_key": memory.UUID(), "plan_id": plan.PlanID}, nil); failure != "" {
		t.Fatal("admin apply", failure)
	}
}
