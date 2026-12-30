package memory

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"

	"golang.org/x/text/unicode/norm"
)

var _ GraphStore = (*SQLite)(nil)

// UpdateRelationPropertySchema edits only the type's display metadata and
// adds optional definitions. Existing assertion keys and values are untouched.
func (s *SQLite) UpdateRelationPropertySchema(ctx context.Context, owner string, input RelationPropertySchemaUpdate) (GraphType, error) {
	if !ValidID(input.RequestKey) || !validGraphName(input.Type) || input.ExpectedVersion < 1 || len(input.LabelChanges)+len(input.Additions) == 0 || len(input.LabelChanges)+len(input.Additions) > 32 || len(JSON(input)) > 8192 {
		return GraphType{}, Fail("INVALID_INPUT", "Supply a relation type, expected version and bounded property label changes or additions.")
	}
	if err := ValidateSource(input.Source); err != nil {
		return GraphType{}, err
	}
	for key, label := range input.LabelChanges {
		if !propertyNamePattern.MatchString(key) || !validPropertyLabel(label) {
			return GraphType{}, propertyError("INVALID_PROPERTY", key, "Use a declared property and a non-empty display name of at most 128 characters.")
		}
	}
	for _, addition := range input.Additions {
		if !validPropertyLabel(addition.Label) || !oneOf(addition.ValueType, "string", "number", "boolean", "date") || len(addition.Description) > 512 {
			return GraphType{}, Fail("INVALID_PROPERTY", "Each new property needs a display name and a supported scalar type.")
		}
	}
	hash := Hash(struct {
		Operation string
		Input     RelationPropertySchemaUpdate
	}{"update_relation_property_schema", input})
	return sqliteTransaction(s, ctx, true, func(ctx context.Context, tx *sql.Tx) (GraphType, error) {
		cached, err := sqliteReceipt(ctx, tx, owner, input.RequestKey, hash)
		if err != nil {
			return GraphType{}, err
		}
		if cached != "" {
			var out GraphType
			err = decodeGraphJSON([]byte(cached), &out)
			return out, err
		}
		old, err := sqliteGraphType(ctx, tx, owner, "relation", input.Type)
		if err != nil {
			return GraphType{}, err
		}
		if old.Status != "active" {
			return GraphType{}, Fail("TYPE_RETIRED", "Restore the relation type before editing its properties.")
		}
		if old.Version != input.ExpectedVersion {
			return GraphType{}, Conflict()
		}
		properties := make(map[string]AssertionPropertyDefinition, len(old.Properties)+len(input.Additions))
		for key, definition := range old.Properties {
			definition.Enum = slices.Clone(definition.Enum)
			properties[key] = definition
		}
		for key, label := range input.LabelChanges {
			definition, ok := properties[key]
			if !ok {
				return GraphType{}, propertyError("UNKNOWN_PROPERTY", key, "Choose a property declared on this relation type.")
			}
			definition.Label = label
			properties[key] = definition
		}
		for _, addition := range input.Additions {
			key := propertyIdentifier(addition.Label, properties)
			description := addition.Description
			if strings.TrimSpace(description) == "" {
				description = addition.Label
			}
			properties[key] = AssertionPropertyDefinition{Label: addition.Label, Description: description, ValueType: addition.ValueType, Enum: slices.Clone(addition.Enum)}
		}
		if Hash(properties) == Hash(old.Properties) {
			return GraphType{}, Fail("INVALID_INPUT", "The property schema update does not change any labels or definitions.")
		}
		if err = validatePropertyDefinitions(properties); err != nil {
			return GraphType{}, err
		}
		definition := old
		definition.Properties = properties
		definition.Source, definition.CreatedAt = nil, ""
		definition.Status, definition.Version, definition.Builtin = "", 0, false
		changes := ChangeSet{Source: input.Source, Changes: []GraphChange{{Action: "revise_type", Category: "relation", Name: input.Type, ExpectedVersion: old.Version, Definition: &definition}}}
		if _, err = executeChanges(ctx, tx, owner, changes, input.RequestKey); err != nil {
			return GraphType{}, err
		}
		out, err := sqliteGraphType(ctx, tx, owner, "relation", input.Type)
		if err != nil {
			return GraphType{}, err
		}
		if err = sqliteSaveReceipt(ctx, tx, owner, input.RequestKey, hash, "type:relation:"+input.Type, out); err != nil {
			return GraphType{}, err
		}
		return out, nil
	})
}

func validPropertyLabel(label string) bool {
	return len(strings.TrimSpace(label)) > 0 && textValid(label, 128)
}

func propertyIdentifier(label string, existing map[string]AssertionPropertyDefinition) string {
	var builder strings.Builder
	separator := false
	for _, r := range norm.NFD.String(strings.ToLower(label)) {
		if unicode.Is(unicode.Mn, r) {
			continue
		}
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			if separator && builder.Len() > 0 {
				builder.WriteByte('_')
			}
			builder.WriteRune(r)
			separator = false
		} else {
			separator = true
		}
	}
	base := strings.Trim(builder.String(), "_")
	if base == "" || base[0] < 'a' || base[0] > 'z' {
		base = "property_" + base
	}
	if len(base) > 64 {
		base = strings.TrimRight(base[:64], "_")
	}
	key := base
	for suffix := 2; ; suffix++ {
		if _, exists := existing[key]; !exists {
			return key
		}
		tail := "_" + strconv.Itoa(suffix)
		key = strings.TrimRight(base[:min(len(base), 64-len(tail))], "_") + tail
	}
}

// Additive, application-owned migration. Runtime type definitions are rows,
// never SQL identifiers or DDL. Keep the v1 memory format readable by old images.
const sqliteGraphSchema = `
CREATE TABLE graph_migrations(version INTEGER PRIMARY KEY, applied_at TEXT NOT NULL);
CREATE TABLE graph_types(owner TEXT NOT NULL,category TEXT NOT NULL CHECK(category IN ('entity','relation','attribute')),
 name TEXT NOT NULL,payload TEXT NOT NULL CHECK(json_valid(payload)),PRIMARY KEY(owner,category,name)) WITHOUT ROWID;
CREATE TABLE graph_assertions(owner TEXT NOT NULL,id TEXT NOT NULL,
 kind TEXT NOT NULL CHECK(kind IN ('relation','attribute')),type_name TEXT NOT NULL,
 subject_id TEXT NOT NULL,object_id TEXT,context_id TEXT,period_label TEXT NOT NULL,status TEXT NOT NULL DEFAULT 'active' CHECK(status IN ('active','retracted')),
 version INTEGER NOT NULL CHECK(version>0),created_at TEXT NOT NULL,time_start TEXT NOT NULL,time_end TEXT NOT NULL,
 payload TEXT NOT NULL CHECK(json_valid(payload)),PRIMARY KEY(owner,id),
 FOREIGN KEY(owner,kind,type_name) REFERENCES graph_types(owner,category,name),
 FOREIGN KEY(owner,subject_id) REFERENCES entities(owner,id),
 FOREIGN KEY(owner,object_id) REFERENCES entities(owner,id),
 FOREIGN KEY(owner,context_id) REFERENCES entities(owner,id)) WITHOUT ROWID;
CREATE INDEX graph_created ON graph_assertions(owner,created_at,id);
CREATE INDEX graph_subject ON graph_assertions(owner,subject_id,created_at,id);
CREATE INDEX graph_object ON graph_assertions(owner,object_id,created_at,id);
CREATE INDEX graph_context ON graph_assertions(owner,context_id,created_at,id);
CREATE INDEX graph_type ON graph_assertions(owner,kind,type_name,created_at,id);
CREATE TABLE graph_revisions(owner TEXT NOT NULL,assertion_id TEXT NOT NULL,version INTEGER NOT NULL,
 payload TEXT NOT NULL CHECK(json_valid(payload)),PRIMARY KEY(owner,assertion_id,version),
 FOREIGN KEY(owner,assertion_id) REFERENCES graph_assertions(owner,id) ON DELETE CASCADE) WITHOUT ROWID;
CREATE TABLE graph_audit(sequence INTEGER PRIMARY KEY,owner TEXT NOT NULL,action TEXT NOT NULL,
 target_id TEXT NOT NULL,version INTEGER NOT NULL,request_key TEXT NOT NULL,created_at TEXT NOT NULL);
CREATE INDEX graph_audit_owner ON graph_audit(owner,sequence);
-- Old images also attempt to delete orphan entities when purging a memory.
-- Retain identities still referenced by independent structured assertions.
CREATE TRIGGER graph_keep_entities BEFORE DELETE ON entities
 WHEN EXISTS(SELECT 1 FROM graph_assertions g WHERE g.owner=old.owner
 AND (g.subject_id=old.id OR g.object_id=old.id OR g.context_id=old.id))
 BEGIN SELECT RAISE(IGNORE); END;
INSERT INTO graph_migrations VALUES(1,strftime('%Y-%m-%dT%H:%M:%fZ','now'));
`

func sqliteGraphType(ctx context.Context, tx *sql.Tx, owner, category, name string) (GraphType, error) {
	if category == "entity" && builtinEntityKind(name) {
		return GraphType{Category: category, Name: name, Description: "Built-in entity kind", Builtin: true, Status: "active", Version: 1}, nil
	}
	var payload, status string
	var version int64
	err := tx.QueryRowContext(ctx, "SELECT payload,status,version FROM graph_types WHERE owner=? AND category=? AND name=?", owner, category, name).Scan(&payload, &status, &version)
	if errors.Is(err, sql.ErrNoRows) {
		return GraphType{}, Fail("UNKNOWN_TYPE", "Inspect get_schema and explicitly define this type before using it.")
	}
	var d GraphType
	if err == nil {
		err = decodeGraphJSON([]byte(payload), &d)
		d.Status, d.Version = status, version
	}
	if err == nil {
		trackRead(ctx, "type", category+":"+name, d)
	}
	return d, err
}

func graphAudit(ctx context.Context, tx *sql.Tx, owner, action, target, key string, version int64) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO graph_audit(owner,action,target_id,version,request_key,created_at) VALUES(?,?,?,?,?,?)", owner, action, target, version, key, time.Now().UTC().Format(time.RFC3339Nano))
	return err
}

func (s *SQLite) GraphSchema(ctx context.Context, owner string, q SchemaQuery) (SchemaPage, error) {
	q.Query = strings.TrimSpace(q.Query)
	term := strings.ToLower(q.Query)
	if q.Limit == 0 {
		q.Limit = 20
	}
	if q.Limit < 1 || q.Limit > 50 || len(q.Cursor) > 2048 || (q.Category != "" && !oneOf(q.Category, "entity", "relation", "attribute")) || (q.Name != "" && !validGraphName(q.Name)) || (q.Query != "" && !textValid(q.Query, 128)) {
		return SchemaPage{}, Fail("INVALID_QUERY", "Invalid schema filters or pagination.")
	}
	raw := q.Cursor
	q.Cursor = ""
	filter := Hash(struct {
		Owner string
		Query SchemaQuery
	}{owner, q})
	after := cursor{}
	if raw != "" {
		b, err := base64.RawURLEncoding.DecodeString(raw)
		if err != nil || json.Unmarshal(b, &after) != nil || after.Filter != filter || after.Sort == "" {
			return SchemaPage{}, Fail("INVALID_CURSOR", "Cursor does not match this schema query/account.")
		}
	}
	return sqliteTransaction(s, ctx, false, func(ctx context.Context, tx *sql.Tx) (SchemaPage, error) {
		// The catalogue is capped at 1000 small definitions; SQL still pages it.
		query := "WITH types(category,name,payload,version,status) AS (SELECT category,name,payload,version,status FROM graph_types WHERE owner=?"
		if !q.IncludeRetired {
			query += " AND status='active'"
		}
		args := []any{owner}
		for _, d := range builtinTypes() {
			query += " UNION ALL SELECT ?,?,?,1,'active'"
			args = append(args, d.Category, d.Name, JSON(d))
		}
		query += ") SELECT category,name,payload,version,status FROM types WHERE (category||':'||name)>?"
		args = append(args, after.Sort)
		if q.Category != "" {
			query += " AND category=?"
			args = append(args, q.Category)
		}
		if q.Name != "" {
			query += " AND name=?"
			args = append(args, q.Name)
		}
		query += " ORDER BY category,name"
		if q.Query == "" {
			query += " LIMIT ?"
			args = append(args, q.Limit+1)
		}
		rows, err := tx.QueryContext(ctx, query, args...)
		if err != nil {
			return SchemaPage{}, err
		}
		defer rows.Close()
		page := SchemaPage{Version: GraphStorageSchemaVersion, Items: []GraphType{}}
		last, used := "", 0
		for rows.Next() {
			var category, name, payload, status string
			var version int64
			if err = rows.Scan(&category, &name, &payload, &version, &status); err != nil {
				return SchemaPage{}, err
			}
			var d GraphType
			if err = decodeGraphJSON([]byte(payload), &d); err != nil {
				return SchemaPage{}, err
			}
			// The bounded catalogue has at most 1000 definitions. Match in Go so
			// Unicode case folding works without SQLite ICU or searching sources.
			if term != "" && !strings.Contains(strings.ToLower(name), term) && !strings.Contains(strings.ToLower(d.Description), term) {
				continue
			}
			if len(page.Items) >= q.Limit || (len(page.Items) > 0 && used+len(payload) > 48000) {
				page.NextCursor = makeCursor(filter, last, "")
				break
			}
			d.Version, d.Status = version, status
			page.Items = append(page.Items, d)
			last = category + ":" + name
			used += len(payload)
		}
		return page, rows.Err()
	})
}

func validateAssertionEntities(ctx context.Context, tx *sql.Tx, owner string, a Assertion) error {
	return validateAssertionReferences(ctx, tx, owner, a, true)
}

func validateAssertionReferences(ctx context.Context, tx *sql.Tx, owner string, a Assertion, active bool) error {
	if active && a.Kind == "attribute" && personIdentityAttribute(a.Type) {
		return Fail("IDENTITY_FIELD", "Person names belong to identity fields given_names/family_name and aliases; update the entity instead.")
	}
	typeLookup, entityLookup := sqliteGraphType, sqliteEntity
	if active {
		typeLookup, entityLookup = activeGraphType, activeEntity
	}
	d, err := typeLookup(ctx, tx, owner, a.Kind, a.Type)
	if err != nil {
		return err
	}
	if err = validateAssertionProperties(a.Properties, d.Properties); err != nil {
		return err
	}
	subject, err := entityLookup(ctx, tx, owner, a.SubjectID)
	if err != nil {
		return err
	}
	if !slices.Contains(d.SubjectKinds, subject.Kind) {
		return Fail("TYPE_MISMATCH", "Subject kind does not match this type.")
	}
	if a.Kind == "relation" {
		object, err := entityLookup(ctx, tx, owner, a.ObjectID)
		if err != nil {
			return err
		}
		if !slices.Contains(d.ObjectKinds, object.Kind) {
			return Fail("TYPE_MISMATCH", "Object kind does not match this relation type.")
		}
	} else if err = validateGraphAttributeValue(a.Value, d); err != nil {
		return err
	}
	if a.Kind == "attribute" && a.Type == civilRecordTranscriptionType {
		var duplicate bool
		err = tx.QueryRowContext(ctx, `SELECT EXISTS(
			SELECT 1 FROM graph_assertions WHERE owner=? AND subject_id=? AND kind='attribute'
			AND type_name=? AND id<>?
		)`, owner, a.SubjectID, a.Type, a.ID).Scan(&duplicate)
		if err != nil {
			return err
		}
		if duplicate {
			return Fail("DUPLICATE_TRANSCRIPTION", "An act can have one transcription. Correct the existing attribute instead.")
		}
	}
	if a.ContextID != "" {
		if _, err = entityLookup(ctx, tx, owner, a.ContextID); err != nil {
			return err
		}
	}
	return nil
}

func decodeAssertion(payload string) (Assertion, error) {
	var a Assertion
	err := decodeGraphJSON([]byte(payload), &a)
	return a, err
}
func sqliteAssertion(ctx context.Context, tx *sql.Tx, owner, id string) (Assertion, error) {
	var payload string
	err := tx.QueryRowContext(ctx, "SELECT payload FROM graph_assertions WHERE owner=? AND id=?", owner, id).Scan(&payload)
	if errors.Is(err, sql.ErrNoRows) {
		return Assertion{}, Missing()
	}
	if err != nil {
		return Assertion{}, err
	}
	r, err := decodeAssertion(payload)
	if err == nil {
		trackRead(ctx, "assertion", id, r)
	}
	return r, err
}

func (s *SQLite) RememberAssertion(ctx context.Context, owner string, w AssertionWrite) (Assertion, error) {
	a, err := prepareAssertion(w, time.Now())
	if err != nil {
		return Assertion{}, err
	}
	hash := Hash(struct {
		Operation string
		Input     AssertionWrite
	}{"remember_graph_assertion", w})
	return sqliteTransaction(s, ctx, true, func(ctx context.Context, tx *sql.Tx) (Assertion, error) {
		cached, err := sqliteReceipt(ctx, tx, owner, w.RequestKey, hash)
		if err != nil {
			return Assertion{}, err
		}
		if cached != "" {
			return decodeAssertion(cached)
		}
		if err = validateAssertionEntities(ctx, tx, owner, a); err != nil {
			return Assertion{}, err
		}
		if err = insertAssertion(ctx, tx, owner, a); err != nil {
			return Assertion{}, err
		}
		if err = graphAudit(ctx, tx, owner, "create_assertion", a.ID, w.RequestKey, a.Version); err != nil {
			return Assertion{}, err
		}
		if err = sqliteSaveReceipt(ctx, tx, owner, w.RequestKey, hash, a.ID, a); err != nil {
			return Assertion{}, err
		}
		return a, nil
	})
}

func sqliteSearchGraph(ctx context.Context, tx *sql.Tx, owner string, q GraphQuery) (GraphPage, error) {
	return sqliteSearchGraphBudget(ctx, tx, owner, q, 48000)
}

func sqliteSearchGraphBudget(ctx context.Context, tx *sql.Tx, owner string, q GraphQuery, budget int) (GraphPage, error) {
	return sqliteSearchGraphViewBudget(ctx, tx, owner, q, budget, nil)
}

func graphViewHash(owner string, q GraphQuery, view *ExplorationFilters) string {
	if view != nil {
		return Hash(struct {
			Owner string
			Query GraphQuery
			View  *ExplorationFilters
		}{owner, q, view})
	}
	return Hash(struct {
		Owner string
		Query GraphQuery
	}{owner, q})
}

func sqliteSearchGraphViewBudget(ctx context.Context, tx *sql.Tx, owner string, q GraphQuery, budget int, view *ExplorationFilters) (GraphPage, error) {
	if q.Limit == 0 {
		q.Limit = 20
	}
	if q.Limit < 1 || q.Limit > 50 || len(q.Cursor) > 2048 || (q.Kind != "" && !oneOf(q.Kind, "relation", "attribute")) || (q.Type != "" && !validGraphName(q.Type)) || (q.PeriodLabel != "" && !textValid(q.PeriodLabel, 128)) {
		return GraphPage{}, Fail("INVALID_QUERY", "Invalid graph filters or pagination.")
	}
	for _, id := range []string{q.EntityID, q.SubjectID, q.ObjectID, q.ContextID} {
		if id != "" && !ValidID(id) {
			return GraphPage{}, Fail("INVALID_QUERY", "Use verified entity UUIDs.")
		}
	}
	start, end := "", ""
	if q.At != "" {
		var err error
		start, end, _, err = Period(q.At)
		if err != nil {
			return GraphPage{}, err
		}
	}
	raw := q.Cursor
	q.Cursor = ""
	filter := graphViewHash(owner, q, view)
	after, err := sqliteCursor(raw, filter)
	if err != nil {
		return GraphPage{}, err
	}
	conditions := "owner=?"
	args := []any{owner}
	if view != nil {
		clauses, values, err := explorationConditions(ctx, tx, owner, q.EntityID, view)
		if err != nil {
			return GraphPage{}, err
		}
		appendPropertyConditions(&conditions, &args, clauses, values)
	}
	if len(q.Properties) > 0 {
		definitions, err := propertySearchTypes(ctx, tx, owner, q.Kind, q.Type)
		if err != nil {
			return GraphPage{}, err
		}
		clauses, values, err := propertyConditions("payload", q.Properties, definitions)
		if err != nil {
			return GraphPage{}, err
		}
		appendPropertyConditions(&conditions, &args, clauses, values)
	}
	for _, f := range []struct{ column, value string }{{"subject_id", q.SubjectID}, {"object_id", q.ObjectID}, {"context_id", q.ContextID}, {"period_label", q.PeriodLabel}, {"kind", q.Kind}, {"type_name", q.Type}} {
		if f.value != "" {
			conditions += " AND " + f.column + "=?"
			args = append(args, f.value)
		}
	}
	if q.At != "" {
		conditions += " AND (time_start='' OR time_start<?) AND (time_end='' OR time_end>?)"
		args = append(args, end, start)
	}
	if after.Sort != "" {
		conditions += " AND (created_at,id)>(?,?)"
		args = append(args, after.Sort, after.ID)
	}
	// Page small metadata first. For an entity in any role, page each indexed
	// endpoint independently, then merge at most 3*(limit+1) candidates.
	matching := "SELECT id,created_at FROM graph_assertions WHERE " + conditions + " ORDER BY created_at,id LIMIT ?"
	if q.EntityID != "" {
		branches, branchArgs := []string{}, []any{}
		for _, endpoint := range []struct{ column, index string }{{"subject_id", "graph_subject"}, {"object_id", "graph_object"}, {"context_id", "graph_context"}} {
			branches = append(branches, "SELECT * FROM (SELECT id,created_at FROM graph_assertions INDEXED BY "+endpoint.index+" WHERE "+conditions+" AND "+endpoint.column+"=? ORDER BY created_at,id LIMIT ?)")
			branchArgs = append(branchArgs, args...)
			branchArgs = append(branchArgs, q.EntityID, q.Limit+1)
		}
		matching = "SELECT id,created_at FROM (" + strings.Join(branches, " UNION ") + ") ORDER BY created_at,id LIMIT ?"
		args = branchArgs
	}
	args = append(args, q.Limit+1, owner)
	query := "WITH matching AS MATERIALIZED (" + matching + ") SELECT g.payload,p.created_at,p.id FROM matching p JOIN graph_assertions g ON g.owner=? AND g.id=p.id ORDER BY p.created_at,p.id"
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return GraphPage{}, err
	}
	defer rows.Close()
	page := GraphPage{Items: []Assertion{}}
	used := 0
	lastSort, lastID := "", ""
	for rows.Next() {
		var payload, order, id string
		if err = rows.Scan(&payload, &order, &id); err != nil {
			return GraphPage{}, err
		}
		if len(page.Items) >= q.Limit || (len(page.Items) > 0 && used+len(payload) > budget) {
			page.NextCursor = makeCursor(filter, lastSort, lastID)
			break
		}
		a, err := decodeAssertion(payload)
		if err != nil {
			return GraphPage{}, err
		}
		page.Items = append(page.Items, a)
		used += len(payload)
		lastSort, lastID = order, id
	}
	return page, rows.Err()
}
func (s *SQLite) GetAssertion(ctx context.Context, owner, id string) (AssertionDetail, error) {
	if !ValidID(id) {
		return AssertionDetail{}, Missing()
	}
	return sqliteTransaction(s, ctx, false, func(ctx context.Context, tx *sql.Tx) (AssertionDetail, error) {
		a, err := sqliteAssertion(ctx, tx, owner, id)
		if err != nil {
			return AssertionDetail{}, err
		}
		d := AssertionDetail{Assertion: a, History: []Assertion{}}
		rows, err := tx.QueryContext(ctx, "SELECT payload FROM graph_revisions WHERE owner=? AND assertion_id=? ORDER BY version DESC LIMIT 2", owner, id)
		if err != nil {
			return AssertionDetail{}, err
		}
		defer rows.Close()
		for rows.Next() {
			var payload string
			if err = rows.Scan(&payload); err != nil {
				return AssertionDetail{}, err
			}
			old, err := decodeAssertion(payload)
			if err != nil {
				return AssertionDetail{}, err
			}
			d.History = append(d.History, old)
		}
		return d, rows.Err()
	})
}

// ReviseAssertionWithPropertyChanges atomically merges the web editor's explicit
// property changes with stored values. Null deletes a named property; omitted
// names retain their original precision. The standard replacement API is unchanged.
func (s *SQLite) ReviseAssertionWithPropertyChanges(ctx context.Context, owner string, w AssertionRevision, changes map[string]any) (Assertion, error) {
	w.Replacement.Properties = nil
	return s.reviseAssertion(ctx, owner, w, true, changes)
}

func (s *SQLite) reviseAssertion(ctx context.Context, owner string, w AssertionRevision, keepProperties bool, changes map[string]any) (Assertion, error) {
	if !ValidID(w.ID) || !ValidID(w.RequestKey) || w.Replacement.RequestKey != w.RequestKey || w.ExpectedVersion < 1 {
		return Assertion{}, Fail("INVALID_INPUT", "Use verified ID, expected version and matching stable request keys.")
	}
	a, err := prepareAssertion(w.Replacement, time.Now())
	if err != nil {
		return Assertion{}, err
	}
	operation := "revise_graph_assertion"
	if keepProperties {
		operation = "revise_graph_assertion_keep_properties"
	}
	hash := Hash(struct {
		Operation string
		Input     AssertionRevision
	}{operation, w})
	if len(changes) > 0 {
		hash = Hash(struct {
			Operation       string
			Input           AssertionRevision
			PropertyChanges map[string]any
		}{operation, w, changes})
	}
	return sqliteTransaction(s, ctx, true, func(ctx context.Context, tx *sql.Tx) (Assertion, error) {
		cached, err := sqliteReceipt(ctx, tx, owner, w.RequestKey, hash)
		if err != nil {
			return Assertion{}, err
		}
		if cached != "" {
			return decodeAssertion(cached)
		}
		old, err := sqliteAssertion(ctx, tx, owner, w.ID)
		if err != nil {
			return Assertion{}, err
		}
		if old.Version != w.ExpectedVersion {
			return Assertion{}, Conflict()
		}
		if keepProperties {
			a.Properties = old.Properties
			if len(changes) > 0 {
				merged, err := patchAssertionProperties(json.RawMessage(JSON(old.Properties)), json.RawMessage(JSON(changes)))
				if err != nil {
					return Assertion{}, err
				}
				a.Properties = nil
				if err = decodeGraphJSON(merged, &a.Properties); err != nil {
					return Assertion{}, err
				}
			}
		}
		a.ID, a.CreatedAt, a.Version = old.ID, old.CreatedAt, old.Version
		if err = validateAssertionReferences(ctx, tx, owner, a, true); err != nil {
			return Assertion{}, err
		}
		// The replacement source supports the correction, not the initial fact.
		// writeAssertion preserves it separately as change_source.
		a.Source = old.Source
		batch := adminBatch{ctx: ctx, tx: tx, owner: owner, source: w.Replacement.Source, key: w.RequestKey, seen: map[string]bool{}}
		if err = batch.writeAssertion(old, a, true); err != nil {
			return Assertion{}, err
		}
		a, err = sqliteAssertion(ctx, tx, owner, a.ID)
		if err != nil {
			return Assertion{}, err
		}
		if err = sqliteSaveReceipt(ctx, tx, owner, w.RequestKey, hash, a.ID, a); err != nil {
			return Assertion{}, err
		}
		return a, nil
	})
}

func graphSnapshotName(path string) string {
	return path + ".before-graph-v1-" + time.Now().UTC().Format("20060102T150405Z") + "-" + UUID() + ".sqlite"
}
