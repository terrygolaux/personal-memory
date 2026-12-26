package server

import (
	"encoding/json"
	"fmt"
	"testing"

	"personal-memory/internal/memory"
)

// Limits are checked on the catalogue clients receive: those of nested objects
// can disappear without any error when the schema generator changes its layout.
func TestPublishedSchemasEnforceNestedLimits(t *testing.T) {
	c, h, key, _, _ := domainHandler(t, "domain-v1")
	listing := rpc(t, h, signed(t, key, c, "memory:read", nil), "tools/list", map[string]any{})
	var catalog struct {
		Result struct {
			Tools []struct {
				Name   string `json:"name"`
				Input  any    `json:"inputSchema"`
				Output any    `json:"outputSchema"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(listing.Body.Bytes(), &catalog); err != nil {
		t.Fatal(err)
	}
	inputs, outputs := map[string]any{}, map[string]any{}
	for _, tool := range catalog.Result.Tools {
		inputs[tool.Name], outputs[tool.Name] = tool.Input, tool.Output
	}

	type object = map[string]any
	repeat := func(value any, n int) []any {
		out := make([]any, n)
		for i := range out {
			out[i] = value
		}
		return out
	}
	id := memory.UUID()
	source := object{"original_text": "Fictional"}
	with := func(base object, key string, value any) object {
		out := object{key: value}
		for k, v := range base {
			if k != key {
				out[k] = v
			}
		}
		return out
	}
	match := object{"types": []any{"KNOWS"}}
	query := func(key string, value any) object {
		return object{"queries": []any{with(object{"key": "q", "match": []any{match}}, key, value)}}
	}
	clause := func(key string, value any) object { return query("match", []any{with(match, key, value)}) }
	comparison := object{"op": "eq", "value": 1}
	filter := object{"name": "level", "op": "eq", "value": true}
	search := func(filters ...any) object { return object{"type": "KNOWS", "properties": filters} }
	properties := func(n int) object {
		out := object{}
		for i := range n {
			out[fmt.Sprintf("p%d", i)] = i
		}
		return out
	}
	assertion := func(p any) object {
		return object{"request_key": id, "source": source, "assertions": []any{object{"kind": "relation", "type": "KNOWS", "subject_id": id, "object_id": id, "properties": p}}}
	}
	planned := func(p any) object {
		return object{"source": source, "changes": []any{object{"action": "create_assertion", "assertion": object{"kind": "relation", "type": "KNOWS", "subject_id": id, "object_id": id, "properties": p}}}}
	}
	definitions := func(p any) object {
		return object{"request_key": id, "source": source, "definitions": []any{object{"category": "relation", "name": "KNOWS", "description": "Fictional", "properties": p}}}
	}
	property := object{"description": "Fictional", "value_type": "number"}
	defined := func(key string, value any) object { return definitions(object{"level": with(property, key, value)}) }
	manyDefinitions := func(n int) object {
		out := object{}
		for name := range properties(n) {
			out[name] = property
		}
		return definitions(out)
	}
	large := []any{json.Number("9007199254740992"), json.Number("9007199254740993")}

	for _, tc := range []struct {
		tool, limit       string
		accepted, refused object
	}{
		{"query_knowledge", "queries", object{"queries": repeat(object{"key": "q"}, 10)}, object{"queries": repeat(object{"key": "q"}, 11)}},
		{"query_knowledge", "at least one query", object{"queries": repeat(object{"key": "q"}, 1)}, object{"queries": []any{}}},
		{"query_knowledge", "entities", with(query("limit", 1), "entities", repeat(object{"ref": "e"}, 20)), with(query("limit", 1), "entities", repeat(object{"ref": "e"}, 21))},
		{"query_knowledge", "match", query("match", repeat(match, 4)), query("match", repeat(match, 5))},
		{"query_knowledge", "group_by", query("group_by", repeat("type", 3)), query("group_by", repeat("type", 4))},
		{"query_knowledge", "aggregate", query("aggregate", "max"), query("aggregate", "sum")},
		{"query_knowledge", "order_by", query("order_by", "value"), query("order_by", "name")},
		{"query_knowledge", "maximum limit", query("limit", 50), query("limit", 51)},
		{"query_knowledge", "minimum limit", query("limit", 0), query("limit", -1)},
		{"query_knowledge", "types", clause("types", repeat("KNOWS", 8)), clause("types", repeat("KNOWS", 9))},
		{"query_knowledge", "at least one type", clause("types", repeat("KNOWS", 1)), clause("types", []any{})},
		{"query_knowledge", "values", clause("values", repeat(comparison, 4)), clause("values", repeat(comparison, 5))},
		{"query_knowledge", "value operator", clause("values", []any{with(comparison, "op", "gte")}), clause("values", []any{with(comparison, "op", "like")})},
		{"query_knowledge", "value scalar", clause("values", []any{with(comparison, "value", "x")}), clause("values", []any{with(comparison, "value", nil)})},
		{"query_knowledge", "property filters", clause("properties", repeat(filter, 4)), clause("properties", repeat(filter, 5))},
		{"query_knowledge", "property operator", clause("properties", []any{with(filter, "op", "ne")}), clause("properties", []any{with(filter, "op", "like")})},
		{"search_knowledge", "property filters", search(repeat(filter, 4)...), search(repeat(filter, 5)...)},
		{"search_knowledge", "property name", search(filter), search(with(filter, "name", "Level"))},
		{"search_knowledge", "property operator", search(with(filter, "op", "lt")), search(with(filter, "op", "like"))},
		{"search_knowledge", "property scalar", search(with(filter, "value", 2)), search(with(filter, "value", object{}))},
		{"record_knowledge", "assertion properties", assertion(properties(32)), assertion(properties(33))},
		{"record_knowledge", "assertion property name", assertion(object{"level": 1}), assertion(object{"Level": 1})},
		{"record_knowledge", "assertion property scalar", assertion(object{"level": false}), assertion(object{"level": nil})},
		{"plan_graph_changes", "assertion properties", planned(properties(32)), planned(properties(33))},
		{"plan_graph_changes", "assertion property scalar", planned(object{"level": "x"}), planned(object{"level": []any{}})},
		{"record_knowledge", "definitions", manyDefinitions(32), manyDefinitions(33)},
		{"record_knowledge", "definition name", definitions(object{"level": property}), definitions(object{"Level": property})},
		{"record_knowledge", "definition type", defined("value_type", "date"), defined("value_type", "object")},
		{"record_knowledge", "definition enum", defined("enum", large), defined("enum", repeat(1, 33))},
		{"record_knowledge", "definition empty enum", defined("enum", repeat(1, 32)), defined("enum", []any{})},
	} {
		schema := resolveOutputSchema(inputs[tc.tool])
		if err := schema.Validate(tc.accepted); err != nil {
			t.Errorf("%s refuses valid %s: %v", tc.tool, tc.limit, err)
		}
		if schema.Validate(tc.refused) == nil {
			t.Errorf("%s does not publish the limit on %s", tc.tool, tc.limit)
		}
	}
	// Responses describe the same typed definitions.
	page := func(kind string) object {
		return object{"version": 1, "items": []any{object{"category": "relation", "name": "KNOWS", "description": "Fictional", "status": "active", "version": 1, "properties": object{"level": with(property, "value_type", kind)}}}}
	}
	schema := resolveOutputSchema(outputs["get_schema"])
	if err := schema.Validate(page("date")); err != nil {
		t.Error("get_schema refuses a valid definition", err)
	}
	if schema.Validate(page("object")) == nil {
		t.Error("get_schema does not publish the property types")
	}
}
