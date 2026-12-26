package server

import (
	"reflect"
	"strings"
)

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

// The generator inlines nested structs, so their constraints are applied by
// walking the Go type alongside its schema. Children come before their parent,
// which may replace a whole field.
func constrainSchema(t reflect.Type, schema map[string]any, constrain func(name string, fields map[string]any)) {
	for t.Kind() == reflect.Pointer {
		t = t.Elem()
	}
	nested := func(key string) {
		if child, ok := schema[key].(map[string]any); ok {
			constrainSchema(t.Elem(), child, constrain)
		}
	}
	switch t.Kind() {
	case reflect.Slice, reflect.Array:
		nested("items")
	case reflect.Map:
		nested("additionalProperties")
	case reflect.Struct:
		fields, ok := schema["properties"].(map[string]any)
		if !ok {
			return
		}
		for i := range t.NumField() {
			field := t.Field(i)
			name, _, _ := strings.Cut(field.Tag.Get("json"), ",")
			if field.Anonymous && name == "" {
				constrainSchema(field.Type, schema, constrain)
				continue
			}
			if name == "" {
				name = field.Name
			}
			if child, ok := fields[name].(map[string]any); ok {
				constrainSchema(field.Type, child, constrain)
			}
		}
		constrain(t.Name(), fields)
	}
}

func constrainAssertionProperties(name string, fields map[string]any) {
	switch name {
	case "Assertion", "AssertionWrite", "AssertionContent", "DomainNewAssertion":
		fields["properties"] = assertionPropertyMapSchema(false)
	case "GraphType":
		p := fields["properties"].(map[string]any)
		p["maxProperties"] = 32
		p["propertyNames"] = map[string]any{"pattern": "^[a-z][a-z0-9_]{0,63}$"}
	case "AssertionPropertyDefinition":
		fields["value_type"].(map[string]any)["enum"] = []string{"string", "number", "boolean", "date"}
		fields["description"].(map[string]any)["maxLength"] = 512
		fields["label"].(map[string]any)["maxLength"] = 128
		// No uniqueItems: schema validation compares float64 values, so it would
		// reject distinct large integers. The validator compares them exactly.
		fields["enum"] = map[string]any{"type": "array", "minItems": 1, "maxItems": 32, "items": map[string]any{"type": []string{"string", "number", "boolean"}}, "description": "Optional 1–32 distinct allowed scalar values matching value_type. Omit for unrestricted values of that type."}
	case "AssertionPropertyFilter":
		fields["name"].(map[string]any)["pattern"] = "^[a-z][a-z0-9_]{0,63}$"
		constrainComparison(fields)
	case "KnowledgeMatch", "GraphQuery", "DomainSearch":
		fields["properties"].(map[string]any)["maxItems"] = 4
	}
}

func constrainComparison(fields map[string]any) {
	fields["op"].(map[string]any)["enum"] = []string{"eq", "ne", "lt", "lte", "gt", "gte"}
	fields["value"] = map[string]any{"type": []string{"string", "number", "boolean"}, "description": "Typed scalar comparison value; never null, arrays or objects."}
}
