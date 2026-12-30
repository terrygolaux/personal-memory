package memory

import (
	"context"
	"encoding/json"
	"math"
	"regexp"
	"strings"
	"time"
)

// GraphStore is an optional store capability, detected by type assertion.
type GraphStore interface {
	GraphSchema(context.Context, string, SchemaQuery) (SchemaPage, error)
	RememberAssertion(context.Context, string, AssertionWrite) (Assertion, error)
	GetAssertion(context.Context, string, string) (AssertionDetail, error)
}

type GraphType struct {
	Properties   map[string]AssertionPropertyDefinition `json:"properties,omitempty" jsonschema:"Optional typed property definitions for this relation/attribute type, at most 32. Entity kinds cannot declare assertion properties. Revise a type through graph administration to change these definitions."`
	Version      int64                                  `json:"version,omitempty"`
	Status       string                                 `json:"status,omitempty"`
	Category     string                                 `json:"category" jsonschema:"entity, relation or attribute"`
	Name         string                                 `json:"name" jsonschema:"Stable ASCII identifier, 1–64 characters. Use lowercase entity kinds and uppercase relation names."`
	Description  string                                 `json:"description"`
	SubjectKinds []string                               `json:"subject_kinds,omitempty" jsonschema:"Allowed subject entity kinds; required for relation and attribute types."`
	ObjectKinds  []string                               `json:"object_kinds,omitempty" jsonschema:"Allowed object entity kinds; required for relation types."`
	ValueType    string                                 `json:"value_type,omitempty" jsonschema:"For attributes only: string, number, boolean or date."`
	Builtin      bool                                   `json:"builtin,omitempty"`
	CreatedAt    string                                 `json:"created_at,omitempty"`
	Source       *Source                                `json:"source,omitempty"`
}
type TypeWrite struct {
	RequestKey string    `json:"request_key"`
	Definition GraphType `json:"definition"`
	Source     Source    `json:"source"`
}

// RelationPropertyAddition is a new optional value definition for one relation type.
type RelationPropertyAddition struct {
	Label       string `json:"label"`
	Description string `json:"description,omitempty"`
	ValueType   string `json:"value_type"`
	Enum        []any  `json:"enum,omitempty"`
}

// RelationPropertySchemaUpdate changes display labels or adds definitions on
// one relation type. Existing property keys remain stable identifiers.
type RelationPropertySchemaUpdate struct {
	RequestKey      string                     `json:"request_key"`
	Type            string                     `json:"type"`
	ExpectedVersion int64                      `json:"expected_version"`
	LabelChanges    map[string]string          `json:"label_changes,omitempty"`
	Additions       []RelationPropertyAddition `json:"additions,omitempty"`
	Source          Source                     `json:"source"`
}
type SchemaQuery struct {
	Name           string `json:"name,omitempty" jsonschema:"Exact type identifier, case-sensitive. Combine with category when known."`
	Query          string `json:"query,omitempty" jsonschema:"Literal substring of type name or description, case-insensitive with accents preserved; no semantic matching or translation. A miss does not prove a type is absent."`
	IncludeRetired bool   `json:"include_retired,omitempty"`
	Category       string `json:"category,omitempty"`
	Limit          int    `json:"limit,omitempty"`
	Cursor         string `json:"cursor,omitempty"`
}
type SchemaPage struct {
	Version    int         `json:"version"`
	Items      []GraphType `json:"items"`
	NextCursor string      `json:"next_cursor,omitempty"`
}

type AssertionWrite struct {
	Properties  map[string]any `json:"properties,omitempty" jsonschema:"Optional scalar properties declared by this assertion's registered type, at most 32. Unknown means absent; never infer current validity from missing dates."`
	RequestKey  string         `json:"request_key"`
	Kind        string         `json:"kind" jsonschema:"relation or attribute"`
	Type        string         `json:"type" jsonschema:"A registered graph type of the same kind."`
	SubjectID   string         `json:"subject_id"`
	ObjectID    string         `json:"object_id,omitempty" jsonschema:"Required for relations; verified target entity UUID."`
	Value       any            `json:"value,omitempty" jsonschema:"Required for attributes; scalar matching the registered value_type."`
	ContextID   string         `json:"context_id,omitempty" jsonschema:"Optional verified entity UUID providing context, e.g. the school."`
	PeriodLabel string         `json:"period_label,omitempty" jsonschema:"Exact named period, e.g. school year 2026-2027. Preserve this when calendar boundaries are unknown."`
	ValidFrom   string         `json:"valid_from,omitempty"`
	ValidTo     string         `json:"valid_to,omitempty" jsonschema:"Inclusive last date with actual precision; do not invent school-year boundaries."`
	Source      Source         `json:"source"`
}
type Assertion struct {
	Properties   map[string]any `json:"properties,omitempty"`
	ChangeSource *Source        `json:"change_source,omitempty" jsonschema:"Statement supporting the latest correction or added detail. Read with the recorded source and history."`
	ID           string         `json:"id"`
	Kind         string         `json:"kind"`
	Type         string         `json:"type"`
	SubjectID    string         `json:"subject_id"`
	ObjectID     string         `json:"object_id,omitempty"`
	Value        any            `json:"value,omitempty"`
	ContextID    string         `json:"context_id,omitempty"`
	PeriodLabel  string         `json:"period_label,omitempty"`
	ValidFrom    string         `json:"valid_from,omitempty"`
	ValidTo      string         `json:"valid_to,omitempty"`
	TimeStart    string         `json:"time_start,omitempty"`
	TimeEnd      string         `json:"time_end,omitempty"`
	Version      int64          `json:"version"`
	CreatedAt    string         `json:"created_at"`
	UpdatedAt    string         `json:"updated_at"`
	Source       Source         `json:"source" jsonschema:"Recorded factual evidence. Read change_source and history for corrected values and added details."`
}
type AssertionRevision struct {
	RequestKey      string         `json:"request_key"`
	ID              string         `json:"id"`
	ExpectedVersion int64          `json:"expected_version"`
	Replacement     AssertionWrite `json:"replacement" jsonschema:"Complete corrected assertion. request_key must match the outer request_key. Source must support the correction."`
}
type AssertionDetail struct {
	Assertion Assertion   `json:"assertion"`
	History   []Assertion `json:"history"`
}
type GraphQuery struct {
	Properties  []AssertionPropertyFilter `json:"properties,omitempty" jsonschema:"Up to four ANDed typed property comparisons. Requires type; specify kind if the type name is ambiguous. Missing properties never match, including ne."`
	EntityID    string                    `json:"entity_id,omitempty" jsonschema:"Match subject, object or context entity."`
	SubjectID   string                    `json:"subject_id,omitempty"`
	ObjectID    string                    `json:"object_id,omitempty"`
	ContextID   string                    `json:"context_id,omitempty"`
	PeriodLabel string                    `json:"period_label,omitempty"`
	Kind        string                    `json:"kind,omitempty"`
	Type        string                    `json:"type,omitempty"`
	At          string                    `json:"at,omitempty" jsonschema:"Absolute date/period to overlap; omit to include all validity periods."`
	Limit       int                       `json:"limit,omitempty"`
	Cursor      string                    `json:"cursor,omitempty"`
}
type GraphPage struct {
	Items      []Assertion `json:"items"`
	NextCursor string      `json:"next_cursor,omitempty"`
}

var graphNamePattern = regexp.MustCompile(`^[A-Za-z][A-Za-z0-9_]{0,63}$`)

func validGraphName(name string) bool { return graphNamePattern.MatchString(name) }

func builtinTypes() []GraphType {
	types := []GraphType{}
	for _, name := range []string{"device", "organization", "person", "place", "project"} {
		types = append(types, GraphType{Category: "entity", Name: name, Description: "Built-in entity kind", Builtin: true})
	}
	return types
}

func validateType(a TypeWrite) error {
	d := a.Definition
	if d.Category == "attribute" && personIdentityAttribute(d.Name) {
		return Fail("IDENTITY_FIELD", "Use entity given_names/family_name and aliases; nominal graph attributes are retired.")
	}
	if !ValidID(a.RequestKey) || !oneOf(d.Category, "entity", "relation", "attribute") || !validGraphName(d.Name) || !textValid(d.Description, 512) || d.Builtin || d.CreatedAt != "" || d.Source != nil || d.Version != 0 || d.Status != "" {
		return Fail("INVALID_TYPE", "Supply a stable request UUID, category, identifier and description; server metadata is read-only.")
	}
	if d.Category == "entity" {
		if d.Name != strings.ToLower(d.Name) || len(d.SubjectKinds) != 0 || len(d.ObjectKinds) != 0 || d.ValueType != "" || len(d.Properties) != 0 {
			return Fail("INVALID_TYPE", "Entity kinds use lowercase identifiers and have no endpoint or value constraints.")
		}
	} else {
		if len(d.SubjectKinds) < 1 || len(d.SubjectKinds) > 8 || (d.Category == "relation" && (len(d.ObjectKinds) < 1 || len(d.ObjectKinds) > 8 || d.ValueType != "")) || (d.Category == "attribute" && (len(d.ObjectKinds) != 0 || !oneOf(d.ValueType, "string", "number", "boolean", "date"))) {
			return Fail("INVALID_TYPE", "Define bounded subject/object kinds for relations or a scalar value type for attributes.")
		}
	}
	if err := validatePropertyDefinitions(d.Properties); err != nil {
		return err
	}
	for _, kinds := range [][]string{d.SubjectKinds, d.ObjectKinds} {
		seen := map[string]bool{}
		for _, kind := range kinds {
			if !validGraphName(kind) || seen[kind] {
				return Fail("INVALID_TYPE", "Endpoint kinds must be distinct registered entity kinds.")
			}
			seen[kind] = true
		}
	}
	return ValidateSource(a.Source)
}

func prepareAssertion(a AssertionWrite, now time.Time) (Assertion, error) {
	if err := validatePropertyShape(a.Properties); err != nil {
		return Assertion{}, err
	}
	if !ValidID(a.RequestKey) || !oneOf(a.Kind, "relation", "attribute") || !validGraphName(a.Type) || !ValidID(a.SubjectID) || (a.ContextID != "" && !ValidID(a.ContextID)) || (a.PeriodLabel != "" && !textValid(a.PeriodLabel, 128)) {
		return Assertion{}, Fail("INVALID_ASSERTION", "Use verified entity IDs, a registered type and a stable request UUID.")
	}
	if (a.Kind == "relation" && (!ValidID(a.ObjectID) || a.Value != nil)) || (a.Kind == "attribute" && (a.ObjectID != "" || a.Value == nil)) {
		return Assertion{}, Fail("INVALID_ASSERTION", "Relations require object_id; attributes require a scalar value, including false or zero.")
	}
	if err := ValidateSource(a.Source); err != nil {
		return Assertion{}, err
	}
	// Reuse fact validity semantics, including Europe/Paris and actual precision.
	r, err := Prepare("fact", Write{RequestKey: a.RequestKey, Text: a.Type, Source: a.Source, ValidFrom: a.ValidFrom, ValidTo: a.ValidTo}, now)
	if err != nil {
		return Assertion{}, err
	}
	return Assertion{ID: r.ID, Kind: a.Kind, Type: a.Type, SubjectID: a.SubjectID, ObjectID: a.ObjectID, Value: a.Value, Properties: a.Properties, ContextID: a.ContextID, PeriodLabel: a.PeriodLabel, ValidFrom: a.ValidFrom, ValidTo: a.ValidTo, TimeStart: r.TimeStart, TimeEnd: r.TimeEnd, Version: 1, CreatedAt: r.CreatedAt, UpdatedAt: r.UpdatedAt, Source: a.Source}, nil
}

const civilRecordTranscriptionType = "civil_record_transcription"
const civilRecordTranscriptionLimit = 16000

func validateGraphAttributeValue(value any, definition GraphType) error {
	if definition.Name == civilRecordTranscriptionType && definition.ValueType == "string" {
		if transcript, ok := value.(string); !ok || !textValid(transcript, civilRecordTranscriptionLimit) {
			return Fail("INVALID_VALUE", "Transcription must be text of at most 16,000 UTF-8 bytes.")
		}
		return nil
	}
	return validateGraphValue(value, definition.ValueType)
}

func validateGraphValue(value any, kind string) error {
	valid := false
	switch v := value.(type) {
	case string:
		valid = kind == "string" && textValid(v, 1024)
		if kind == "date" {
			_, _, _, err := Period(v)
			valid = err == nil
		}
	case bool:
		valid = kind == "boolean"
	case float64:
		valid = kind == "number" && !math.IsNaN(v) && !math.IsInf(v, 0)
	default:
		// Direct Go callers may supply integer values; JSON/MCP numbers are float64.
		if kind == "number" {
			b, err := json.Marshal(value)
			var n float64
			valid = err == nil && string(b) != "null" && json.Unmarshal(b, &n) == nil && !math.IsNaN(n) && !math.IsInf(n, 0)
		}
	}
	if !valid {
		return Fail("INVALID_VALUE", "Attribute value must match its declared bounded scalar type.")
	}
	return nil
}
