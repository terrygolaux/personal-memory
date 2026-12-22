package server

import (
	"encoding/json"
	"strings"
	"testing"

	"personal-memory/internal/memory"
)

func TestAssertionPropertiesMCPCRUDSchemasScopesAndQueries(t *testing.T) {
	c, h, key, _, logs := domainHandler(t, "domain-v1")
	admin := signed(t, key, c, "memory:admin", nil)
	read := signed(t, key, c, "memory:read", nil)
	input := map[string]any{
		"request_key": memory.UUID(),
		"entities":    []any{map[string]any{"ref": "person", "create": map[string]any{"kind": "person", "given_names": []string{"Fictional"}, "family_name": "Person"}}, map[string]any{"ref": "company", "create": map[string]any{"name": "Fictional Company", "kind": "organization"}}},
		"definitions": []any{map[string]any{"category": "relation", "name": "EMPLOYED_BY", "description": "Fictional employment", "subject_kinds": []string{"person"}, "object_kinds": []string{"organization"}, "properties": map[string]any{
			"is_current":      map[string]any{"description": "Explicitly reported current situation", "value_type": "boolean"},
			"workload_pct":    map[string]any{"description": "Reported workload", "value_type": "number"},
			"validity_status": map[string]any{"description": "Reported temporal state", "value_type": "string", "enum": []string{"ongoing", "ended", "unknown"}},
			"opaque_number":   map[string]any{"description": "Exact numeric code", "value_type": "number", "enum": []any{json.Number("9007199254740992"), json.Number("9007199254740993")}},
		}}},
		"assertions": []any{map[string]any{"ref": "job", "kind": "relation", "type": "EMPLOYED_BY", "subject_id": "$person", "object_id": "$company", "properties": map[string]any{"is_current": true, "workload_pct": 100, "validity_status": "ongoing", "opaque_number": json.Number("9007199254740993")}}},
		"source":     map[string]any{"original_text": "PRIVATE_PROPERTY_EVIDENCE_273 explicitly reports a fictional ongoing job and workload."},
	}
	if failure := domainCall(t, h, read, "record_knowledge", input, nil); !strings.Contains(failure, "INSUFFICIENT_SCOPE") {
		t.Fatal("property write scope bypass", failure)
	}
	var receipt memory.DomainReceipt
	if failure := domainCall(t, h, admin, "record_knowledge", input, &receipt); failure != "" {
		t.Fatal("typed property creation schema", failure)
	}
	id := ""
	for _, object := range receipt.Objects {
		if object.Ref == "job" {
			id = object.ID
		}
	}
	if id == "" {
		t.Fatal("missing assertion")
	}
	var schema memory.SchemaPage
	if failure := domainCall(t, h, read, "get_schema", map[string]any{"category": "relation", "name": "EMPLOYED_BY"}, &schema); failure != "" || len(schema.Items) != 1 || len(schema.Items[0].Properties) != 4 {
		t.Fatal("property schema discovery", failure, memory.JSON(schema))
	}
	query := map[string]any{"corpus": "assertions", "type": "EMPLOYED_BY", "properties": []any{map[string]any{"name": "is_current", "op": "eq", "value": true}}}
	var results memory.DomainPage
	if failure := domainCall(t, h, read, "search_knowledge", query, &results); failure != "" || len(results.Items) != 1 {
		t.Fatal("search property schema", failure, memory.JSON(results))
	}
	patch := map[string]any{"request_key": memory.UUID(), "changes": []any{map[string]any{"category": "assertion", "id": id, "expected_version": 1, "patch": map[string]any{"properties": map[string]any{"is_current": false, "workload_pct": 0, "validity_status": nil}}}}, "change_source": map[string]any{"original_text": "Fictional correction: false, zero and remove temporal label."}}
	if failure := domainCall(t, h, admin, "correct_knowledge", patch, &receipt); failure != "" {
		t.Fatal("merge/delete property patch schema", failure)
	}
	if failure := domainCall(t, h, admin, "correct_knowledge", patch, &receipt); failure != "" {
		t.Fatal("property correction retry", failure)
	}
	raw := rpc(t, h, read, "tools/call", map[string]any{"name": "read_objects", "arguments": map[string]any{"objects": []any{map[string]any{"category": "assertion", "id": id}}}})
	if !strings.Contains(raw.Body.String(), "9007199254740993") || !strings.Contains(raw.Body.String(), `"is_current":false`) || !strings.Contains(raw.Body.String(), `"workload_pct":0`) {
		t.Fatal("HTTP lost typed property or rounded numeric evidence", raw.Body.String())
	}
	var count memory.KnowledgeResponse
	structured := map[string]any{"queries": []any{map[string]any{"key": "jobs", "aggregate": "count", "match": []any{map[string]any{"types": []string{"EMPLOYED_BY"}, "properties": []any{map[string]any{"name": "is_current", "op": "eq", "value": false}, map[string]any{"name": "workload_pct", "op": "eq", "value": 0}}}}}}}
	if failure := domainCall(t, h, read, "query_knowledge", structured, &count); failure != "" || count.Results[0].Error != "" || count.Results[0].Groups[0].Count != 1 {
		t.Fatal("structured property filter schema", failure, memory.JSON(count))
	}
	for _, properties := range []any{map[string]any{"typo": true}, map[string]any{"is_current": 1}, map[string]any{"is_current": map[string]any{"nested": true}}, []any{true}} {
		bad := map[string]any{"request_key": memory.UUID(), "changes": []any{map[string]any{"category": "assertion", "id": id, "expected_version": 2, "patch": map[string]any{"properties": properties}}}, "change_source": map[string]any{"original_text": "Fictional invalid correction"}}
		if failure := domainCall(t, h, admin, "correct_knowledge", bad, nil); failure == "" {
			t.Fatal("invalid property accepted by MCP", memory.JSON(properties))
		}
	}
	// Existing types gain properties through the same administrative tools.
	definition := map[string]any{"category": "relation", "name": "EMPLOYED_BY", "description": "Fictional employment", "subject_kinds": []string{"person"}, "object_kinds": []string{"organization"}, "properties": map[string]any{
		"is_current":    map[string]any{"description": "Current", "value_type": "boolean"},
		"workload_pct":  map[string]any{"description": "Workload", "value_type": "number"},
		"opaque_number": map[string]any{"description": "Code", "value_type": "number", "enum": []any{json.Number("9007199254740992"), json.Number("9007199254740993")}},
		"contract_type": map[string]any{"description": "Employment contract", "value_type": "string", "enum": []string{"CDI", "CDD"}},
	}}
	var preview memory.GraphPreview
	plan := map[string]any{"changes": []any{map[string]any{"action": "revise_type", "category": "relation", "name": "EMPLOYED_BY", "expected_version": 1, "definition": definition}}, "source": map[string]any{"original_text": "Fictional schema evolution adding a contract property and removing the unused temporal label."}}
	if failure := domainCall(t, h, admin, "plan_graph_changes", plan, &preview); failure != "" || preview.PlanID == "" || !strings.Contains(memory.JSON(preview), "contract_type") {
		t.Fatal("property definition preview", failure, memory.JSON(preview))
	}
	if failure := domainCall(t, h, admin, "apply_graph_changes", map[string]any{"request_key": memory.UUID(), "plan_id": preview.PlanID}, nil); failure != "" {
		t.Fatal("property definition revision", failure)
	}
	patch["request_key"] = memory.UUID()
	patch["changes"] = []any{map[string]any{"category": "assertion", "id": id, "expected_version": 2, "patch": map[string]any{"properties": map[string]any{"contract_type": "CDI"}}}}
	if failure := domainCall(t, h, admin, "correct_knowledge", patch, nil); failure != "" {
		t.Fatal("new property value", failure)
	}
	patch["request_key"] = memory.UUID()
	patch["changes"] = []any{map[string]any{"category": "assertion", "id": id, "expected_version": 3, "patch": map[string]any{"properties": nil}}}
	if failure := domainCall(t, h, admin, "correct_knowledge", patch, nil); failure != "" {
		t.Fatal("clear properties schema", failure)
	}
	if strings.Contains(logs.String(), "PRIVATE_PROPERTY_EVIDENCE_273") || strings.Contains(logs.String(), "contract_type") || strings.Contains(logs.String(), "9007199254740993") {
		t.Fatal("property content leaked into logs")
	}
}
