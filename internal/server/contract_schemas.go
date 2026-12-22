package server

import (
	"personal-memory/internal/memory"
	"strings"
)

func domainOutputSchema(name string) any {
	samples := map[string]any{"get_server_info": ServerInfo{}, "search_entities": memory.DomainPage{}, "search_knowledge": memory.DomainPage{}, "read_objects": memory.DomainReadPage{}, "get_schema": memory.SchemaPage{}, "record_knowledge": memory.DomainReceipt{}, "correct_knowledge": memory.DomainReceipt{}, "update_entity": memory.DomainReceipt{}, "delete_objects": memory.DomainReceipt{}, "query_knowledge": memory.KnowledgeResponse{}}
	samples["plan_graph_changes"] = memory.GraphPreview{}
	samples["get_graph_plan"] = memory.GraphPreview{}
	samples["apply_graph_changes"] = memory.GraphApplied{}
	samples["get_graph_history"] = memory.HistoryPage{}
	samples["get_graph_overview"] = memory.GraphOverview{}
	samples["get_graph_dependencies"] = memory.DependencyPage{}
	samples["export_graph"] = memory.GraphExport{}
	samples["begin_graph_import"] = memory.ImportSession{}
	samples["stage_graph_import"] = memory.ImportSession{}
	samples["commit_graph_import"] = memory.GraphApplied{}
	samples["cancel_graph_transfer"] = memory.TransferCancelled{}
	root := schemaObject(samples[name])
	// MCP output schemas have an object root. Error responses use the same
	// object envelope; successful outputs keep their typed property definitions.
	properties := root["properties"].(map[string]any)
	properties["error"] = map[string]any{"type": "string"}
	properties["message"] = map[string]any{"type": "string"}
	properties["details"] = map[string]any{}
	required := root["required"]
	delete(root, "required")
	root["anyOf"] = []any{map[string]any{"required": required}, map[string]any{"required": []string{"error"}}}
	return root
}

func domainInputSchema(name string) any {
	switch name {
	case "query_knowledge":
		return queryKnowledgeInputSchema()
	case "plan_graph_changes":
		return batchInputSchema()
	case "apply_graph_changes":
		return applyInputSchema()
	}
	samples := map[string]any{"get_server_info": struct{}{}, "search_entities": memory.DomainEntityQuery{}, "search_knowledge": memory.DomainSearch{}, "read_objects": memory.DomainRead{}, "get_schema": memory.SchemaQuery{}, "record_knowledge": memory.DomainRecord{}, "correct_knowledge": memory.DomainCorrection{}, "update_entity": memory.DomainEntityUpdate{}, "delete_objects": memory.DomainDelete{}}
	samples["get_graph_plan"] = memory.PlanQuery{}
	samples["get_graph_history"] = memory.HistoryQuery{}
	samples["get_graph_overview"] = struct{}{}
	samples["get_graph_dependencies"] = memory.DependencyQuery{}
	samples["export_graph"] = memory.GraphExportQuery{}
	samples["begin_graph_import"] = memory.ImportStart{}
	samples["stage_graph_import"] = memory.ImportChunk{}
	samples["commit_graph_import"] = memory.ImportCommit{}
	samples["cancel_graph_transfer"] = memory.TransferCancel{}
	root := schemaObject(samples[name])
	resolve := func(v map[string]any) map[string]any {
		if ref, ok := v["$ref"].(string); ok {
			return root["$defs"].(map[string]any)[strings.TrimPrefix(ref, "#/$defs/")].(map[string]any)
		}
		return v
	}
	props, _ := root["properties"].(map[string]any)
	if props == nil {
		props = map[string]any{}
		root["properties"] = props
	}
	enum := func(p map[string]any, k string, values ...string) {
		if v, ok := p[k].(map[string]any); ok {
			v["enum"] = values
		}
	}
	tags := func(description string) map[string]any {
		return map[string]any{"type": "array", "description": description, "maxItems": memory.MaxMemoryTags, "items": map[string]any{"type": "string", "minLength": 1, "maxLength": memory.MaxMemoryTagLength}}
	}
	if p, ok := props["limit"].(map[string]any); ok {
		p["minimum"] = 1
		p["maximum"] = 50
	}
	switch name {
	case "search_knowledge":
		enum(props, "corpus", "all", "memories", "assertions")
		enum(props, "role", "subject", "object", "context")
	case "read_objects":
		enum(props, "view", "full", "content", "evidence", "history")
		a := props["objects"].(map[string]any)
		a["minItems"] = 1
		a["maxItems"] = 20
		enum(resolve(a["items"].(map[string]any))["properties"].(map[string]any), "category", "entity", "memory", "assertion")
	case "delete_objects":
		a := props["objects"].(map[string]any)
		a["minItems"] = 1
		a["maxItems"] = 50
		enum(resolve(a["items"].(map[string]any))["properties"].(map[string]any), "category", "memory", "assertion", "entity")
	case "correct_knowledge":
		a := props["changes"].(map[string]any)
		a["minItems"] = 1
		a["maxItems"] = 50
		base := resolve(a["items"].(map[string]any))["properties"].(map[string]any)
		variants := []any{}
		for _, category := range []string{"memory", "assertion"} {
			p := map[string]any{"valid_from": map[string]any{"type": []string{"string", "null"}}, "valid_to": map[string]any{"type": []string{"string", "null"}}}
			if category == "memory" {
				p["text"] = map[string]any{"type": "string"}
				p["occurred_at"] = map[string]any{"type": []string{"string", "null"}}
				p["tags"] = tags("Complete replacement. Omit to preserve tags or pass [] to clear them.")
				p["entities"] = map[string]any{"type": "array", "maxItems": 20, "items": map[string]any{"type": "object", "properties": map[string]any{"id": map[string]any{"type": "string"}, "role": map[string]any{"type": "string", "enum": []string{"subject", "participant", "place"}}}, "required": []string{"id"}, "additionalProperties": false}}
			} else {
				for _, f := range []string{"subject_id", "object_id"} {
					p[f] = map[string]any{"type": "string"}
				}
				for _, f := range []string{"context_id", "period_label"} {
					p[f] = map[string]any{"type": []string{"string", "null"}}
				}
				p["value"] = map[string]any{"type": []string{"string", "number", "boolean"}}
				p["properties"] = assertionPropertyMapSchema(true)
			}
			variants = append(variants, map[string]any{"type": "object", "properties": map[string]any{"category": map[string]any{"type": "string", "enum": []string{category}}, "id": base["id"], "expected_version": map[string]any{"type": "integer", "minimum": 1}, "patch": map[string]any{"type": "object", "properties": p, "minProperties": 1, "additionalProperties": false}}, "required": []string{"category", "id", "expected_version", "patch"}, "additionalProperties": false})
		}
		a["items"] = map[string]any{"oneOf": variants}
	case "record_knowledge":
		for _, name := range []string{"entities", "definitions", "memories", "assertions"} {
			props[name].(map[string]any)["maxItems"] = 50
		}
		props["entities"].(map[string]any)["maxItems"] = 20
		for _, name := range []string{"definitions", "memories", "assertions"} {
			d := resolve(props[name].(map[string]any)["items"].(map[string]any))
			p := d["properties"].(map[string]any)
			if name == "definitions" {
				for _, f := range []string{"version", "status", "builtin", "created_at", "source"} {
					delete(p, f)
				}
			}
			if name == "memories" {
				enum(p, "kind", "event", "fact", "decision")
				p["tags"] = tags("Optional labels for this textual memory. Reuse an existing label when applicable.")
			}
			if name == "assertions" {
				enum(p, "kind", "relation", "attribute")
			}
		}
	}
	return root
}
