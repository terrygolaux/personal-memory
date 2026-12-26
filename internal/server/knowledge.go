package server

import (
	"reflect"

	"personal-memory/internal/memory"
)

func queryKnowledgeInputSchema() any {
	root := schemaObject(memory.KnowledgeRequest{})
	// Only tighten simple cardinalities/enums. The transactional validator
	// remains decisive.
	constrainSchema(reflect.TypeFor[memory.KnowledgeRequest](), root, func(name string, fields map[string]any) {
		field := func(name string) map[string]any { return fields[name].(map[string]any) }
		switch name {
		case "KnowledgeRequest":
			field("entities")["maxItems"] = 20
			field("queries")["minItems"], field("queries")["maxItems"] = 1, 10
		case "KnowledgeQuery":
			field("match")["maxItems"] = 4
			field("group_by")["maxItems"] = 3
			field("aggregate")["enum"] = []string{"", "count", "min", "max"}
			field("order_by")["enum"] = []string{"", "created_at", "value"}
			field("limit")["minimum"], field("limit")["maximum"] = 0, 50
		case "KnowledgeMatch":
			field("types")["minItems"], field("types")["maxItems"] = 1, 8
			field("values")["maxItems"] = 4
		case "KnowledgeComparison":
			constrainComparison(fields)
		}
	})
	return root
}
