package server

import (
	"encoding/json"
	"reflect"
	"sort"
	"strings"

	"github.com/google/jsonschema-go/jsonschema"
	"personal-memory/internal/memory"
)

func schemaObject(v any) map[string]any {
	schema, err := jsonschema.ForType(reflect.TypeOf(v), nil)
	if err != nil {
		panic(err)
	}
	raw, err := json.Marshal(schema)
	if err != nil {
		panic(err)
	}
	var out map[string]any
	if err = json.Unmarshal(raw, &out); err != nil {
		panic(err)
	}
	constrainSchema(reflect.TypeOf(v), out, constrainAssertionProperties)
	return out
}
func batchInputSchema() any {
	root := schemaObject(memory.ChangeSet{})
	props := root["properties"].(map[string]any)
	changes := props["changes"].(map[string]any)
	changes["minItems"] = 1
	changes["maxItems"] = 50
	base := changes["items"].(map[string]any)
	if ref, ok := base["$ref"].(string); ok {
		base = root["$defs"].(map[string]any)[strings.TrimPrefix(ref, "#/$defs/")].(map[string]any)
	}
	fields := base["properties"].(map[string]any)
	for _, field := range []string{"assertion", "memory"} {
		var payload map[string]any
		if field == "assertion" {
			payload = schemaObject(memory.AssertionContent{})
		} else {
			payload = schemaObject(memory.MemoryContent{})
		}
		properties := payload["properties"].(map[string]any)
		delete(properties, "request_key")
		required := []any{}
		for _, name := range payload["required"].([]any) {
			if name != "request_key" && name != "source" {
				required = append(required, name)
			}
		}
		payload["required"] = required
		if field == "memory" {
			properties["entities"] = map[string]any{"type": "array", "maxItems": 20, "description": "Links to verified existing entities or earlier create_entity refs. Only id and optional role are needed; canonical name/kind are filled by the server.", "items": map[string]any{"type": "object", "properties": map[string]any{"id": map[string]any{"type": "string", "description": "Verified entity UUID or $ref from an earlier create_entity action."}, "role": map[string]any{"type": "string", "enum": []string{"subject", "participant", "place"}}, "name": map[string]any{"type": "string"}, "kind": map[string]any{"type": "string"}}, "required": []string{"id"}, "additionalProperties": false}}
		}
		if field == "assertion" {
			properties["kind"] = map[string]any{"type": "string", "enum": []string{"relation", "attribute"}}
		}
		payload["description"] = "Business content only; no nested request_key. For creation, an omitted source inherits the batch statement. For update, omission preserves recorded factual evidence; the batch statement supports the correction in change_source. Supply source explicitly only to replace factual evidence."
		if field == "memory" {
			payload["description"] = payload["description"].(string) + ` Multi-day event example for kind=event: text="Fictional Lisbon trip from 2026-10-10 to 2026-10-12.", occurred_at="2026-10-10"; omit valid_from and valid_to. The occurred_at precision interval is not the full trip duration.`
		}
		fields[field] = payload
	}
	names := []string{}
	for name := range memory.ActionFields {
		names = append(names, name)
	}
	sort.Strings(names)
	variants := []any{}
	for _, action := range names {
		properties := map[string]any{"action": map[string]any{"type": "string", "enum": []string{action}}}
		required := []string{"action"}
		for _, name := range memory.ActionFields[action] {
			properties[name] = fields[name]
			switch name {
			case "id":
				if !strings.HasPrefix(action, "create_") {
					required = append(required, name)
				}
			case "expected_version", "definition", "assertion", "memory", "import", "endpoint", "entity_id", "target_type":
				if name != "entity_id" || action == "retarget_memory" {
					required = append(required, name)
				}
			case "kind":
				if action == "create_entity" || action == "create_memory" {
					required = append(required, name)
				}
			case "name":
				if strings.Contains(action, "type") {
					required = append(required, name)
				}
			case "category":
				required = append(required, name)
			case "target_id":
				if action == "merge_entity" {
					required = append(required, name)
				}
			}
		}
		if _, ok := properties["endpoint"]; ok {
			properties["endpoint"] = map[string]any{"type": "string", "enum": []string{"subject", "object", "context"}}
		}
		if _, ok := properties["expected_version"]; ok {
			properties["expected_version"].(map[string]any)["minimum"] = 1
		}
		if _, ok := properties["category"]; ok {
			values := []string{"entity", "relation", "attribute"}
			if action == "purge_history" {
				values = []string{"entity", "type", "assertion", "memory"}
			}
			properties["category"] = map[string]any{"type": "string", "enum": values}
		}
		variants = append(variants, map[string]any{"type": "object", "properties": properties, "required": required, "additionalProperties": false})
	}
	union := map[string]any{"oneOf": variants}
	if ref, ok := changes["items"].(map[string]any)["$ref"].(string); ok {
		root["$defs"].(map[string]any)[strings.TrimPrefix(ref, "#/$defs/")] = union
	} else {
		changes["items"] = union
	}
	return root
}
func applyInputSchema() any {
	// The MCP contract only accepts server-managed plan IDs. The Go API retains
	// the old full-plan form for callers migrating to the new contract.
	return schemaObject(struct {
		RequestKey string `json:"request_key" jsonschema:"Stable UUID for applying this plan. Reuse unchanged with the same plan_id after an uncertain response."`
		PlanID     string `json:"plan_id" jsonschema:"Server-managed plan ID returned by plan_graph_changes; do not resend the preview payload."`
	}{})
}

// Validate output against the advertised contract without rewriting its JSON.
// The SDK's default application round-trips object values through float64.
func resolveOutputSchema(value any) *jsonschema.Resolved {
	raw, err := json.Marshal(value)
	if err != nil {
		panic(err)
	}
	var schema jsonschema.Schema
	if err = json.Unmarshal(raw, &schema); err != nil {
		panic(err)
	}
	resolved, err := schema.Resolve(nil)
	if err != nil {
		panic(err)
	}
	return resolved
}
