package memory

import (
	"context"
	"database/sql"
	"encoding/json"
	"sort"
	"strings"
)

// Exploration filters are a browser read contract, independent of full profiles
// and of the MCP search contract. Values stay lexical until the schema is read.
type ExplorationProperty struct {
	Type  string `json:"type"`
	Name  string `json:"name"`
	Op    string `json:"op"`
	Value string `json:"value"`
}
type ExplorationFilters struct {
	Relations       []string              `json:"relations,omitempty"`
	HiddenRelations []string              `json:"hidden_relations,omitempty"`
	Direction       string                `json:"direction,omitempty"`
	Properties      []ExplorationProperty `json:"properties,omitempty"`
}

func explorationConditions(ctx context.Context, tx *sql.Tx, owner, id string, f *ExplorationFilters) ([]string, []any, error) {
	clauses, args := []string{"kind='relation'"}, []any{}
	if len(f.Relations) > 1000 || len(f.HiddenRelations) > 1000 || len(f.Properties) > 128 || !oneOf(f.Direction, "", "both", "in", "out") {
		return nil, nil, Fail("INVALID_QUERY", "Invalid exploration filters.")
	}
	for _, group := range []struct {
		values  []string
		exclude bool
	}{{f.Relations, false}, {f.HiddenRelations, true}} {
		if len(group.values) == 0 {
			continue
		}
		marks := []string{}
		for _, name := range group.values {
			if !validGraphName(name) {
				return nil, nil, Fail("INVALID_QUERY", "Invalid relation type.")
			}
			marks = append(marks, "?")
			args = append(args, name)
		}
		op := " IN "
		if group.exclude {
			op = " NOT IN "
		}
		clauses = append(clauses, "type_name"+op+"("+strings.Join(marks, ",")+")")
	}
	if f.Direction == "in" {
		clauses = append(clauses, "object_id=?")
		args = append(args, id)
	}
	if f.Direction == "out" {
		clauses = append(clauses, "subject_id=?")
		args = append(args, id)
	}
	groups := map[string][]ExplorationProperty{}
	for _, p := range f.Properties {
		groups[p.Type] = append(groups[p.Type], p)
	}
	types := []string{}
	for name := range groups {
		types = append(types, name)
	}
	sort.Strings(types)
	for _, name := range types {
		definition, err := sqliteGraphType(ctx, tx, owner, "relation", name)
		if err != nil {
			return nil, nil, err
		}
		filters := []AssertionPropertyFilter{}
		for _, p := range groups[name] {
			d, ok := definition.Properties[p.Name]
			if !ok {
				return nil, nil, propertyError("UNKNOWN_PROPERTY", p.Name, "Unknown exploration property.")
			}
			var value any = p.Value
			if d.ValueType == "number" || d.ValueType == "boolean" {
				decoder := json.NewDecoder(strings.NewReader(p.Value))
				decoder.UseNumber()
				if !json.Valid([]byte(p.Value)) || decoder.Decode(&value) != nil {
					return nil, nil, propertyError("INVALID_PROPERTY", p.Name, "Invalid typed value.")
				}
			}
			filters = append(filters, AssertionPropertyFilter{Name: p.Name, Op: p.Op, Value: value})
		}
		conditions, values, err := propertyConditions("payload", filters, []GraphType{definition})
		if err != nil {
			return nil, nil, err
		}
		clauses = append(clauses, "(type_name<>? OR ("+strings.Join(conditions, " AND ")+"))")
		args = append(args, name)
		args = append(args, values...)
	}
	return clauses, args, nil
}
