package memory

import "context"

// GraphService exposes ordinary identity commands and managed administration.
type GraphService interface {
	UpdateEntity(context.Context, string, EntityUpdate) (Entity, error)
	GraphOverview(context.Context, string) (GraphOverview, error)
	GraphDependencies(context.Context, string, DependencyQuery) (DependencyPage, error)
	GetGraphPlan(context.Context, string, PlanQuery) (GraphPlan, error)
	BeginGraphExport(context.Context, string, ExportStart) (GraphExport, error)
	BeginGraphImport(context.Context, string, ImportStart) (ImportSession, error)
	StageGraphImport(context.Context, string, ImportChunk) (ImportSession, error)
	CommitGraphImport(context.Context, string, ImportCommit) (GraphApplied, error)
	CancelGraphTransfer(context.Context, string, TransferCancel) (TransferCancelled, error)
}
type EntityUpdate struct {
	GivenNames      *GivenNames `json:"given_names,omitempty" jsonschema:"Person only. Ordered array; each entry is one complete given name, preserving compound names and order. Omit to preserve; empty array clears."`
	FamilyName      *string     `json:"family_name,omitempty" jsonschema:"Person civil family name. Omit to preserve; empty string clears."`
	RequestKey      string      `json:"request_key"`
	ID              string      `json:"id"`
	ExpectedVersion int64       `json:"expected_version"`
	Name            string      `json:"name,omitempty"`
	Aliases         *[]string   `json:"aliases,omitempty"`
	Source          Source      `json:"source"`
}
type StateCount struct {
	Category string `json:"category"`
	Status   string `json:"status,omitempty"`
	Count    int64  `json:"count"`
}
type GraphOverview struct {
	SchemaVersion      int          `json:"schema_version"`
	Counts             []StateCount `json:"counts"`
	Actions            []string     `json:"actions"`
	MaxBatchActions    int          `json:"max_batch_actions"`
	MaxAffectedObjects int          `json:"max_affected_objects"`
}
type DependencyQuery struct {
	Category string `json:"category" jsonschema:"entity or type"`
	ID       string `json:"id"`
	Limit    int    `json:"limit,omitempty"`
	Cursor   string `json:"cursor,omitempty"`
}
type GraphDependency struct {
	Category string        `json:"category"`
	ID       string        `json:"id"`
	Version  int64         `json:"version"`
	Usage    string        `json:"usage"`
	Summary  *GraphSummary `json:"summary,omitempty"`
}
type DependencyPage struct {
	Items      []GraphDependency `json:"items"`
	NextCursor string            `json:"next_cursor,omitempty"`
}
type ExportStart struct {
	RequestKey string `json:"request_key"`
}
type ImportStart struct {
	RequestKey string `json:"request_key"`
	Source     Source `json:"source"`
}
type ImportSession struct {
	SessionID string `json:"session_id"`
	Status    string `json:"status"`
	Entries   int    `json:"entries"`
	ExpiresAt string `json:"expires_at"`
}
type ImportChunk struct {
	SessionID string               `json:"session_id"`
	Entries   []GraphTransferEntry `json:"entries"`
}
type ImportCommit struct {
	SessionID  string `json:"session_id"`
	RequestKey string `json:"request_key"`
}
type TransferCancel struct {
	SessionID string `json:"session_id"`
}
type TransferCancelled struct {
	Cancelled bool `json:"cancelled"`
}
