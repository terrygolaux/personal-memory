package memory

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Sort dependencies before their users. Revisions are separate entries so an
// object with a long history can still be exported/imported with bounded RAM.
const exportSQL = `WITH objects(category,id,version,payload,sort_key) AS (
 SELECT 'type',category||':'||name,version,json_set(payload,'$.version',version,'$.status',status),
 '01:'||CASE WHEN category='entity' THEN '1' ELSE '2' END||':'||category||':'||name FROM graph_types WHERE owner=?
 UNION ALL SELECT 'entity',id,version,json_object('id',id,'kind',kind,'name',name,'role','subject','version',version,'status',CASE WHEN merged_into='' THEN 'active' ELSE 'merged' END,
 'given_names',json(given_names),'family_name',family_name,'aliases',json(aliases),'merged_into',merged_into,'source',json(source)),'02:'||id FROM entities WHERE owner=?
 UNION ALL SELECT 'memory',id,version,payload,'03:'||id FROM memories WHERE owner=?
 UNION ALL SELECT 'assertion',id,version,payload,'04:'||id FROM graph_assertions WHERE owner=?
 UNION ALL SELECT category||'_history',id,version,payload,'05:'||category||':'||id||':'||printf('%020d',version) FROM admin_revisions WHERE owner=?
 UNION ALL SELECT 'memory_history',memory_id,version,payload,'06:'||memory_id||':'||printf('%020d',version) FROM revisions WHERE owner=?
 UNION ALL SELECT 'assertion_history',assertion_id,version,payload,'07:'||assertion_id||':'||printf('%020d',version) FROM graph_revisions WHERE owner=?
 UNION ALL SELECT 'tombstone',category||':'||id,0,json_object('category',category,'id',id),'08:'||category||':'||id FROM graph_tombstones WHERE owner=?
) SELECT category,id,version,payload,sort_key FROM objects WHERE sort_key>? ORDER BY sort_key LIMIT ?`

func (s *SQLite) ExportGraph(ctx context.Context, owner string, q GraphExportQuery) (GraphExport, error) {
	if q.Limit == 0 {
		q.Limit = 20
	}
	if q.Limit < 1 || q.Limit > 50 || len(q.Cursor) > 2048 {
		return GraphExport{}, Fail("INVALID_QUERY", "Use limit 1–50 and the unchanged cursor.")
	}
	if q.Cursor != "" || q.SessionID != "" {
		return s.snapshotPage(ctx, owner, q)
	}
	if q.RequestKey == "" {
		q.RequestKey = UUID()
	}
	return s.beginSnapshot(ctx, owner, ExportStart{RequestKey: q.RequestKey}, q.Limit)
}

func decodeTransfer[T any](payload any) (T, error) {
	var out T
	b, err := json.Marshal(payload)
	if err != nil {
		return out, Fail("INVALID_IMPORT", "Payload is not JSON.")
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	d.UseNumber()
	if err = d.Decode(&out); err != nil {
		return out, Fail("INVALID_IMPORT", "Payload fields do not match this format-v1 object category.")
	}
	return out, nil
}

func transferTimes(created, updated string) bool {
	_, a := time.Parse(time.RFC3339Nano, created)
	_, b := time.Parse(time.RFC3339Nano, updated)
	return a == nil && b == nil
}

func (a *adminBatch) importObject(entry *GraphTransferEntry) error {
	if entry == nil || entry.FormatVersion != 1 || entry.ID == "" || len(JSON(entry)) > 23000 {
		return Fail("INVALID_IMPORT", "Supply one bounded format-v1 export entry.")
	}
	category := strings.TrimSuffix(entry.Category, "_history")
	history := category != entry.Category
	if !oneOf(category, "entity", "type", "memory", "assertion", "tombstone") || category == "tombstone" && history {
		return Fail("INVALID_IMPORT", "Unknown transfer category.")
	}
	if category != "tombstone" && entry.Version < 1 {
		return Fail("INVALID_IMPORT", "Versions must be positive.")
	}
	if category != "type" && category != "tombstone" && !ValidID(entry.ID) {
		return Fail("INVALID_IMPORT", "A valid object UUID is required.")
	}
	if category == "memory" || category == "assertion" || category == "type" {
		payload, err := decodeTransfer[map[string]json.RawMessage](entry.Payload)
		if err != nil || payload == nil {
			return Fail("INVALID_IMPORT", "Supply an object payload.")
		}
		if category != "type" {
			key := category + ":" + entry.ID
			if a.ignoredLegacy[key] {
				return nil
			}
			switch string(payload["status"]) {
			case `"retracted"`:
				if !history {
					if a.ignoredLegacy == nil {
						a.ignoredLegacy = map[string]bool{}
					}
					a.ignoredLegacy[key] = true
				}
				return nil
			case "", `"active"`:
				delete(payload, "status")
			default:
				return Fail("INVALID_IMPORT", "Unknown legacy fact state.")
			}
		}
		if err = normalizeLegacyPossession(payload); err != nil {
			return err
		}
		normalized := *entry
		normalized.Payload = payload
		entry = &normalized
	}
	if err := a.notPurged(category, entry.ID); err != nil {
		return err
	}
	if history || category == "memory" || category == "assertion" {
		if err := a.notPurged(category+"_history", fmt.Sprintf("%s:%d", entry.ID, entry.Version)); err != nil {
			return err
		}
	}
	if history {
		var version int64
		var err error
		switch category {
		case "entity":
			var e Entity
			e, err = sqliteEntity(a.ctx, a.tx, a.owner, entry.ID)
			version = e.Version
		case "type":
			parts := strings.SplitN(entry.ID, ":", 2)
			if len(parts) != 2 {
				return Fail("INVALID_IMPORT", "Type ID is category:name.")
			}
			var d GraphType
			d, err = sqliteGraphType(a.ctx, a.tx, a.owner, parts[0], parts[1])
			version = d.Version
		case "memory":
			var r Record
			r, err = sqliteRecord(a.ctx, a.tx, a.owner, entry.ID)
			version = r.Version
		case "assertion":
			var r Assertion
			r, err = sqliteAssertion(a.ctx, a.tx, a.owner, entry.ID)
			version = r.Version
		}
		if err != nil {
			return Fail("IMPORT_DEPENDENCY", "Import the current object before its history.")
		}
		if entry.Version >= version {
			return Fail("INVALID_IMPORT", "A historical version must precede the current version.")
		}
	}
	var err error
	switch category {
	case "entity":
		err = a.importEntity(*entry, history)
	case "type":
		err = a.importType(*entry, history)
	case "memory":
		err = a.importMemory(*entry, history)
	case "assertion":
		err = a.importAssertion(*entry, history)
	case "tombstone":
		err = a.importTombstone(*entry)
	}
	if err != nil {
		return err
	}
	if err = a.mark(category, entry.ID); err != nil {
		return err
	}
	return a.audit("import_"+entry.Category, entry.ID, entry.Version)
}

func (a *adminBatch) importEntity(entry GraphTransferEntry, history bool) error {
	e, err := decodeTransfer[Entity](entry.Payload)
	if err != nil {
		return err
	}
	if e.ID != entry.ID || e.Version != entry.Version || !textValid(e.Name, 160) || !oneOf(e.Status, "active", "merged", "archived") || e.MergedInto != "" && (!ValidID(e.MergedInto) || e.MergedInto == e.ID || !oneOf(e.Status, "merged", "archived")) {
		return Fail("INVALID_IMPORT", "Invalid entity identity, version or lifecycle metadata.")
	}
	if e.Status == "merged" && e.MergedInto == "" {
		return Fail("INVALID_IMPORT", "A merged identity requires a target.")
	}
	if !history && e.Status == "archived" && e.MergedInto == "" {
		return Fail("LEGACY_ARCHIVE", "Restore this identity in the source before exporting it; archival cannot be imported as current state.")
	}
	if e.Source != nil {
		if err = ValidateSource(*e.Source); err != nil {
			return err
		}
	}
	if _, err = sqliteGraphType(a.ctx, a.tx, a.owner, "entity", e.Kind); err != nil {
		return Fail("IMPORT_DEPENDENCY", "Import the entity kind before its instances.")
	}
	aliases, err := adminAliases(&e.Aliases)
	if err != nil {
		return err
	}
	e.Aliases = aliases
	if history {
		return a.importHistory("entity", entry.ID, entry.Version, e)
	}
	if e.MergedInto != "" {
		if _, err = sqliteEntity(a.ctx, a.tx, a.owner, e.MergedInto); err != nil {
			return Fail("IMPORT_DEPENDENCY", "Import the merge target before the merged source identity.")
		}
	}
	if err = normalizeEntityNames(&e, true); err != nil {
		return err
	}
	err = insertEntity(a.ctx, a.tx, a.owner, e, e.Source, true)
	if err != nil {
		return importSQLError(err)
	}
	return saveEntityAliases(a.ctx, a.tx, a.owner, e.ID, e.Aliases)
}

func (a *adminBatch) importType(entry GraphTransferEntry, history bool) error {
	d, err := decodeTransfer[GraphType](entry.Payload)
	if err != nil {
		return err
	}
	if d.Category+":"+d.Name != entry.ID || d.Version != entry.Version || !oneOf(d.Status, "active", "retired") || d.Source == nil || d.Builtin || d.Category == "entity" && builtinEntityKind(d.Name) {
		return Fail("INVALID_IMPORT", "Invalid custom type identity or metadata.")
	}
	original := d
	original.Source = nil
	original.CreatedAt = ""
	original.Status = ""
	original.Version = 0
	if err = validateType(TypeWrite{RequestKey: UUID(), Definition: original, Source: *d.Source}); err != nil {
		return err
	}
	if _, err = time.Parse(time.RFC3339Nano, d.CreatedAt); err != nil {
		return Fail("INVALID_IMPORT", "Type creation time is invalid.")
	}
	for _, kinds := range [][]string{d.SubjectKinds, d.ObjectKinds} {
		for _, kind := range kinds {
			if _, err = sqliteGraphType(a.ctx, a.tx, a.owner, "entity", kind); err != nil {
				return Fail("IMPORT_DEPENDENCY", "Import endpoint kinds before their dependent definitions.")
			}
		}
	}
	if history {
		return a.importHistory("type", entry.ID, entry.Version, d)
	}
	var count int
	if err = a.tx.QueryRowContext(a.ctx, "SELECT count(*) FROM graph_types WHERE owner=?", a.owner).Scan(&count); err != nil {
		return err
	}
	if count >= 1000 {
		return Fail("TYPE_LIMIT", "At most 1000 custom types are allowed.")
	}
	_, err = a.tx.ExecContext(a.ctx, "INSERT INTO graph_types(owner,category,name,version,status,payload) VALUES(?,?,?,?,?,?)", a.owner, d.Category, d.Name, d.Version, d.Status, JSON(d))
	return importSQLError(err)
}

func (a *adminBatch) importMemory(entry GraphTransferEntry, history bool) error {
	r, err := decodeTransfer[Record](entry.Payload)
	if err != nil {
		return err
	}
	if r.ID != entry.ID || r.Version != entry.Version || !transferTimes(r.CreatedAt, r.UpdatedAt) {
		return Fail("INVALID_IMPORT", "Invalid memory metadata.")
	}
	validated, err := prepare(r.Kind, Write{RequestKey: UUID(), Text: r.Text, OccurredAt: r.OccurredAt, ValidFrom: r.ValidFrom, ValidTo: r.ValidTo, Source: r.Source, Entities: r.Entities, Tags: r.Tags}, time.Now(), validGraphName)
	if err != nil {
		return err
	}
	if validated.TimeStart != r.TimeStart || validated.TimeEnd != r.TimeEnd || validated.Precision != r.Precision {
		return Fail("INVALID_IMPORT", "Memory time bounds differ from their source dates.")
	}
	r.Tags = validated.Tags
	for _, e := range r.Entities {
		if !ValidID(e.ID) {
			return Fail("INVALID_IMPORT", "Memory entity IDs are required.")
		}
		if _, err = sqliteEntity(a.ctx, a.tx, a.owner, e.ID); err != nil {
			return Fail("IMPORT_DEPENDENCY", "Import linked identities before their memories.")
		}
		if _, err = sqliteGraphType(a.ctx, a.tx, a.owner, "entity", e.Kind); err != nil {
			return Fail("IMPORT_DEPENDENCY", "Import historical kinds before their memory snapshots.")
		}
	}
	if history {
		return a.importHistory("memory", entry.ID, entry.Version, r)
	}
	for i := range r.Entities {
		r.Entities[i].GivenNames, r.Entities[i].FamilyName = nil, ""
	}
	return importSQLError(insertMemory(a.ctx, a.tx, a.owner, r))
}

func (a *adminBatch) importAssertion(entry GraphTransferEntry, history bool) error {
	r, err := decodeTransfer[Assertion](entry.Payload)
	if err != nil {
		return err
	}
	if r.ID != entry.ID || r.Version != entry.Version || !transferTimes(r.CreatedAt, r.UpdatedAt) {
		return Fail("INVALID_IMPORT", "Invalid assertion metadata.")
	}
	validated, err := prepareAssertion(AssertionWrite{RequestKey: UUID(), Kind: r.Kind, Type: r.Type, SubjectID: r.SubjectID, ObjectID: r.ObjectID, ContextID: r.ContextID, Value: r.Value, Properties: r.Properties, PeriodLabel: r.PeriodLabel, ValidFrom: r.ValidFrom, ValidTo: r.ValidTo, Source: r.Source}, time.Now())
	if err != nil {
		return err
	}
	if validated.TimeStart != r.TimeStart || validated.TimeEnd != r.TimeEnd {
		return Fail("INVALID_IMPORT", "Assertion time bounds differ from their source dates.")
	}
	if _, err = sqliteGraphType(a.ctx, a.tx, a.owner, r.Kind, r.Type); err != nil {
		return Fail("IMPORT_DEPENDENCY", "Import assertion definitions before their uses.")
	}
	for _, id := range []string{r.SubjectID, r.ObjectID, r.ContextID} {
		if id != "" {
			if _, err = sqliteEntity(a.ctx, a.tx, a.owner, id); err != nil {
				return Fail("IMPORT_DEPENDENCY", "Import assertion endpoints before their uses.")
			}
		}
	}
	if history {
		return a.importHistory("assertion", entry.ID, entry.Version, r)
	}
	return importSQLError(insertAssertion(a.ctx, a.tx, a.owner, r))
}

func (a *adminBatch) importHistory(category, id string, version int64, payload any) error {
	var err error
	switch category {
	case "entity", "type":
		err = a.saveHistory(category, id, version, payload)
	case "memory":
		_, err = a.tx.ExecContext(a.ctx, "INSERT INTO revisions(owner,memory_id,version,payload) VALUES(?,?,?,?)", a.owner, id, version, JSON(payload))
	case "assertion":
		_, err = a.tx.ExecContext(a.ctx, "INSERT INTO graph_revisions(owner,assertion_id,version,payload) VALUES(?,?,?,?)", a.owner, id, version, JSON(payload))
	}
	return importSQLError(err)
}

func (a *adminBatch) importTombstone(entry GraphTransferEntry) error {
	t, err := decodeTransfer[struct {
		Category string `json:"category"`
		ID       string `json:"id"`
	}](entry.Payload)
	if err != nil {
		return err
	}
	if entry.Version != 0 || t.Category+":"+t.ID != entry.ID || !oneOf(t.Category, "entity", "type", "assertion", "memory", "entity_history", "type_history", "assertion_history", "memory_history") {
		return Fail("INVALID_IMPORT", "Invalid tombstone.")
	}
	if strings.HasSuffix(t.Category, "_history") {
		return a.importHistoryTombstone(t.Category, t.ID)
	}
	var count int
	if t.Category == "type" {
		parts := strings.SplitN(t.ID, ":", 2)
		if len(parts) != 2 {
			return Fail("INVALID_IMPORT", "Invalid type tombstone.")
		}
		if !oneOf(parts[0], "entity", "relation", "attribute") || !validGraphName(parts[1]) || parts[0] == "entity" && builtinEntityKind(parts[1]) {
			return Fail("INVALID_IMPORT", "Invalid custom type tombstone.")
		}
		err = a.tx.QueryRowContext(a.ctx, "SELECT count(*) FROM graph_types WHERE owner=? AND category=? AND name=?", a.owner, parts[0], parts[1]).Scan(&count)
	} else {
		if !ValidID(t.ID) {
			return Fail("INVALID_IMPORT", "Invalid tombstone UUID.")
		}
		table := map[string]string{"entity": "entities", "memory": "memories", "assertion": "graph_assertions"}[t.Category]
		err = a.tx.QueryRowContext(a.ctx, fmt.Sprintf("SELECT count(*) FROM %s WHERE owner=? AND id=?", table), a.owner, t.ID).Scan(&count)
	}
	if err != nil {
		return err
	}
	if count != 0 {
		return Fail("IMPORT_CONFLICT", "A tombstone cannot coexist with a current object.")
	}
	_, err = a.tx.ExecContext(a.ctx, "INSERT INTO graph_tombstones(owner,category,id) VALUES(?,?,?)", a.owner, t.Category, t.ID)
	return importSQLError(err)
}

func importSQLError(err error) error {
	if err == nil {
		return nil
	}
	// Constraint details can contain private data and never leave the store.
	if strings.Contains(err.Error(), "UNIQUE constraint") || strings.Contains(err.Error(), "PRIMARY KEY") {
		return Fail("IMPORT_CONFLICT", "An object or history version already exists. Imports never overwrite existing data.")
	}
	return err
}

func (a *adminBatch) importHistoryTombstone(category, id string) error {
	cut := strings.LastIndex(id, ":")
	if cut < 0 {
		return Fail("INVALID_IMPORT", "History tombstone needs object_id:version.")
	}
	object, rawVersion := id[:cut], id[cut+1:]
	version, err := strconv.ParseInt(rawVersion, 10, 64)
	if err != nil || version < 1 || rawVersion != strconv.FormatInt(version, 10) {
		return Fail("INVALID_IMPORT", "Invalid history tombstone version.")
	}
	base := strings.TrimSuffix(category, "_history")
	table, idColumn := "admin_revisions", "id"
	if base == "memory" {
		table, idColumn = "revisions", "memory_id"
	} else if base == "assertion" {
		table, idColumn = "graph_revisions", "assertion_id"
	}
	if base == "type" {
		parts := strings.SplitN(object, ":", 2)
		if len(parts) != 2 || !oneOf(parts[0], "entity", "relation", "attribute") || !validGraphName(parts[1]) {
			return Fail("INVALID_IMPORT", "Invalid type-history tombstone.")
		}
	} else if !ValidID(object) {
		return Fail("INVALID_IMPORT", "Invalid history tombstone UUID.")
	}
	// Scrubbed memory versions may coexist with a tombstone preventing the
	// original unexpurgated snapshot from being reimported. Existing versions
	// already reject import collisions; the tombstone also survives full purge.
	if base != "memory" {
		query := "SELECT count(*) FROM " + table + " WHERE owner=? AND " + idColumn + "=? AND version=?"
		args := []any{a.owner, object, version}
		if table == "admin_revisions" {
			query += " AND category=?"
			args = append(args, base)
		}
		var count int
		if err = a.tx.QueryRowContext(a.ctx, query, args...).Scan(&count); err != nil {
			return err
		}
		if count != 0 {
			return Fail("IMPORT_CONFLICT", "A history tombstone conflicts with an existing version.")
		}
	}
	_, err = a.tx.ExecContext(a.ctx, "INSERT INTO graph_tombstones(owner,category,id) VALUES(?,?,?)", a.owner, category, id)
	return importSQLError(err)
}
