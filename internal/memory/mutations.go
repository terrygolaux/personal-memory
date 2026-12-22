package memory

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"strings"
	"time"
)

// ActionFields is the single contract used by validation and MCP JSON schemas.
var ActionFields = map[string][]string{
	"create_entity":          {"id", "ref", "kind", "name", "aliases", "given_names", "family_name"},
	"update_entity":          {"id", "expected_version", "name", "kind", "aliases", "given_names", "family_name"},
	"merge_entity":           {"id", "expected_version", "target_id"},
	"purge_entity":           {"id", "expected_version", "cascade", "detach_memories"},
	"define_type":            {"category", "name", "definition"},
	"revise_type":            {"category", "name", "expected_version", "definition"},
	"retire_type":            {"category", "name", "expected_version"},
	"restore_type":           {"category", "name", "expected_version"},
	"purge_type":             {"category", "name", "expected_version", "cascade", "detach_memories"},
	"create_assertion":       {"id", "ref", "assertion"},
	"update_assertion":       {"id", "expected_version", "assertion"},
	"create_memory":          {"id", "ref", "kind", "memory"},
	"update_memory":          {"id", "expected_version", "kind", "memory"},
	"purge_memory":           {"id", "expected_version"},
	"retarget_assertion":     {"id", "expected_version", "endpoint", "target_id"},
	"migrate_assertion_type": {"id", "expected_version", "target_type"},
	"purge_assertion":        {"id", "expected_version"},
	"retarget_memory":        {"id", "expected_version", "entity_id", "target_id"},
	"detach_memory_history":  {"id", "expected_version", "entity_id", "kind", "before_version", "limit"},
	"purge_history":          {"category", "id", "expected_version", "before_version", "limit"},
	"import_object":          {"import"},
}

func validateAction(c GraphChange) error {
	allowed, ok := ActionFields[c.Action]
	if !ok {
		return Fail("INVALID_INPUT", "Unknown graph administration action.")
	}
	fields := map[string]json.RawMessage{}
	_ = json.Unmarshal([]byte(JSON(c)), &fields)
	for field := range fields {
		if field == "action" {
			continue
		}
		found := false
		for _, name := range allowed {
			if name == field {
				found = true
				break
			}
		}
		if !found {
			return &Error{Code: "INVALID_INPUT", Message: "Field is not accepted for this action.", Details: map[string]any{"action": c.Action, "field": field}}
		}
	}
	return nil
}

func resolveChanges(c ChangeSet) (ChangeSet, error) {
	// Deep copy: callers and retries retain their original input.
	var out ChangeSet
	decoder := json.NewDecoder(bytes.NewBufferString(JSON(c)))
	decoder.UseNumber()
	if err := decoder.Decode(&out); err != nil {
		return out, Fail("INVALID_INPUT", "Invalid batch JSON.")
	}
	refs := map[string]string{}
	for i := range out.Changes {
		v := &out.Changes[i]
		if err := validateAction(*v); err != nil {
			return out, err
		}
		if strings.HasPrefix(v.Action, "create_") {
			if v.ID == "" {
				v.ID = UUID()
			}
			if v.Ref != "" {
				if !validGraphName(v.Ref) || refs[v.Ref] != "" {
					return out, Fail("INVALID_REFERENCE", "Local references must be distinct ASCII names.")
				}
				refs[v.Ref] = v.ID
			}
		}
	}
	resolve := func(p *string) error {
		if strings.HasPrefix(*p, "$") {
			id, ok := refs[strings.TrimPrefix(*p, "$")]
			if !ok {
				return Fail("INVALID_REFERENCE", "Unknown local object reference.")
			}
			*p = id
		}
		return nil
	}
	for i := range out.Changes {
		v := &out.Changes[i]
		ids := []*string{&v.ID, &v.TargetID, &v.EntityID}
		if v.Assertion != nil {
			ids = append(ids, &v.Assertion.SubjectID, &v.Assertion.ObjectID, &v.Assertion.ContextID)
		}
		if v.Memory != nil {
			for j := range v.Memory.Entities {
				ids = append(ids, &v.Memory.Entities[j].ID)
			}
		}
		for _, p := range ids {
			if err := resolve(p); err != nil {
				return out, err
			}
		}
	}
	return out, nil
}

func insertAssertion(ctx context.Context, tx *sql.Tx, owner string, r Assertion) error {
	_, err := tx.ExecContext(ctx, `INSERT INTO graph_assertions(owner,id,kind,type_name,subject_id,object_id,context_id,period_label,version,created_at,time_start,time_end,payload)
 VALUES(?,?,?,?,?,NULLIF(?,''),NULLIF(?,''),?,?,?,?,?,?)`, owner, r.ID, r.Kind, r.Type, r.SubjectID, r.ObjectID, r.ContextID, r.PeriodLabel, r.Version, r.CreatedAt, r.TimeStart, r.TimeEnd, JSON(r))
	return err
}
func insertMemory(ctx context.Context, tx *sql.Tx, owner string, r Record) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO memories(owner,id,kind,text,version,created_at,time_start,time_end,payload,entity_keys,owner_key) VALUES(?,?,?,?,?,?,?,?,?,?,?)", owner, r.ID, r.Kind, r.Text, r.Version, r.CreatedAt, r.TimeStart, r.TimeEnd, JSON(r), sqliteKeys(r), Hash(owner))
	if err != nil {
		return err
	}
	return sqliteLinks(ctx, tx, owner, r)
}

func (a *adminBatch) contentChange(c GraphChange) error {
	creating := strings.HasPrefix(c.Action, "create_")
	if !ValidID(c.ID) {
		return Fail("INVALID_INPUT", "A verified object UUID is required.")
	}
	if strings.HasSuffix(c.Action, "assertion") {
		if c.Assertion == nil {
			return Fail("INVALID_INPUT", "Supply the complete assertion.")
		}
		w := c.Assertion.write(c.ID, a.source)
		r, err := prepareAssertion(w, time.Now())
		if err != nil {
			return err
		}
		r.ID = c.ID
		if creating {
			if err = a.notPurged("assertion", r.ID); err != nil {
				return err
			}
			if err = insertAssertion(a.ctx, a.tx, a.owner, r); err != nil {
				return importSQLError(err)
			}
			if err = a.mark("assertion", r.ID); err != nil {
				return err
			}
			return a.audit(c.Action, r.ID, 1)
		}
		old, err := sqliteAssertion(a.ctx, a.tx, a.owner, c.ID)
		if err != nil {
			return err
		}
		if old.Version != c.ExpectedVersion {
			return Conflict()
		}
		r.Version, r.CreatedAt = old.Version, old.CreatedAt
		// Inheriting the batch source supplies a correction reason. Only an
		// explicitly provided content source replaces the factual evidence.
		if c.Assertion.Source == nil {
			r.Source = old.Source
		}
		return a.writeAssertion(old, r, true)
	}
	if c.Memory == nil {
		return Fail("INVALID_INPUT", "Supply the complete memory.")
	}
	w := c.Memory.write(c.ID, a.source)
	// Batch entity links are references; the server supplies canonical labels.
	w.Entities = append([]Entity(nil), w.Entities...)
	for i := range w.Entities {
		e, err := sqliteEntity(a.ctx, a.tx, a.owner, w.Entities[i].ID)
		if err != nil {
			return err
		}
		if w.Entities[i].Name != "" && w.Entities[i].Name != e.Name || w.Entities[i].Kind != "" && w.Entities[i].Kind != e.Kind {
			return Fail("ENTITY_CONFLICT", "Entity labels differ from the referenced identity.")
		}
		w.Entities[i].Name, w.Entities[i].Kind = e.Name, e.Kind
		if w.Entities[i].Role == "" {
			w.Entities[i].Role = "subject"
		}
	}
	kind := c.Kind
	var old Record
	if !creating {
		var err error
		old, err = sqliteRecord(a.ctx, a.tx, a.owner, c.ID)
		if err != nil {
			return err
		}
		if old.Version != c.ExpectedVersion {
			return Conflict()
		}
		kind = old.Kind
		if c.Memory.Tags == nil {
			w.Tags = old.Tags
		}
		if c.Kind != "" {
			kind = c.Kind
		}
	}
	r, err := prepare(kind, w, time.Now(), validGraphName)
	if err != nil {
		return err
	}
	r.ID = c.ID
	if creating {
		if err = a.notPurged("memory", r.ID); err != nil {
			return err
		}
		if err = insertMemory(a.ctx, a.tx, a.owner, r); err != nil {
			return importSQLError(err)
		}
		if err = a.mark("memory", r.ID); err != nil {
			return err
		}
		return a.audit(c.Action, r.ID, 1)
	}
	r.Version, r.CreatedAt = old.Version, old.CreatedAt
	if c.Memory.Source == nil {
		r.Source = old.Source
	}
	return a.writeMemory(old, r, true)
}

func (a *adminBatch) purgeMemory(c GraphChange) error {
	old, err := sqliteRecord(a.ctx, a.tx, a.owner, c.ID)
	if err != nil {
		return err
	}
	if old.Version != c.ExpectedVersion {
		return &Error{Code: "VERSION_CONFLICT", Message: "The memory version differs at this step of the ordered batch. Fetch its current version and account for earlier changes in this batch.", Details: map[string]any{"category": "memory", "id": c.ID, "expected_version": c.ExpectedVersion, "actual_version": old.Version}}
	}
	a.capture("memory", old.ID, old)
	var count int
	if err = a.tx.QueryRowContext(a.ctx, "SELECT count(*) FROM revisions WHERE owner=? AND memory_id=?", a.owner, c.ID).Scan(&count); err != nil {
		return err
	}
	a.impact.Permanent = true
	a.impact.HistoryRowsPurged += count
	if _, err = a.tx.ExecContext(a.ctx, "DELETE FROM memories WHERE owner=? AND id=?", a.owner, c.ID); err != nil {
		return err
	}
	if err = a.invalidateReceipts(c.ID); err != nil {
		return err
	}
	if _, err = a.tx.ExecContext(a.ctx, "INSERT OR IGNORE INTO graph_tombstones(owner,category,id) VALUES(?,'memory',?)", a.owner, c.ID); err != nil {
		return err
	}
	if a.purgedMemories == nil {
		a.purgedMemories = map[string]bool{}
	}
	a.purgedMemories[c.ID] = true
	if err = a.mark("memory", c.ID); err != nil {
		return err
	}
	return a.audit(c.Action, c.ID, old.Version)
}

// Projection summaries keep previews readable without echoing private sources.
type GraphSummary struct {
	Properties           map[string]any                         `json:"properties,omitempty"`
	PropertyDefinitions  map[string]AssertionPropertyDefinition `json:"property_definitions,omitempty"`
	Aliases              []string                               `json:"aliases,omitempty"`
	AliasCount           int                                    `json:"alias_count,omitempty"`
	AliasesTruncated     bool                                   `json:"aliases_truncated,omitempty"`
	MergedInto           string                                 `json:"merged_into,omitempty"`
	EntityIDs            []string                               `json:"entity_ids,omitempty"`
	OccurredAt           string                                 `json:"occurred_at,omitempty"`
	ValidFrom            string                                 `json:"valid_from,omitempty"`
	ValidTo              string                                 `json:"valid_to,omitempty"`
	PeriodLabel          string                                 `json:"period_label,omitempty"`
	SubjectKinds         []string                               `json:"subject_kinds,omitempty"`
	ObjectKinds          []string                               `json:"object_kinds,omitempty"`
	Description          string                                 `json:"description,omitempty"`
	DescriptionTruncated bool                                   `json:"description_truncated,omitempty"`
	Version              int64                                  `json:"version"`
	Label                string                                 `json:"label,omitempty"`
	Kind                 string                                 `json:"kind,omitempty"`
	Status               string                                 `json:"status,omitempty"`
	Type                 string                                 `json:"type,omitempty"`
	SubjectID            string                                 `json:"subject_id,omitempty"`
	ObjectID             string                                 `json:"object_id,omitempty"`
	ContextID            string                                 `json:"context_id,omitempty"`
	Value                any                                    `json:"value,omitempty"`
	ValueTruncated       bool                                   `json:"value_truncated,omitempty"`
}
type GraphEffect struct {
	Category string        `json:"category"`
	ID       string        `json:"id"`
	Before   *GraphSummary `json:"before,omitempty"`
	After    *GraphSummary `json:"after,omitempty"`
}

func summary(v any) *GraphSummary {
	switch r := v.(type) {
	case Entity:
		out := &GraphSummary{Version: r.Version, Label: r.Name, Kind: r.Kind, Status: r.Status, MergedInto: r.MergedInto, AliasCount: len(r.Aliases)}
		for i, alias := range r.Aliases {
			if i >= 3 {
				out.AliasesTruncated = true
				break
			}
			runes := []rune(alias)
			if len(runes) > 40 {
				alias = string(runes[:40]) + "…"
				out.AliasesTruncated = true
			}
			out.Aliases = append(out.Aliases, alias)
		}
		return out
	case Record:
		text := []rune(r.Text)
		if len(text) > 120 {
			text = text[:120]
		}
		out := &GraphSummary{Version: r.Version, Label: string(text), Kind: r.Kind, OccurredAt: r.OccurredAt, ValidFrom: r.ValidFrom, ValidTo: r.ValidTo}
		for _, e := range r.Entities {
			out.EntityIDs = append(out.EntityIDs, e.ID)
		}
		return out
	case Assertion:
		value, truncated := truncateValue(r.Value)
		return &GraphSummary{Properties: r.Properties, ValidFrom: r.ValidFrom, ValidTo: r.ValidTo, PeriodLabel: r.PeriodLabel, ValueTruncated: truncated, Version: r.Version, Kind: r.Kind, Type: r.Type, SubjectID: r.SubjectID, ObjectID: r.ObjectID, ContextID: r.ContextID, Value: value}
	case GraphType:
		description := []rune(r.Description)
		truncated := len(description) > 120
		if truncated {
			description = description[:120]
		}
		return &GraphSummary{PropertyDefinitions: r.Properties, Version: r.Version, Label: r.Name, Kind: r.Category, Status: r.Status, Type: r.ValueType, SubjectKinds: r.SubjectKinds, ObjectKinds: r.ObjectKinds, Description: string(description), DescriptionTruncated: truncated}
	}
	return nil
}
func (a *adminBatch) capture(category, id string, v any) {
	trackRead(a.ctx, category, id, v)
	if a.before == nil {
		return
	}
	key := category + ":" + id
	if _, ok := a.before[key]; !ok {
		a.before[key] = summary(v)
	}
}
func graphObject(ctx context.Context, tx *sql.Tx, owner, category, id string) (any, error) {
	switch category {
	case "entity":
		return sqliteEntity(ctx, tx, owner, id)
	case "memory":
		return sqliteRecord(ctx, tx, owner, id)
	case "assertion":
		return sqliteAssertion(ctx, tx, owner, id)
	case "type":
		p := strings.SplitN(id, ":", 2)
		if len(p) != 2 {
			return nil, Missing()
		}
		return sqliteGraphType(ctx, tx, owner, p[0], p[1])
	}
	return nil, fmt.Errorf("unknown graph object category")
}
