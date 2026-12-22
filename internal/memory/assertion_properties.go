package memory

import (
	"context"
	"database/sql"
	"encoding/json"
	"math/big"
	"regexp"
	"strings"
)

// Properties extend the business content of an assertion, never its identity,
// evidence or lifecycle. Definitions belong to its registered graph type.
type AssertionPropertyDefinition struct {
	Label       string `json:"label,omitempty" jsonschema:"Optional human-readable display name; the property key remains the stable identifier."`
	Description string `json:"description"`
	ValueType   string `json:"value_type" jsonschema:"string, number, boolean or date. Dates retain their actual precision."`
	Enum        []any  `json:"enum,omitempty" jsonschema:"Optional 1–32 distinct allowed scalar values matching value_type. Omit for unrestricted values of that type."`
}

type AssertionPropertyFilter struct {
	Name  string `json:"name" jsonschema:"Exact lowercase property identifier declared on the selected assertion type."`
	Op    string `json:"op" jsonschema:"eq, ne, lt, lte, gt or gte. Ordered comparisons require number properties; missing values never match."`
	Value any    `json:"value" jsonschema:"Typed scalar comparison value; never null, arrays or objects."`
}

var propertyNamePattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

func propertyError(code, name, message string) error {
	return &Error{Code: code, Message: message, Details: map[string]any{"property": name}}
}

func validatePropertyDefinitions(definitions map[string]AssertionPropertyDefinition) error {
	if len(definitions) > 32 || len(JSON(definitions)) > 8192 {
		return Fail("INVALID_TYPE", "Declare at most 32 assertion properties within 8192 bytes.")
	}
	for name, d := range definitions {
		if !propertyNamePattern.MatchString(name) || !textValid(d.Description, 512) || (d.Label != "" && (!textValid(d.Label, 128) || strings.TrimSpace(d.Label) == "")) || !oneOf(d.ValueType, "string", "number", "boolean", "date") || len(d.Enum) > 32 || (d.Enum != nil && len(d.Enum) == 0) {
			return propertyError("INVALID_TYPE", name, "Use a lowercase property name, a description, a scalar value_type and optionally 1–32 distinct enum values.")
		}
		for i, value := range d.Enum {
			if err := validateGraphValue(value, d.ValueType); err != nil {
				return propertyError("INVALID_TYPE", name, "Enum values must match the declared scalar type.")
			}
			for _, previous := range d.Enum[:i] {
				if propertyValuesEqual(previous, value, d.ValueType) {
					return propertyError("INVALID_TYPE", name, "Enum values must be distinct.")
				}
			}
		}
	}
	return nil
}

func propertyValuesEqual(a, b any, kind string) bool {
	if kind == "number" {
		x, okX := new(big.Rat).SetString(JSON(a))
		y, okY := new(big.Rat).SetString(JSON(b))
		return okX && okY && x.Cmp(y) == 0
	}
	return JSON(a) == JSON(b)
}

func validatePropertyShape(properties map[string]any) error {
	if len(properties) > 32 || len(JSON(properties)) > 8192 {
		return Fail("INVALID_PROPERTY", "Use at most 32 scalar properties within 8192 bytes.")
	}
	for name, value := range properties {
		if !propertyNamePattern.MatchString(name) {
			return propertyError("INVALID_PROPERTY", name, "Use lowercase property identifiers of at most 64 characters.")
		}
		kind := "number"
		switch value.(type) {
		case string:
			kind = "string"
		case bool:
			kind = "boolean"
		}
		if err := validateGraphValue(value, kind); err != nil {
			return propertyError("INVALID_PROPERTY", name, "Property values must be bounded strings, finite numbers or booleans. Omit unknown values; null is only a patch deletion marker.")
		}
	}
	return nil
}

func validateAssertionProperties(properties map[string]any, definitions map[string]AssertionPropertyDefinition) error {
	if err := validatePropertyShape(properties); err != nil {
		return err
	}
	for name, value := range properties {
		d, ok := definitions[name]
		if !ok {
			return propertyError("UNKNOWN_PROPERTY", name, "Inspect get_schema and declare this property on the assertion type before using it.")
		}
		if err := validateGraphValue(value, d.ValueType); err != nil {
			return propertyError("INVALID_PROPERTY", name, "Property value does not match its declared scalar type.")
		}
		if len(d.Enum) > 0 {
			found := false
			for _, allowed := range d.Enum {
				found = found || propertyValuesEqual(value, allowed, d.ValueType)
			}
			if !found {
				return propertyError("INVALID_PROPERTY", name, "Property value is not one of the declared enum values.")
			}
		}
	}
	return nil
}

// Search filters need an explicit type so a typo or wrong scalar never silently
// becomes an empty result. query_knowledge already resolves its selected types.
func propertySearchTypes(ctx context.Context, tx *sql.Tx, owner, kind, name string) ([]GraphType, error) {
	if name == "" {
		return nil, Fail("INVALID_QUERY", "Property filters require an exact assertion type.")
	}
	definitions := []GraphType{}
	for _, category := range []string{"relation", "attribute"} {
		if kind != "" && kind != category {
			continue
		}
		d, err := sqliteGraphType(ctx, tx, owner, category, name)
		if err == nil {
			definitions = append(definitions, d)
		} else if Code(err) != "UNKNOWN_TYPE" {
			return nil, err
		}
	}
	if len(definitions) == 0 {
		return nil, Fail("UNKNOWN_TYPE", "Inspect get_schema for the registered assertion type.")
	}
	if len(definitions) > 1 {
		return nil, Fail("INVALID_TYPE", "This type name is ambiguous; specify relation or attribute kind.")
	}
	return definitions, nil
}

// All SQL identifiers and operators are application-owned. Both JSON paths and
// values are parameters; boolean and numeric JSON values remain distinct.
func propertyConditions(payload string, filters []AssertionPropertyFilter, definitions []GraphType) ([]string, []any, error) {
	if len(filters) > 4 {
		return nil, nil, Fail("INVALID_QUERY", "Use at most four property comparisons per match.")
	}
	conditions, args := []string{}, []any{}
	for _, f := range filters {
		op := map[string]string{"eq": "=", "ne": "!=", "lt": "<", "lte": "<=", "gt": ">", "gte": ">="}[f.Op]
		if !propertyNamePattern.MatchString(f.Name) || op == "" {
			return nil, nil, Fail("INVALID_QUERY", "Use an exact property identifier and eq/ne/lt/lte/gt/gte.")
		}
		for _, d := range definitions {
			property, ok := d.Properties[f.Name]
			if !ok {
				return nil, nil, propertyError("UNKNOWN_PROPERTY", f.Name, "The property must be declared on every selected assertion type.")
			}
			if err := validateGraphValue(f.Value, property.ValueType); err != nil {
				return nil, nil, propertyError("INVALID_PROPERTY", f.Name, "Comparison value must match the declared property type.")
			}
			if !oneOf(f.Op, "eq", "ne") && property.ValueType != "number" {
				return nil, nil, propertyError("INVALID_PROPERTY", f.Name, "Ordered comparisons require number properties.")
			}
		}
		value, kind, err := knowledgeScalar(f.Value)
		if err != nil {
			return nil, nil, err
		}
		path := "$.properties." + f.Name
		// Test type first, so missing/null and booleans cannot match numbers.
		conditions = append(conditions, "json_type("+payload+",?) IN ("+kind+") AND json_extract("+payload+",?)"+op+"?")
		args = append(args, path, path, value)
	}
	return conditions, args, nil
}

func appendPropertyConditions(query *string, args *[]any, conditions []string, values []any) {
	if len(conditions) > 0 {
		*query += " AND " + strings.Join(conditions, " AND ")
		*args = append(*args, values...)
	}
}

// A patch merges named properties. Null deletes a property, and a null map
// clears all of them. Omitted names are retained; false and zero are values.
func patchAssertionProperties(current json.RawMessage, patch json.RawMessage) (json.RawMessage, error) {
	if strings.TrimSpace(string(patch)) == "null" {
		return nil, nil
	}
	var updates map[string]json.RawMessage
	if err := json.Unmarshal(patch, &updates); err != nil || updates == nil || len(updates) > 32 {
		return nil, Fail("INVALID_INPUT", "properties patch must be an object of at most 32 scalar values or null deletions.")
	}
	properties := map[string]json.RawMessage{}
	if len(current) > 0 {
		if err := json.Unmarshal(current, &properties); err != nil {
			return nil, err
		}
	}
	if properties == nil {
		properties = map[string]json.RawMessage{}
	}
	for name, value := range updates {
		if !propertyNamePattern.MatchString(name) {
			return nil, propertyError("INVALID_PROPERTY", name, "Use a lowercase property identifier.")
		}
		if strings.TrimSpace(string(value)) == "null" {
			delete(properties, name)
		} else {
			properties[name] = value
		}
	}
	return json.Marshal(properties)
}
