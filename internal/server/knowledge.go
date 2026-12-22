package server

import "personal-memory/internal/memory"

func queryKnowledgeInputSchema() any {
	root := schemaObject(memory.KnowledgeRequest{})
	props := root["properties"].(map[string]any)
	props["entities"].(map[string]any)["maxItems"] = 20
	queries := props["queries"].(map[string]any)
	queries["minItems"], queries["maxItems"] = 1, 10
	defs, _ := root["$defs"].(map[string]any)
	// Retain all generated references and closed object schemas; only tighten
	// simple cardinalities/enums. The transactional validator remains decisive.
	for name, raw := range defs {
		d, ok := raw.(map[string]any)
		if !ok {
			continue
		}
		fields, ok := d["properties"].(map[string]any)
		if !ok {
			continue
		}
		switch name {
		case "KnowledgeQuery":
			fields["match"].(map[string]any)["maxItems"] = 4
			fields["group_by"].(map[string]any)["maxItems"] = 3
			fields["aggregate"].(map[string]any)["enum"] = []string{"", "count", "min", "max"}
			fields["order_by"].(map[string]any)["enum"] = []string{"", "created_at", "value"}
			fields["limit"].(map[string]any)["minimum"], fields["limit"].(map[string]any)["maximum"] = 0, 50
		case "KnowledgeMatch":
			fields["types"].(map[string]any)["minItems"], fields["types"].(map[string]any)["maxItems"] = 1, 8
			fields["values"].(map[string]any)["maxItems"] = 4
		case "KnowledgeComparison":
			fields["op"].(map[string]any)["enum"] = []string{"eq", "ne", "lt", "lte", "gt", "gte"}
			fields["value"] = map[string]any{"type": []string{"string", "number", "boolean"}, "description": "Typed scalar comparison value; never null, arrays or objects."}
		}
	}
	return root
}
