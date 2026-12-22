package memory

import (
	"context"
	"encoding/json"
)

// DomainStore is the versioned model-facing contract served by the domain-v1
// MCP catalogue. Implementations own atomicity and identity resolution.
type DomainStore interface {
	DomainEntities(context.Context, string, DomainEntityQuery) (DomainPage, error)
	DomainSearch(context.Context, string, DomainSearch) (DomainPage, error)
	DomainRead(context.Context, string, DomainRead) (DomainReadPage, error)
	DomainRecord(context.Context, string, DomainRecord) (DomainReceipt, error)
	DomainCorrect(context.Context, string, DomainCorrection) (DomainReceipt, error)
	DomainUpdateEntity(context.Context, string, DomainEntityUpdate) (DomainReceipt, error)
	DomainDelete(context.Context, string, DomainDelete) (DomainReceipt, error)
}

type DomainSelector struct {
	ID   string `json:"id,omitempty"`
	Name string `json:"name,omitempty"`
	Kind string `json:"kind,omitempty"`
}
type DomainEntityQuery struct {
	Query  string `json:"query,omitempty"`
	Kind   string `json:"kind,omitempty"`
	Limit  int    `json:"limit,omitempty"`
	Cursor string `json:"cursor,omitempty"`
}
type DomainSearch struct {
	Properties  []AssertionPropertyFilter `json:"properties,omitempty" jsonschema:"Up to four ANDed property comparisons. Requires corpus=assertions and an exact type; specify kind if ambiguous. Missing values never match, even ne."`
	Entity      *DomainSelector           `json:"entity,omitempty"`
	Text        string                    `json:"text,omitempty"`
	Tag         string                    `json:"tag,omitempty" jsonschema:"Exact memory tag, ignoring case and preserving accents. Requires corpus=memories."`
	Corpus      string                    `json:"corpus,omitempty" jsonschema:"all (default), memories, or assertions. Corpus-specific filters require that corpus."`
	Kind        string                    `json:"kind,omitempty" jsonschema:"event/fact/decision for memories; relation/attribute for assertions."`
	Type        string                    `json:"type,omitempty"`
	Role        string                    `json:"role,omitempty" jsonschema:"Assertion entity role: subject, object or context. Requires entity."`
	ContextID   string                    `json:"context_id,omitempty"`
	At          string                    `json:"at,omitempty"`
	PeriodLabel string                    `json:"period_label,omitempty"`
	From        string                    `json:"from,omitempty"`
	To          string                    `json:"to,omitempty"`
	Limit       int                       `json:"limit,omitempty"`
	Cursor      string                    `json:"cursor,omitempty"`
}
type DomainObject struct {
	Category string        `json:"category"`
	ID       string        `json:"id"`
	Version  int64         `json:"version"`
	Data     any           `json:"data,omitempty"`
	Entities []EntityLabel `json:"entities,omitempty"`
	Omitted  []string      `json:"omitted,omitempty" jsonschema:"Explicitly omitted sections; retrieve with read_objects. Never treat the item as complete evidence."`
}
type DomainPage struct {
	Items      []DomainObject `json:"items"`
	Scope      any            `json:"scope"`
	Revision   int64          `json:"revision"`
	Complete   bool           `json:"complete"`
	NextCursor string         `json:"next_cursor,omitempty"`
}
type DomainRef struct {
	Category string `json:"category" jsonschema:"entity, memory or assertion"`
	ID       string `json:"id"`
}
type DomainRead struct {
	Objects []DomainRef `json:"objects"`
	View    string      `json:"view,omitempty" jsonschema:"full (default), content, evidence or history. History data contains payload (original version), correction_source (why it became the next version) and changed_at when known."`
	Limit   int         `json:"limit,omitempty"`
	Cursor  string      `json:"cursor,omitempty"`
}
type DomainFragment struct {
	Encoding   string `json:"encoding"`
	Offset     int    `json:"offset"`
	TotalBytes int    `json:"total_bytes"`
	Text       string `json:"text" jsonschema:"Exact UTF-8 fragment of serialized JSON. Concatenate in byte-offset order before parsing; individual fragments are not complete JSON."`
	Complete   bool   `json:"complete"`
}
type DomainReadItem struct {
	Category string          `json:"category"`
	ID       string          `json:"id"`
	Version  int64           `json:"version"`
	View     string          `json:"view"`
	Data     any             `json:"data,omitempty"`
	Fragment *DomainFragment `json:"fragment,omitempty"`
}
type DomainReadPage struct {
	Items      []DomainReadItem `json:"items"`
	Revision   int64            `json:"revision"`
	Complete   bool             `json:"complete"`
	NextCursor string           `json:"next_cursor,omitempty"`
}
type DomainNewEntity struct {
	GivenNames   GivenNames `json:"given_names,omitempty" jsonschema:"Ordered given names. One complete given name per entry, including spaces or hyphens; the first is used for the daily name."`
	FamilyName   string     `json:"family_name,omitempty"`
	Name         string     `json:"name,omitempty"`
	Kind         string     `json:"kind"`
	Aliases      []string   `json:"aliases,omitempty"`
	AllowHomonym bool       `json:"allow_homonym,omitempty" jsonschema:"Person only. Set true when evidence establishes a distinct new person despite a matching name or alias. Allocates a new ID."`
}
type DomainBinding struct {
	Ref    string           `json:"ref"`
	ID     string           `json:"id,omitempty"`
	Name   string           `json:"name,omitempty"`
	Kind   string           `json:"kind,omitempty"`
	Create *DomainNewEntity `json:"create,omitempty"`
}
type DomainNewMemory struct {
	Ref  string `json:"ref,omitempty"`
	Kind string `json:"kind"`
	MemoryContent
}
type DomainNewAssertion struct {
	Ref string `json:"ref,omitempty"`
	AssertionContent
}
type DomainRecord struct {
	RequestKey  string               `json:"request_key"`
	Entities    []DomainBinding      `json:"entities,omitempty"`
	Definitions []GraphType          `json:"definitions,omitempty"`
	Memories    []DomainNewMemory    `json:"memories,omitempty"`
	Assertions  []DomainNewAssertion `json:"assertions,omitempty"`
	Source      Source               `json:"source"`
}
type DomainPatch struct {
	Category        string                     `json:"category"`
	ID              string                     `json:"id"`
	ExpectedVersion int64                      `json:"expected_version"`
	Patch           map[string]json.RawMessage `json:"patch"`
}
type DomainCorrection struct {
	RequestKey   string        `json:"request_key"`
	Changes      []DomainPatch `json:"changes"`
	ChangeSource Source        `json:"change_source"`
}
type DomainEntityUpdate struct {
	GivenNames      *GivenNames `json:"given_names,omitempty" jsonschema:"Person only. Ordered array; each entry is one complete given name, preserving compound names and order. Omit to preserve; empty array clears."`
	FamilyName      *string     `json:"family_name,omitempty" jsonschema:"Person civil family name. Omit to preserve; empty string clears."`
	RequestKey      string      `json:"request_key"`
	ID              string      `json:"id"`
	ExpectedVersion int64       `json:"expected_version"`
	Name            string      `json:"name,omitempty"`
	AddAliases      []string    `json:"add_aliases,omitempty"`
	RemoveAliases   []string    `json:"remove_aliases,omitempty"`
	Source          Source      `json:"source"`
}
type DomainDeleteTarget struct {
	Category        string `json:"category"`
	ID              string `json:"id"`
	ExpectedVersion int64  `json:"expected_version"`
}
type DomainDelete struct {
	RequestKey string               `json:"request_key"`
	Objects    []DomainDeleteTarget `json:"objects"`
}
type DomainReceipt struct {
	Objects  []KnowledgeObject `json:"objects"`
	Revision int64             `json:"revision"`
	Deleted  bool              `json:"deleted,omitempty"`
}
