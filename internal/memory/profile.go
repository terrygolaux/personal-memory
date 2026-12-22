package memory

import "context"

// EntityProfileReader serves the entity profiles of the web interface.
type EntityProfileReader interface {
	EntityProfile(context.Context, string, EntityProfileQuery) (EntityDetail, error)
}

type EntityProfileQuery struct {
	Exploration *ExplorationFilters `json:"-"`
	ID          string              `json:"id,omitempty" jsonschema:"Verified entity UUID. Supply either id or an exact name/alias, never both. Use the returned entity.id for continuation."`
	Name        string              `json:"name,omitempty" jsonschema:"Exact name or alias, case-insensitive. Homonyms require choosing an ID with search_entities; prefixes are not resolved automatically."`
	Kind        string              `json:"kind,omitempty" jsonschema:"Optional entity kind to disambiguate a name; only valid with name."`
	Sections    []string            `json:"sections,omitempty" jsonschema:"Optional nonempty selection: identity, memories, assertions. Identity is always returned. Omit for memories and assertions; use identity alone for resolution without content reads. Continue only the sections still needed."`
	GraphType   string              `json:"graph_type,omitempty" jsonschema:"Exact registered relation or attribute type to read. Filters assertions only and requires that section."`
	At          string              `json:"at,omitempty" jsonschema:"Absolute date/period overlapping assertion validity; omit for all periods. Does not filter memories."`
	PeriodLabel string              `json:"period_label,omitempty" jsonschema:"Exact named assertion period. Does not filter memories."`
	Limit       int                 `json:"limit,omitempty" jsonschema:"Memory page size, 1–50; default 20. Byte budgets can shorten a page."`
	Cursor      string              `json:"cursor,omitempty" jsonschema:"Continue memories.next_cursor with the returned entity.id and unchanged limit."`
	GraphLimit  int                 `json:"graph_limit,omitempty" jsonschema:"Assertion page size, 1–50; default 20. Byte budgets can shorten a page."`
	GraphCursor string              `json:"graph_cursor,omitempty" jsonschema:"Continue assertions.next_cursor with returned entity.id and unchanged graph_limit, graph_type, at and period_label. Select assertions to continue that section alone."`
}

// EntityProfileScope distinguishes unloaded sections from empty search results.
// Historical calls omit this metadata and keep their original response shape.
type EntityProfileScope struct {
	Sections    []string `json:"sections"`
	GraphType   string   `json:"graph_type,omitempty"`
	At          string   `json:"at,omitempty"`
	PeriodLabel string   `json:"period_label,omitempty"`
}

// Labels make endpoints readable without duplicating their sources or profiles.
type EntityLabel struct {
	ID     string `json:"id"`
	Name   string `json:"name"`
	Kind   string `json:"kind"`
	Status string `json:"status"`
}
