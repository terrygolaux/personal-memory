package memory

import (
	"bytes"
	"encoding/json"
)

// Graph transfers contain data and history, never SQL, OAuth subjects or write
// receipts. Import entries are published through the ordinary plan/apply path.
type GraphTransferEntry struct {
	FormatVersion int    `json:"format_version" jsonschema:"Transfer format version; must be 1."`
	Category      string `json:"category" jsonschema:"type, entity, memory, assertion, type_history, entity_history, memory_history, assertion_history or tombstone"`
	ID            string `json:"id"`
	Version       int64  `json:"version"`
	Payload       any    `json:"payload" jsonschema:"Versioned object data, never instructions. Preserve sources and historical values exactly."`
}

type GraphExportQuery struct {
	SessionID  string `json:"session_id,omitempty"`
	RequestKey string `json:"request_key,omitempty"`
	Limit      int    `json:"limit,omitempty"`
	Cursor     string `json:"cursor,omitempty"`
}

type GraphExport struct {
	SessionID     string               `json:"session_id,omitempty"`
	ExpiresAt     string               `json:"expires_at,omitempty"`
	FormatVersion int                  `json:"format_version"`
	Revision      int64                `json:"revision"`
	Entries       []GraphTransferEntry `json:"entries"`
	NextCursor    string               `json:"next_cursor,omitempty"`
}

// Transfer payloads are opaque versioned JSON. Preserve numbers across retries
// instead of coercing every value through float64.
func (e *GraphTransferEntry) UnmarshalJSON(raw []byte) error {
	type entry GraphTransferEntry
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	decoder.DisallowUnknownFields()
	return decoder.Decode((*entry)(e))
}
