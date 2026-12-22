package server

// Runtime definitions are data, so MCP advertises a bounded scalar map and the
// transactional validator checks each key against its registered graph type.
func assertionPropertyMapSchema(patch bool) map[string]any {
	types := []string{"string", "number", "boolean"}
	objectTypes := []string{"object"}
	if patch {
		types = append(types, "null")
		objectTypes = append(objectTypes, "null")
	}
	return map[string]any{
		"type":                 objectTypes,
		"maxProperties":        32,
		"propertyNames":        map[string]any{"pattern": "^[a-z][a-z0-9_]{0,63}$"},
		"additionalProperties": map[string]any{"type": types},
		"description":          "Properties declared by this assertion's type. In corrections, merge supplied keys, retain omitted keys, delete a key with null, or clear all with properties:null. False and zero are values. Never infer current validity from missing dates.",
	}
}

func constrainAssertionPropertySchemas(root map[string]any, rootName string) {
	constrain := func(name string, schema map[string]any) {
		fields, ok := schema["properties"].(map[string]any)
		if !ok {
			return
		}
		switch name {
		case "Assertion", "AssertionWrite", "AssertionContent", "DomainNewAssertion":
			fields["properties"] = assertionPropertyMapSchema(false)
		case "GraphType":
			if p, ok := fields["properties"].(map[string]any); ok {
				p["maxProperties"] = 32
				p["propertyNames"] = map[string]any{"pattern": "^[a-z][a-z0-9_]{0,63}$"}
			}
		case "AssertionPropertyDefinition":
			fields["value_type"].(map[string]any)["enum"] = []string{"string", "number", "boolean", "date"}
			fields["description"].(map[string]any)["maxLength"] = 512
			fields["label"].(map[string]any)["maxLength"] = 128
			fields["enum"] = map[string]any{"type": "array", "minItems": 1, "maxItems": 32, "uniqueItems": true, "items": map[string]any{"type": []string{"string", "number", "boolean"}}}
		case "AssertionPropertyFilter":
			fields["name"].(map[string]any)["pattern"] = "^[a-z][a-z0-9_]{0,63}$"
			fields["op"].(map[string]any)["enum"] = []string{"eq", "ne", "lt", "lte", "gt", "gte"}
			fields["value"] = map[string]any{"type": []string{"string", "number", "boolean"}}
		case "KnowledgeMatch", "GraphQuery", "DomainSearch":
			fields["properties"].(map[string]any)["maxItems"] = 4
		}
	}
	constrain(rootName, root)
	if defs, ok := root["$defs"].(map[string]any); ok {
		for name, value := range defs {
			if schema, ok := value.(map[string]any); ok {
				constrain(name, schema)
			}
		}
	}
}
