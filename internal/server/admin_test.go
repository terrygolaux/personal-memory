package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"personal-memory/internal/memory"
	"strings"
	"testing"
)

func TestAdminMCPScopesAnnotationsAndLifecycle(t *testing.T) {
	c, h, key, _, logs := graphHandler(t)
	changes := memory.ChangeSet{Source: memory.Source{OriginalText: "PRIVATE_ADMIN_SOURCE_91f"}, Changes: []memory.GraphChange{{Action: "create_entity", Kind: "person", Name: "Fictional person"}}}
	for _, scopes := range []string{"memory:read", "memory:write", "memory:delete", "memory:read memory:write memory:delete"} {
		r := rpc(t, h, signed(t, key, c, scopes, map[string]any{"permissions": []string{"memory:admin"}}), "tools/call", map[string]any{"name": "plan_graph_changes", "arguments": changes})
		if !strings.Contains(r.Body.String(), "INSUFFICIENT_SCOPE") {
			t.Fatalf("admin permission bypass: %s", r.Body)
		}
	}
	token := signed(t, key, c, "memory:admin", nil)
	call := func(name string, args, out any) {
		t.Helper()
		r := rpc(t, h, token, "tools/call", map[string]any{"name": name, "arguments": args})
		var body struct {
			Result struct {
				IsError bool            `json:"isError"`
				Data    json.RawMessage `json:"structuredContent"`
			} `json:"result"`
			Error json.RawMessage `json:"error"`
		}
		if err := json.Unmarshal(r.Body.Bytes(), &body); err != nil || r.Code != 200 || body.Result.IsError || len(body.Error) > 0 {
			t.Fatalf("%s: %s", name, r.Body)
		}
		if err := json.Unmarshal(body.Result.Data, out); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	var plan memory.GraphPlan
	call("plan_graph_changes", changes, &plan)
	var entities memory.DomainPage
	call("search_entities", memory.DomainEntityQuery{Query: "Fictional"}, &entities)
	if len(entities.Items) != 0 {
		t.Fatal("preview persisted")
	}
	request := memory.ApplyGraphPlan{RequestKey: memory.UUID(), PlanID: plan.PlanID}
	var applied, replayed memory.GraphApplied
	call("apply_graph_changes", request, &applied)
	call("apply_graph_changes", request, &replayed)
	if memory.Hash(applied) != memory.Hash(replayed) {
		t.Fatal("MCP replay failed")
	}
	id := strings.TrimPrefix(plan.Impact.Affected[0], "entity:")
	var entity memory.DomainReadPage
	call("read_objects", memory.DomainRead{Objects: []memory.DomainRef{{Category: "entity", ID: id}}}, &entity)
	if len(entity.Items) != 1 || entity.Items[0].Version != 1 || !strings.Contains(memory.JSON(entity.Items[0].Data), "source") {
		t.Fatal("missing entity administration metadata")
	}
	// Admin authorizes the ordinary read/write/delete tools as alternatives.
	var recorded memory.DomainReceipt
	call("record_knowledge", memory.DomainRecord{RequestKey: memory.UUID(), Entities: []memory.DomainBinding{{Ref: "person", ID: id}},
		Definitions: []memory.GraphType{{Category: "attribute", Name: "ENABLED", Description: "Fictional enabled", SubjectKinds: []string{"person"}, ValueType: "boolean"}},
		Memories:    []memory.DomainNewMemory{{Ref: "evidence", Kind: "fact", MemoryContent: memory.MemoryContent{Text: "Fictional evidence", Entities: []memory.EntityReference{{ID: "$person", Role: "subject"}}}}},
		Assertions:  []memory.DomainNewAssertion{{Ref: "enabled", AssertionContent: memory.AssertionContent{Kind: "attribute", Type: "ENABLED", SubjectID: "$person", Value: false}}},
		Source:      changes.Source}, &recorded)
	targets := []memory.DomainDeleteTarget{}
	for _, object := range recorded.Objects {
		if object.Category == "memory" || object.Category == "assertion" {
			targets = append(targets, memory.DomainDeleteTarget{Category: object.Category, ID: object.ID, ExpectedVersion: object.Version})
		}
	}
	if len(targets) != 2 {
		t.Fatal("recording receipt incomplete", memory.JSON(recorded))
	}
	aliases := []string{"École fictive"}
	plan = memory.GraphPlan{}
	call("plan_graph_changes", memory.ChangeSet{Source: changes.Source, Changes: []memory.GraphChange{{Action: "update_entity", ID: id, ExpectedVersion: 1, GivenNames: testGivenNames("Renamed person"), Aliases: &aliases}}}, &plan)
	call("apply_graph_changes", memory.ApplyGraphPlan{RequestKey: memory.UUID(), PlanID: plan.PlanID}, &applied)
	call("search_entities", memory.DomainEntityQuery{Query: "ÉCOLE"}, &entities)
	if len(entities.Items) != 1 || entities.Items[0].ID != id {
		t.Fatal("Unicode alias resolution failed")
	}
	var history memory.HistoryPage
	call("get_graph_history", memory.HistoryQuery{Category: "entity", ID: id}, &history)
	if len(history.Items) != 1 {
		t.Fatal("missing full history")
	}
	var export memory.GraphExport
	call("export_graph", memory.GraphExportQuery{}, &export)
	if export.FormatVersion != 1 || len(export.Entries) < 5 {
		t.Fatal("missing exported graph/history")
	}
	var deleted memory.DomainReceipt
	call("delete_objects", memory.DomainDelete{RequestKey: memory.UUID(), Objects: targets}, &deleted)
	if !deleted.Deleted {
		t.Fatal("admin deletion not applied")
	}
	// Bad subject is rejected by the verifier before any administration.
	r := rpc(t, h, signed(t, key, c, "memory:admin", map[string]any{"sub": "another-owner"}), "tools/call", map[string]any{"name": "plan_graph_changes", "arguments": changes})
	if r.Code != 401 {
		t.Fatal("wrong owner accepted")
	}
	metadata := httptest.NewRecorder()
	h.ServeHTTP(metadata, httptest.NewRequest(http.MethodGet, "https://memory.test/.well-known/oauth-protected-resource/mcp", nil))
	if !strings.Contains(metadata.Body.String(), "memory:admin") {
		t.Fatal("admin discovery missing")
	}
	r = rpc(t, h, token, "tools/list", map[string]any{})
	var list struct {
		Result struct {
			Tools []struct {
				Name        string `json:"name"`
				Annotations struct {
					ReadOnly    bool `json:"readOnlyHint"`
					Destructive bool `json:"destructiveHint"`
					Idempotent  bool `json:"idempotentHint"`
				} `json:"annotations"`
				Meta map[string]any `json:"_meta"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(r.Body.Bytes(), &list); err != nil {
		t.Fatal(err)
	}
	for _, tool := range list.Result.Tools {
		switch tool.Name {
		case "plan_graph_changes":
			if !tool.Annotations.ReadOnly || tool.Annotations.Idempotent {
				t.Fatal("preview annotations incorrect")
			}
		case "apply_graph_changes":
			if tool.Annotations.ReadOnly || !tool.Annotations.Destructive || !tool.Annotations.Idempotent {
				t.Fatal("apply annotations incorrect")
			}
		case "export_graph":
			if !tool.Annotations.ReadOnly || !strings.Contains(memory.JSON(tool.Meta), "memory:admin") {
				t.Fatal("export annotation incorrect")
			}
		case "read_objects":
			if !strings.Contains(memory.JSON(tool.Meta), "memory:read") || !strings.Contains(memory.JSON(tool.Meta), "memory:admin") {
				t.Fatal("scope alternatives missing")
			}
		}
	}
	if strings.Contains(logs.String(), changes.Source.OriginalText) || strings.Contains(logs.String(), token) {
		t.Fatal("private source/token logged")
	}
}
