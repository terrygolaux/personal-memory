package server

import (
	"context"
	"encoding/json"
	"net/http"
	"personal-memory/internal/buildinfo"
	"personal-memory/internal/memory"
	"strings"
	"testing"
)

func TestServerInfoPermissionsAndIdentity(t *testing.T) {
	c, h, key, store := fixture(t)
	before := graphState(t, store)
	for _, tc := range []struct {
		name, token string
		wantHTTP    int
		denied      bool
	}{
		{"anonymous", "", http.StatusUnauthorized, true},
		{"write is not read", signed(t, key, c, "memory:write", nil), http.StatusOK, true},
		{"existing read permission", signed(t, key, c, "memory:read", nil), http.StatusOK, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := rpc(t, h, tc.token, "tools/call", map[string]any{"name": "get_server_info", "arguments": map[string]any{}})
			if r.Code != tc.wantHTTP {
				t.Fatalf("unexpected status: %d %s", r.Code, r.Body)
			}
			if tc.denied {
				if r.Code == http.StatusOK && !strings.Contains(r.Body.String(), "INSUFFICIENT_SCOPE") {
					t.Fatalf("write permission allowed metadata read: %s", r.Body)
				}
				return
			}
			var body struct {
				Result struct {
					IsError bool       `json:"isError"`
					Info    ServerInfo `json:"structuredContent"`
				} `json:"result"`
			}
			if err := json.Unmarshal(r.Body.Bytes(), &body); err != nil || body.Result.IsError || memory.JSON(body.Result.Info.Info) != memory.JSON(buildinfo.Current()) || body.Result.Info.Catalog != "domain-v1" || body.Result.Info.SchemaVersion == nil || *body.Result.Info.SchemaVersion != memory.GraphStorageSchemaVersion {
				t.Fatalf("incorrect server build metadata: %s", r.Body)
			}
			init := rpc(t, h, tc.token, "initialize", map[string]any{"protocolVersion": "2025-11-25", "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "server-info-test", "version": "1"}})
			var initialized struct {
				Result struct {
					ServerInfo struct {
						Name, Version string
					} `json:"serverInfo"`
				} `json:"result"`
			}
			if err := json.Unmarshal(init.Body.Bytes(), &initialized); err != nil || initialized.Result.ServerInfo.Version != body.Result.Info.Version || initialized.Result.ServerInfo.Name != body.Result.Info.Name {
				t.Fatalf("tool and initialization disagree: %s", init.Body)
			}
		})
	}
	if graphState(t, store) != before {
		t.Fatal("metadata read wrote to the memory store")
	}
	readToken := signed(t, key, c, "memory:read", nil)
	bad := rpc(t, h, readToken, "tools/call", map[string]any{"name": "get_server_info", "arguments": map[string]any{"owner": "other"}})
	if !strings.Contains(bad.Body.String(), `"isError":true`) {
		t.Fatalf("unexpected input accepted: %s", bad.Body)
	}
	catalog := rpc(t, h, readToken, "tools/list", map[string]any{})
	var listing struct {
		Result struct {
			Tools []struct {
				Name        string `json:"name"`
				Annotations struct {
					ReadOnly    bool `json:"readOnlyHint"`
					Idempotent  bool `json:"idempotentHint"`
					Destructive bool `json:"destructiveHint"`
				} `json:"annotations"`
				OutputSchema json.RawMessage `json:"outputSchema"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(catalog.Body.Bytes(), &listing); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, tool := range listing.Result.Tools {
		if tool.Name == "get_server_info" {
			found = true
			if !tool.Annotations.ReadOnly || !tool.Annotations.Idempotent || tool.Annotations.Destructive || !strings.Contains(string(tool.OutputSchema), "revision") || !strings.Contains(string(tool.OutputSchema), "built_at") || !strings.Contains(string(tool.OutputSchema), "schema_version") {
				t.Fatalf("incorrect metadata contract: %+v", tool)
			}
		}
	}
	if !found {
		t.Fatal("server info missing from the catalogue")
	}
}

func TestServerInfoAdminReadDoesNotMutateGraph(t *testing.T) {
	c, h, key, store, _ := graphHandler(t)
	before, err := store.GraphOverview(context.Background(), c.Subject)
	if err != nil {
		t.Fatal(err)
	}
	r := rpc(t, h, signed(t, key, c, "memory:admin", nil), "tools/call", map[string]any{"name": "get_server_info", "arguments": map[string]any{}})
	if r.Code != http.StatusOK || !strings.Contains(r.Body.String(), `"structuredContent"`) || strings.Contains(r.Body.String(), `"isError":true`) {
		t.Fatalf("existing graph admin permission denied metadata: %s", r.Body)
	}
	var body struct {
		Result struct {
			Info ServerInfo `json:"structuredContent"`
		} `json:"result"`
	}
	if err := json.Unmarshal(r.Body.Bytes(), &body); err != nil || body.Result.Info.SchemaVersion == nil || *body.Result.Info.SchemaVersion != before.SchemaVersion {
		t.Fatalf("wrong connected schema: %s", r.Body)
	}
	after, err := store.GraphOverview(context.Background(), c.Subject)
	if err != nil || memory.Hash(before) != memory.Hash(after) {
		t.Fatal("metadata read changed graph counts or capabilities")
	}
}
