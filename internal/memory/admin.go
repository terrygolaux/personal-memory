package memory

import (
	"context"
	"encoding/json"
)

// GraphAdmin is an optional store capability, detected by type assertion.
type GraphAdmin interface {
	PlanGraphChanges(context.Context, string, ChangeSet) (GraphPlan, error)
	ApplyGraphChanges(context.Context, string, ApplyGraphPlan) (GraphApplied, error)
	GraphHistory(context.Context, string, HistoryQuery) (HistoryPage, error)
	ExportGraph(context.Context, string, GraphExportQuery) (GraphExport, error)
}

type GraphChange struct {
	GivenNames      *GivenNames         `json:"given_names,omitempty" jsonschema:"Person only. Ordered array; each entry is one complete given name, preserving compound names and order. Omit to preserve; empty array clears."`
	FamilyName      *string             `json:"family_name,omitempty" jsonschema:"Person civil family name. Omit to preserve; empty string clears."`
	Ref             string              `json:"ref,omitempty" jsonschema:"Local name for a newly created object. Refer to it as $name elsewhere in this batch."`
	Assertion       *AssertionContent   `json:"assertion,omitempty"`
	Memory          *MemoryContent      `json:"memory,omitempty"`
	Action          string              `json:"action" jsonschema:"create_assertion, update_assertion, create_memory, update_memory, purge_memory, create_entity, update_entity, merge_entity, purge_entity, define_type, revise_type, retire_type, restore_type, purge_type, retarget_assertion, migrate_assertion_type, purge_assertion, retarget_memory, detach_memory_history, purge_history or import_object"`
	ID              string              `json:"id,omitempty" jsonschema:"Verified entity/assertion/memory UUID; category:name for type history. For create_entity omit to allocate a new ID in the plan."`
	Category        string              `json:"category,omitempty" jsonschema:"entity, relation or attribute for type operations"`
	Name            string              `json:"name,omitempty"`
	Kind            string              `json:"kind,omitempty"`
	ExpectedVersion int64               `json:"expected_version,omitempty" jsonschema:"Required for edits and purges: version at this step of the ordered batch. Earlier edits or detachments can increment it. To purge an identity and selected linked memories, purge those memories first, then assertions, then the identity; preserve unrelated/shared objects."`
	TargetID        string              `json:"target_id,omitempty" jsonschema:"Verified target UUID for merge or assertion retargeting; omit to clear a context endpoint or detach a memory link"`
	TargetType      string              `json:"target_type,omitempty"`
	BeforeVersion   int64               `json:"before_version,omitempty" jsonschema:"Only prior versions below this value for history operations; omit for all prior versions."`
	Limit           int                 `json:"limit,omitempty" jsonschema:"History-operation batch size, 1–50; default 50."`
	EntityID        string              `json:"entity_id,omitempty" jsonschema:"Existing memory entity link to replace or detach in retarget_memory"`
	Endpoint        string              `json:"endpoint,omitempty" jsonschema:"subject, object or context for retarget_assertion"`
	Aliases         *[]string           `json:"aliases,omitempty" jsonschema:"Complete replacement aliases; omit to preserve."`
	Definition      *GraphType          `json:"definition,omitempty"`
	Cascade         bool                `json:"cascade,omitempty" jsonschema:"Explicitly include dependent assertions/types/entities; purge also removes dependent assertion histories."`
	Import          *GraphTransferEntry `json:"import,omitempty" jsonschema:"One format-v1 export entry for import_object. Collisions are rejected; import dependencies before their references."`
	DetachMemories  bool                `json:"detach_memories,omitempty" jsonschema:"Explicitly detach entity links, preserving memories and sources. Purge also removes these links from prior memory revisions."`
}

type ChangeSet struct {
	Changes []GraphChange `json:"changes" jsonschema:"Ordered atomic recording or administration batch of 1–50 actions within 24000 bytes. Create dependencies before use; reuse verified existing IDs or local $ref names. Final graph validity is checked after the complete batch."`
	Source  Source        `json:"source" jsonschema:"Exact user statement supporting this batch. Nested memory/assertion payloads inherit it unless they provide their own supporting source."`
}

type GraphImpact struct {
	EffectsTruncated     bool          `json:"effects_truncated,omitempty"`
	AffectedTruncated    bool          `json:"affected_truncated,omitempty"`
	LinkedViewsRefreshed int           `json:"linked_views_refreshed,omitempty"`
	Effects              []GraphEffect `json:"effects,omitempty"`
	Entities             int           `json:"entities"`
	Types                int           `json:"types"`
	Assertions           int           `json:"assertions"`
	Memories             int           `json:"memories"`
	HistoryRowsPurged    int           `json:"history_rows_purged"`
	ReceiptsInvalidated  int           `json:"receipts_invalidated"`
	Permanent            bool          `json:"permanent"`
	Affected             []string      `json:"affected" jsonschema:"Exact affected entity, assertion, memory and type identifiers; at most 300 changes per batch."`
}

type GraphPlan struct {
	PlanID    string      `json:"plan_id,omitempty"`
	ExpiresAt string      `json:"expires_at,omitempty"`
	Revision  int64       `json:"revision"`
	Digest    string      `json:"digest"`
	ChangeSet ChangeSet   `json:"change_set"`
	Impact    GraphImpact `json:"impact"`
}

type ApplyGraphPlan struct {
	RequestKey string    `json:"request_key"`
	PlanID     string    `json:"plan_id,omitempty"`
	Plan       GraphPlan `json:"plan,omitempty" jsonschema:"Unchanged plan returned by plan_graph_changes; stale plans must be recalculated."`
}

type GraphApplied struct {
	Revision int64       `json:"revision"`
	Impact   GraphImpact `json:"impact"`
}

type HistoryQuery struct {
	Category      string `json:"category" jsonschema:"entity, type, assertion or memory"`
	ID            string `json:"id" jsonschema:"UUID for entities/assertions/memories; category:name for types"`
	BeforeVersion int64  `json:"before_version,omitempty"`
	Limit         int    `json:"limit,omitempty"`
}

type HistoryEntry struct {
	ChangedAt        string  `json:"changed_at,omitempty" jsonschema:"Recorded correction timestamp, when known from original local audit. Absent for unavailable or imported audit."`
	Version          int64   `json:"version"`
	Payload          any     `json:"payload"`
	CorrectionSource *Source `json:"correction_source,omitempty"`
}

type HistoryPage struct {
	Current           any            `json:"current,omitempty" jsonschema:"Current object read in the same snapshot as the history page."`
	Items             []HistoryEntry `json:"items"`
	NextBeforeVersion int64          `json:"next_before_version,omitempty"`
}

// Omit the legacy embedded plan when the caller uses the managed plan ID.
func (w ApplyGraphPlan) MarshalJSON() ([]byte, error) {
	if w.PlanID != "" {
		return json.Marshal(struct {
			RequestKey string `json:"request_key"`
			PlanID     string `json:"plan_id"`
		}{w.RequestKey, w.PlanID})
	}
	return json.Marshal(struct {
		RequestKey string    `json:"request_key"`
		Plan       GraphPlan `json:"plan"`
	}{w.RequestKey, w.Plan})
}
