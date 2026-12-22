package memory

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
)

var _ GraphAdmin = (*SQLite)(nil)

const adminSchema = `
ALTER TABLE entities ADD COLUMN version INTEGER NOT NULL DEFAULT 1 CHECK(version>0);
ALTER TABLE entities ADD COLUMN status TEXT NOT NULL DEFAULT 'active' CHECK(status IN ('active','archived'));
ALTER TABLE entities ADD COLUMN aliases TEXT NOT NULL DEFAULT '[]' CHECK(json_valid(aliases));
ALTER TABLE entities ADD COLUMN merged_into TEXT NOT NULL DEFAULT '';
ALTER TABLE entities ADD COLUMN source TEXT NOT NULL DEFAULT 'null' CHECK(json_valid(source));
ALTER TABLE entities ADD COLUMN managed INTEGER NOT NULL DEFAULT 0;
ALTER TABLE graph_types ADD COLUMN version INTEGER NOT NULL DEFAULT 1 CHECK(version>0);
ALTER TABLE graph_types ADD COLUMN status TEXT NOT NULL DEFAULT 'active' CHECK(status IN ('active','retired'));
CREATE TABLE entity_aliases(owner TEXT NOT NULL,entity_id TEXT NOT NULL,name_normalized TEXT NOT NULL,
 PRIMARY KEY(owner,entity_id,name_normalized),FOREIGN KEY(owner,entity_id) REFERENCES entities(owner,id) ON DELETE CASCADE) WITHOUT ROWID;
CREATE INDEX alias_lookup ON entity_aliases(owner,name_normalized,entity_id);
CREATE TABLE graph_clock(owner TEXT PRIMARY KEY,version INTEGER NOT NULL) WITHOUT ROWID;
CREATE TABLE admin_revisions(owner TEXT NOT NULL,category TEXT NOT NULL,id TEXT NOT NULL,version INTEGER NOT NULL,
 payload TEXT NOT NULL CHECK(json_valid(payload)),PRIMARY KEY(owner,category,id,version)) WITHOUT ROWID;
CREATE TABLE graph_tombstones(owner TEXT NOT NULL,category TEXT NOT NULL,id TEXT NOT NULL,
 PRIMARY KEY(owner,category,id)) WITHOUT ROWID;
CREATE TRIGGER admin_keep_entities BEFORE DELETE ON entities
 WHEN old.managed=1 OR old.status='archived'
 OR EXISTS(SELECT 1 FROM revisions r, json_each(r.payload,'$.entities') e
 WHERE r.owner=old.owner AND json_extract(e.value,'$.id')=old.id)
 OR EXISTS(SELECT 1 FROM graph_revisions r WHERE r.owner=old.owner AND
 (json_extract(r.payload,'$.subject_id')=old.id OR json_extract(r.payload,'$.object_id')=old.id OR json_extract(r.payload,'$.context_id')=old.id))
 BEGIN SELECT RAISE(IGNORE); END;
INSERT INTO graph_migrations VALUES(2,strftime('%Y-%m-%dT%H:%M:%fZ','now'));
`

func migrateGraphAdmin(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, adminSchema); err != nil {
		return err
	}
	// Database triggers cover normal MCP writes and multiple server instances,
	// not just administration. Receipts are excluded: replay changes no data.
	for _, table := range []string{"entities", "entity_aliases", "graph_types", "graph_assertions", "memories", "memory_entities", "revisions", "graph_revisions", "admin_revisions", "graph_tombstones"} {
		for _, action := range []string{"INSERT", "UPDATE", "DELETE"} {
			row := "new"
			if action == "DELETE" {
				row = "old"
			}
			statement := fmt.Sprintf(`CREATE TRIGGER clock_%s_%s AFTER %s ON %s BEGIN
 INSERT INTO graph_clock(owner,version) VALUES(%s.owner,1)
 ON CONFLICT(owner) DO UPDATE SET version=version+1; END;`, table, action, action, table, row)
			if _, err := tx.ExecContext(ctx, statement); err != nil {
				return err
			}
		}
	}
	return nil
}

func activeGraphType(ctx context.Context, tx *sql.Tx, owner, category, name string) (GraphType, error) {
	d, err := sqliteGraphType(ctx, tx, owner, category, name)
	if err == nil && d.Status != "active" {
		err = Fail("TYPE_RETIRED", "Restore the type or migrate to an active type using plan_graph_changes.")
	}
	return d, err
}

func activeEntity(ctx context.Context, tx *sql.Tx, owner, id string) (Entity, error) {
	e, err := sqliteEntity(ctx, tx, owner, id)
	if err == nil && e.MergedInto != "" {
		err = Fail("ENTITY_MERGED", "This identity redirects to a merge target. Inspect merged_into and use the canonical identity.")
	}
	return e, err
}

func validateMemoryEntities(ctx context.Context, tx *sql.Tx, owner string, r Record) error {
	for _, link := range r.Entities {
		e, err := activeEntity(ctx, tx, owner, link.ID)
		if err != nil {
			return err
		}
		if _, err = activeGraphType(ctx, tx, owner, "entity", e.Kind); err != nil {
			return err
		}
		if e.Name != link.Name || e.Kind != link.Kind {
			return Fail("ENTITY_CONFLICT", "Refresh the entity links after an identity change before restoring the memory.")
		}
	}
	return nil
}

func graphClock(ctx context.Context, tx *sql.Tx, owner string) (int64, error) {
	var revision int64
	err := tx.QueryRowContext(ctx, "SELECT COALESCE((SELECT version FROM graph_clock WHERE owner=?),0)", owner).Scan(&revision)
	return revision, err
}

func planDigest(owner string, revision int64, changes ChangeSet, impact GraphImpact) string {
	return canonicalHash(struct {
		Owner    string
		Revision int64
		Changes  ChangeSet
		Impact   GraphImpact
	}{owner, revision, changes, impact})
}

// Transfer payloads may be typed values in Go and maps after an HTTP round
// trip. Canonical object-key order keeps equivalent JSON plans replayable.
func canonicalHash(v any) string {
	b, err := json.Marshal(v)
	if err != nil {
		return ""
	}
	var normalized any
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	if err = d.Decode(&normalized); err != nil {
		return ""
	}
	return Hash(normalized)
}

func validateChanges(c ChangeSet) error {
	data, err := json.Marshal(c)
	if err != nil || len(c.Changes) < 1 || len(c.Changes) > 50 || len(data) > 24000 {
		return Fail("INVALID_INPUT", "Use 1–50 changes within 24 KiB; split larger migrations into resumable batches.")
	}
	for _, change := range c.Changes {
		if err := validateAction(change); err != nil {
			return err
		}
	}
	return ValidateSource(c.Source)
}

func (s *SQLite) PlanGraphChanges(ctx context.Context, owner string, c ChangeSet) (GraphPlan, error) {
	if err := validateChanges(c); err != nil {
		return GraphPlan{}, err
	}
	var resolveErr error
	c, resolveErr = resolveChanges(c)
	if resolveErr != nil {
		return GraphPlan{}, resolveErr
	}
	tracker := newTracker(c)
	ctx = context.WithValue(ctx, trackerKey{}, tracker)
	return sqliteTransaction(s, ctx, true, func(ctx context.Context, tx *sql.Tx) (GraphPlan, error) {
		tracker.Tx = tx
		tracker.Owner = owner
		revision, err := graphClock(ctx, tx, owner)
		if err != nil {
			return GraphPlan{}, err
		}
		if _, err = tx.ExecContext(ctx, "SAVEPOINT graph_preview"); err != nil {
			return GraphPlan{}, err
		}
		impact, err := executeChanges(ctx, tx, owner, c, "preview")
		if err != nil {
			return GraphPlan{}, err
		}
		if _, err = tx.ExecContext(ctx, "ROLLBACK TO graph_preview"); err != nil {
			return GraphPlan{}, err
		}
		if _, err = tx.ExecContext(ctx, "RELEASE graph_preview"); err != nil {
			return GraphPlan{}, err
		}
		if tracker.Err != nil {
			return GraphPlan{}, tracker.Err
		}
		plan := GraphPlan{Revision: revision, Digest: planDigest(owner, revision, c, impact), ChangeSet: c, Impact: impact}
		plan.PlanID = UUID()
		plan.ExpiresAt = time.Now().Add(time.Hour).UTC().Format(time.RFC3339Nano)
		if len(JSON(plan)) > 1024*1024 {
			return GraphPlan{}, Fail("BATCH_TOO_LARGE", "Preview exceeds the response budget; use fewer changes.")
		}
		if err = expireServices(ctx, tx, owner); err != nil {
			return GraphPlan{}, err
		}
		if _, err = tx.ExecContext(ctx, "DELETE FROM graph_plans WHERE owner=? AND id IN (SELECT id FROM graph_plans WHERE owner=? ORDER BY expires_at DESC,id DESC LIMIT -1 OFFSET 63)", owner, owner); err != nil {
			return GraphPlan{}, err
		}
		dependencies := []dependency{}
		for _, dep := range tracker.Items {
			dependencies = append(dependencies, dep)
		}
		_, err = tx.ExecContext(ctx, "INSERT INTO graph_plans(owner,id,expires_at,payload,dependencies) VALUES(?,?,?,?,?)", owner, plan.PlanID, plan.ExpiresAt, JSON(plan), JSON(dependencies))
		return plan, err
	})
}

func (s *SQLite) ApplyGraphChanges(ctx context.Context, owner string, w ApplyGraphPlan) (GraphApplied, error) {
	if w.PlanID != "" {
		return s.applyStoredPlan(ctx, owner, w)
	}
	if !ValidID(w.RequestKey) || w.Plan.Revision < 0 || len(w.Plan.Digest) != 64 || len(JSON(w.Plan)) > 28000 || validateChanges(w.Plan.ChangeSet) != nil || w.Plan.Digest != planDigest(owner, w.Plan.Revision, w.Plan.ChangeSet, w.Plan.Impact) {
		return GraphApplied{}, Fail("INVALID_PLAN", "Supply the unchanged plan and a stable request UUID.")
	}
	hash := canonicalHash(struct {
		Operation string
		Input     ApplyGraphPlan
	}{"apply_graph_changes", w})
	return sqliteTransaction(s, ctx, true, func(ctx context.Context, tx *sql.Tx) (GraphApplied, error) {
		cached, err := sqliteReceipt(ctx, tx, owner, w.RequestKey, hash)
		if err != nil {
			return GraphApplied{}, err
		}
		if cached != "" {
			var out GraphApplied
			err = decodeGraphJSON([]byte(cached), &out)
			return out, err
		}
		revision, err := graphClock(ctx, tx, owner)
		if err != nil {
			return GraphApplied{}, err
		}
		if revision != w.Plan.Revision {
			return GraphApplied{}, Fail("STALE_PLAN", "The graph changed. Recalculate plan_graph_changes, inspect the new impact, and use a new request key.")
		}
		impact, err := executeChanges(ctx, tx, owner, w.Plan.ChangeSet, w.RequestKey)
		if err != nil {
			return GraphApplied{}, err
		}
		if Hash(impact) != Hash(w.Plan.Impact) {
			return GraphApplied{}, Fail("STALE_PLAN", "Dependency impact changed; recalculate the plan.")
		}
		revision, err = graphClock(ctx, tx, owner)
		if err != nil {
			return GraphApplied{}, err
		}
		out := boundedApplied(revision, impact)
		if err = sqliteSaveReceipt(ctx, tx, owner, w.RequestKey, hash, "admin:"+w.RequestKey, out); err != nil {
			return GraphApplied{}, err
		}
		return out, nil
	})
}

func executeChanges(ctx context.Context, tx *sql.Tx, owner string, c ChangeSet, key string) (GraphImpact, error) {
	a := adminBatch{ctx: ctx, tx: tx, owner: owner, source: c.Source, key: key, seen: map[string]bool{}, before: map[string]*GraphSummary{}, impact: GraphImpact{Affected: []string{}}}
	for index, change := range c.Changes {
		if err := a.change(change); err != nil {
			var app *Error
			if errors.As(err, &app) {
				return GraphImpact{}, &Error{Code: app.Code, Message: app.Message, Details: map[string]any{"change_index": index, "action": change.Action, "cause": app.Details}}
			}
			return GraphImpact{}, err
		}
	}
	// Intermediate constraints may be incompatible during a type migration;
	// only the final active graph must satisfy all definitions.
	if err := a.validateActive(); err != nil {
		return GraphImpact{}, err
	}
	slices.Sort(a.impact.Affected)
	// Persist complete effects; the MCP adapter paginates the preview.
	for _, key := range a.impact.Affected {
		p := strings.SplitN(key, ":", 2)
		effect := GraphEffect{Category: p[0], ID: p[1], Before: a.before[key]}
		if current, err := graphObject(ctx, tx, owner, p[0], p[1]); err == nil {
			effect.After = summary(current)
		}
		a.impact.Effects = append(a.impact.Effects, effect)
	}
	return a.impact, nil
}

type adminBatch struct {
	ctx            context.Context
	tx             *sql.Tx
	owner          string
	source         Source
	key            string
	unbounded      bool
	before         map[string]*GraphSummary
	seen           map[string]bool
	purgedMemories map[string]bool
	ignoredLegacy  map[string]bool
	impact         GraphImpact
}

func (a *adminBatch) mark(category, id string) error {
	k := category + ":" + id
	if a.seen[k] {
		return nil
	}
	if a.seen == nil {
		a.seen = map[string]bool{}
	}
	if len(a.seen) >= 300 && !a.unbounded {
		return Fail("BATCH_TOO_LARGE", "More than 300 objects would change. Use smaller resumable batches; this batch was rolled back.")
	}
	a.seen[k] = true
	if len(a.impact.Affected) < 300 {
		a.impact.Affected = append(a.impact.Affected, k)
	} else {
		a.impact.AffectedTruncated = true
	}
	switch category {
	case "entity":
		a.impact.Entities++
	case "type":
		a.impact.Types++
	case "assertion":
		a.impact.Assertions++
	case "memory":
		a.impact.Memories++
	}
	return nil
}

func (a *adminBatch) saveHistory(category, id string, version int64, payload any) error {
	a.capture(category, id, payload)
	_, err := a.tx.ExecContext(a.ctx, "INSERT INTO admin_revisions(owner,category,id,version,payload) VALUES(?,?,?,?,?)", a.owner, category, id, version, JSON(payload))
	return err
}

func (a *adminBatch) audit(action, id string, version int64) error {
	if err := graphAudit(a.ctx, a.tx, a.owner, action, id, a.key, version); err != nil {
		return err
	}
	if a.impact.Permanent {
		return nil
	}
	_, err := a.tx.ExecContext(a.ctx, "UPDATE graph_audit SET source=? WHERE sequence=last_insert_rowid()", JSON(a.source))
	return err
}

func (a *adminBatch) change(c GraphChange) error {
	switch c.Action {
	case "create_assertion", "update_assertion", "create_memory", "update_memory":
		return a.contentChange(c)
	case "purge_memory":
		return a.purgeMemory(c)
	case "import_object":
		return a.importObject(c.Import)
	case "detach_memory_history", "purge_history":
		return a.historyChange(c)
	case "create_entity":
		if !ValidID(c.ID) || !validGraphName(c.Kind) || !textValid(entityChangeName(c), 160) {
			return Fail("INVALID_ENTITY", "Supply a valid new entity name and kind; omit ID in the preview to allocate it.")
		}
		if _, err := activeGraphType(a.ctx, a.tx, a.owner, "entity", c.Kind); err != nil {
			return err
		}
		if err := a.notPurged("entity", c.ID); err != nil {
			return err
		}
		aliases, err := adminAliases(c.Aliases)
		if err != nil {
			return err
		}
		e := Entity{ID: c.ID, Kind: c.Kind, Name: c.Name, GivenNames: givenNamesValue(c.GivenNames), FamilyName: stringValue(c.FamilyName), Aliases: aliases, Version: 1}
		if err = normalizeEntityNames(&e, true); err != nil {
			return err
		}
		if err = insertEntity(a.ctx, a.tx, a.owner, e, &a.source, true); err != nil {
			return Fail("ENTITY_CONFLICT", "Entity ID already exists; use update_entity or allocate a new ID.")
		}
		if err = saveEntityAliases(a.ctx, a.tx, a.owner, c.ID, e.Aliases); err != nil {
			return err
		}
		if err = a.mark("entity", c.ID); err != nil {
			return err
		}
		return a.audit(c.Action, c.ID, 1)
	case "update_entity", "merge_entity", "purge_entity":
		return a.entityChange(c)
	case "define_type", "revise_type", "retire_type", "restore_type", "purge_type":
		return a.typeChange(c)
	case "retarget_memory":
		old, err := sqliteRecord(a.ctx, a.tx, a.owner, c.ID)
		if err != nil {
			return err
		}
		if old.Version != c.ExpectedVersion {
			return Conflict()
		}
		if !slices.ContainsFunc(old.Entities, func(e Entity) bool { return e.ID == c.EntityID }) {
			return Fail("ENTITY_REFERENCED", "The selected entity is not linked to this memory.")
		}
		var target *Entity
		if c.TargetID != "" {
			e, err := sqliteEntity(a.ctx, a.tx, a.owner, c.TargetID)
			if err != nil {
				return err
			}
			target = &e
		}
		return a.rewriteMemory(old, c.EntityID, target)
	case "retarget_assertion", "migrate_assertion_type", "purge_assertion":
		old, err := sqliteAssertion(a.ctx, a.tx, a.owner, c.ID)
		if err != nil {
			return err
		}
		if old.Version != c.ExpectedVersion {
			return Conflict()
		}
		if c.Action == "purge_assertion" {
			a.impact.Permanent = true
			return a.purgeAssertion(c.ID)
		}
		r := old
		if c.Action == "migrate_assertion_type" {
			if !validGraphName(c.TargetType) {
				return Fail("INVALID_TYPE", "Supply a registered target type.")
			}
			r.Type = c.TargetType
		} else {
			if c.Endpoint != "context" || c.TargetID != "" {
				if _, err = sqliteEntity(a.ctx, a.tx, a.owner, c.TargetID); err != nil {
					return err
				}
			}
			switch c.Endpoint {
			case "subject":
				r.SubjectID = c.TargetID
			case "object":
				if r.Kind != "relation" {
					return Fail("INVALID_ASSERTION", "An attribute cannot have an object.")
				}
				r.ObjectID = c.TargetID
			case "context":
				r.ContextID = c.TargetID
			default:
				return Fail("INVALID_INPUT", "Choose subject, object or context.")
			}
		}
		return a.writeAssertion(old, r, false)
	default:
		return Fail("INVALID_INPUT", "Unknown graph administration action.")
	}
}

func adminAliases(value *[]string) ([]string, error) {
	if value == nil {
		return []string{}, nil
	}
	if len(*value) > 21 {
		return nil, Fail("INVALID_ENTITY", "At most 21 aliases (including the primary fallback label) are allowed.")
	}
	out := []string{}
	for _, alias := range *value {
		alias = strings.TrimSpace(alias)
		if !textValid(alias, 160) {
			return nil, Fail("INVALID_ENTITY", "Aliases must contain 1–160 bytes.")
		}
		if !slices.Contains(out, alias) {
			out = append(out, alias)
		}
	}
	return out, nil
}

func (a *adminBatch) notPurged(category, id string) error {
	var n int
	err := a.tx.QueryRowContext(a.ctx, "SELECT count(*) FROM graph_tombstones WHERE owner=? AND category=? AND id=?", a.owner, category, id).Scan(&n)
	if err == nil && n != 0 {
		return Fail("MEMORY_PURGED", "This identity was permanently purged; allocate a new identity.")
	}
	return err
}

func (a *adminBatch) entityChange(c GraphChange) error {
	if !ValidID(c.ID) {
		return Missing()
	}
	old, err := sqliteEntity(a.ctx, a.tx, a.owner, c.ID)
	if err != nil {
		return err
	}
	if old.Version != c.ExpectedVersion {
		return Conflict()
	}
	if c.Action == "purge_entity" {
		return a.purgeEntity(old, c)
	}
	if old.MergedInto != "" {
		return Fail("ENTITY_MERGED", "Use the canonical identity; a merge redirection cannot be edited or merged again.")
	}
	r := old
	switch c.Action {
	case "update_entity":
		if c.Name != "" {
			if old.Kind == "person" {
				return Fail("READ_ONLY_NAME", "Person name is computed. Update given_names/family_name or aliases instead.")
			}
			if !textValid(c.Name, 160) {
				return Fail("INVALID_ENTITY", "Invalid entity name.")
			}
			r.Name = strings.TrimSpace(c.Name)
		}
		if c.Kind != "" {
			if _, err = activeGraphType(a.ctx, a.tx, a.owner, "entity", c.Kind); err != nil {
				return err
			}
			r.Kind = c.Kind
		}
		if c.Aliases != nil {
			r.Aliases, err = adminAliases(c.Aliases)
			if err != nil {
				return err
			}
		}
		if c.GivenNames != nil {
			r.GivenNames = *c.GivenNames
		}
		if c.FamilyName != nil {
			r.FamilyName = *c.FamilyName
		}
	case "merge_entity":
		if c.TargetID == old.ID {
			return Fail("ENTITY_CONFLICT", "An entity cannot merge into itself.")
		}
		target, err := activeEntity(a.ctx, a.tx, a.owner, c.TargetID)
		if err != nil {
			return err
		}
		if err = a.rewriteEntityLinks(old, &target); err != nil {
			return err
		}
		r.Status = "merged"
		r.MergedInto = target.ID
	}
	if old.Kind != r.Kind {
		if r.Kind == "person" {
			r.Aliases = append([]string{r.Name}, r.Aliases...)
			r.Name = ""
		} else {
			r.GivenNames, r.FamilyName = nil, ""
		}
	}
	if err = normalizeEntityNames(&r, false); err != nil {
		return err
	}
	if err = a.saveHistory("entity", old.ID, old.Version, old); err != nil {
		return err
	}
	_, err = a.tx.ExecContext(a.ctx, "UPDATE entities SET label=?,given_names=?,family_name=?,name_normalized=?,kind=?,aliases=?,merged_into=?,source=?,version=version+1,managed=1 WHERE owner=? AND id=?", entityLabel(r), r.GivenNames, r.FamilyName, strings.ToLower(r.Name), r.Kind, JSON(r.Aliases), r.MergedInto, JSON(a.source), a.owner, r.ID)
	if err != nil {
		return err
	}
	if c.Action == "update_entity" {
		if err = saveEntityAliases(a.ctx, a.tx, a.owner, r.ID, r.Aliases); err != nil {
			return err
		}
		if old.Name != r.Name || old.Kind != r.Kind {
			result, refreshErr := a.tx.ExecContext(a.ctx, `UPDATE memories SET payload=json_set(payload,'$.entities',json((
 SELECT json_group_array(CASE WHEN json_extract(j.value,'$.id')=? THEN json_set(j.value,'$.name',?,'$.kind',?) ELSE json(j.value) END)
 FROM json_each(memories.payload,'$.entities') j)))
 WHERE owner=? AND id IN (SELECT memory_id FROM memory_entities WHERE owner=? AND entity_id=?)`, r.ID, r.Name, r.Kind, a.owner, a.owner, r.ID)
			if refreshErr != nil {
				return refreshErr
			}
			n, refreshErr := result.RowsAffected()
			if refreshErr != nil {
				return refreshErr
			}
			a.impact.LinkedViewsRefreshed += int(n)
		}
	}
	if err = a.mark("entity", r.ID); err != nil {
		return err
	}
	return a.audit(c.Action, r.ID, old.Version+1)
}

func (a *adminBatch) records(query string, args ...any) ([]string, error) {
	rows, err := a.tx.QueryContext(a.ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var p string
		if err = rows.Scan(&p); err != nil {
			return nil, err
		}
		out = append(out, p)
		if len(out) > 300 {
			return nil, Fail("BATCH_TOO_LARGE", "More than 300 dependencies; process explicit smaller batches first.")
		}
	}
	return out, rows.Err()
}

func (a *adminBatch) entityAssertions(id string) ([]string, error) {
	return a.records("SELECT payload FROM graph_assertions WHERE owner=? AND (subject_id=? OR object_id=? OR context_id=?) ORDER BY id", a.owner, id, id, id)
}

func (a *adminBatch) entityMemories(id string) ([]string, error) {
	return a.records("SELECT m.payload FROM memories m JOIN memory_entities e ON m.owner=e.owner AND m.id=e.memory_id WHERE e.owner=? AND e.entity_id=? ORDER BY m.id", a.owner, id)
}

func (a *adminBatch) rewriteEntityLinks(old Entity, target *Entity) error {
	assertions, err := a.entityAssertions(old.ID)
	if err != nil {
		return err
	}
	if target != nil && old.ID != target.ID {
		for _, p := range assertions {
			r, err := decodeAssertion(p)
			if err != nil {
				return err
			}
			prior := r
			if r.SubjectID == old.ID {
				r.SubjectID = target.ID
			}
			if r.ObjectID == old.ID {
				r.ObjectID = target.ID
			}
			if r.ContextID == old.ID {
				r.ContextID = target.ID
			}
			if err = a.writeAssertion(prior, r, false); err != nil {
				return err
			}
		}
	}
	memories, err := a.entityMemories(old.ID)
	if err != nil {
		return err
	}
	for _, p := range memories {
		r, err := DecodeRecord(p)
		if err != nil {
			return err
		}
		if err = a.rewriteMemory(r, old.ID, target); err != nil {
			return err
		}
	}
	return nil
}

func (a *adminBatch) rewriteMemory(old Record, id string, target *Entity) error {
	r := old
	r.Entities = []Entity{}
	hasTarget := target != nil && target.ID != id && slices.ContainsFunc(old.Entities, func(e Entity) bool { return e.ID == target.ID })
	// Preserve ordering and the target's existing role if both identities were linked.
	for _, e := range old.Entities {
		if e.ID != id {
			r.Entities = append(r.Entities, e)
			continue
		}
		if target == nil || hasTarget {
			continue
		}
		link := *target
		link.Role = e.Role
		link.Status, link.Version, link.MergedInto, link.Aliases, link.Source = "", 0, "", nil, nil
		link.GivenNames, link.FamilyName = nil, ""
		r.Entities = append(r.Entities, link)
	}
	return a.writeMemory(old, r, false)
}

func (a *adminBatch) writeMemory(old, r Record, correction bool) error {
	a.capture("memory", old.ID, old)
	if Hash(old) == Hash(r) {
		return nil
	}
	r.Version++
	r.ChangeSource = &a.source
	r.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	if err := a.replaceFactVersion("memory", old.ID, old.Version, old, correction); err != nil {
		return err
	}
	if _, err := a.tx.ExecContext(a.ctx, "UPDATE memories SET kind=?,version=?,text=?,time_start=?,time_end=?,payload=?,entity_keys=? WHERE owner=? AND id=?", r.Kind, r.Version, r.Text, r.TimeStart, r.TimeEnd, JSON(r), sqliteKeys(r), a.owner, r.ID); err != nil {
		return err
	}
	if err := sqliteLinks(a.ctx, a.tx, a.owner, r); err != nil {
		return err
	}
	if err := a.mark("memory", r.ID); err != nil {
		return err
	}
	return a.audit("admin_memory_links", r.ID, r.Version)
}

func (a *adminBatch) writeAssertion(old, r Assertion, correction bool) error {
	a.capture("assertion", old.ID, old)
	if Hash(old) == Hash(r) {
		return nil
	}
	r.Version = old.Version + 1
	r.ChangeSource = &a.source
	r.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	if err := a.replaceFactVersion("assertion", old.ID, old.Version, old, correction); err != nil {
		return err
	}
	_, err := a.tx.ExecContext(a.ctx, "UPDATE graph_assertions SET kind=?,type_name=?,subject_id=?,object_id=NULLIF(?,''),context_id=NULLIF(?,''),period_label=?,time_start=?,time_end=?,version=?,payload=? WHERE owner=? AND id=?", r.Kind, r.Type, r.SubjectID, r.ObjectID, r.ContextID, r.PeriodLabel, r.TimeStart, r.TimeEnd, r.Version, JSON(r), a.owner, r.ID)
	if err != nil {
		return err
	}
	if err = a.mark("assertion", r.ID); err != nil {
		return err
	}
	return a.audit("admin_assertion", r.ID, r.Version)
}

func (a *adminBatch) replaceFactVersion(category, id string, version int64, previous any, correction bool) error {
	if !correction {
		return a.importHistory(category, id, version, previous)
	}
	if _, err := a.tx.ExecContext(a.ctx, "INSERT INTO graph_tombstones(owner,category,id) VALUES(?,?,?)", a.owner, category+"_history", fmt.Sprintf("%s:%d", id, version)); err != nil {
		return err
	}
	a.impact.Permanent = true
	a.impact.HistoryRowsPurged++
	return a.invalidateFactCopies(id, version)
}

func (a *adminBatch) typeChange(c GraphChange) error {
	if c.Action == "restore_type" && c.Category == "attribute" && personIdentityAttribute(c.Name) {
		return Fail("IDENTITY_FIELD", "Nominal attributes are retired; update the identity instead.")
	}
	if !oneOf(c.Category, "entity", "relation", "attribute") || !validGraphName(c.Name) {
		return Fail("INVALID_TYPE", "Supply type category and name.")
	}
	if c.Category == "entity" && builtinEntityKind(c.Name) {
		return Fail("TYPE_CONFLICT", "Built-in entity kinds are server primitives. Migrate their instances to a custom kind if needed.")
	}
	id := c.Category + ":" + c.Name
	if c.Action == "define_type" {
		if err := a.notPurged("type", id); err != nil {
			return err
		}
		if c.Definition == nil || c.Definition.Category != c.Category || c.Definition.Name != c.Name {
			return Fail("INVALID_TYPE", "Supply a matching complete definition.")
		}
		d := *c.Definition
		if err := validateType(TypeWrite{RequestKey: UUID(), Definition: d, Source: a.source}); err != nil {
			return err
		}
		d.Source = &a.source
		d.Status, d.Version = "active", 1
		d.CreatedAt = time.Now().UTC().Format(time.RFC3339Nano)
		var n int
		if err := a.tx.QueryRowContext(a.ctx, "SELECT count(*) FROM graph_types WHERE owner=?", a.owner).Scan(&n); err != nil {
			return err
		}
		if n >= 1000 {
			return Fail("TYPE_LIMIT", "At most 1000 custom types are allowed.")
		}
		if _, err := a.tx.ExecContext(a.ctx, "INSERT INTO graph_types(owner,category,name,payload) VALUES(?,?,?,?)", a.owner, c.Category, c.Name, JSON(d)); err != nil {
			return Fail("TYPE_CONFLICT", "Type already exists; use revise_type.")
		}
		if err := a.mark("type", id); err != nil {
			return err
		}
		return a.audit(c.Action, id, 1)
	}
	old, err := sqliteGraphType(a.ctx, a.tx, a.owner, c.Category, c.Name)
	if err != nil {
		return err
	}
	if old.Version != c.ExpectedVersion {
		return Conflict()
	}
	if c.Action == "purge_type" {
		return a.purgeType(old, c)
	}
	r := old
	switch c.Action {
	case "revise_type":
		if c.Definition == nil || c.Definition.Category != c.Category || c.Definition.Name != c.Name {
			return Fail("INVALID_TYPE", "Supply a matching complete replacement definition.")
		}
		r = *c.Definition
		if err = validateType(TypeWrite{RequestKey: UUID(), Definition: r, Source: a.source}); err != nil {
			return err
		}
		r.Source = &a.source
		r.CreatedAt = old.CreatedAt
		r.Status = old.Status
	case "retire_type":
		r.Status = "retired"
	case "restore_type":
		r.Status = "active"
	}
	if err = a.saveHistory("type", id, old.Version, old); err != nil {
		return err
	}
	r.Version = old.Version + 1
	if _, err = a.tx.ExecContext(a.ctx, "UPDATE graph_types SET version=?,status=?,payload=? WHERE owner=? AND category=? AND name=?", r.Version, r.Status, JSON(r), a.owner, c.Category, c.Name); err != nil {
		return err
	}
	if err = a.mark("type", id); err != nil {
		return err
	}
	return a.audit(c.Action, id, r.Version)
}

func (a *adminBatch) dependentTypes(kind string) ([]GraphType, error) {
	payloads, err := a.records("SELECT payload FROM graph_types WHERE owner=? AND category!='entity' AND (EXISTS(SELECT 1 FROM json_each(payload,'$.subject_kinds') WHERE value=?) OR EXISTS(SELECT 1 FROM json_each(payload,'$.object_kinds') WHERE value=?)) ORDER BY category,name", a.owner, kind, kind)
	if err != nil {
		return nil, err
	}
	out := []GraphType{}
	for _, p := range payloads {
		var d GraphType
		if err = decodeGraphJSON([]byte(p), &d); err != nil {
			return nil, err
		}
		d, err = sqliteGraphType(a.ctx, a.tx, a.owner, d.Category, d.Name)
		if err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, nil
}

func (a *adminBatch) validateActive() error {
	// Stream one payload at a time: validation must also fit the Pi's memory
	// budget when an owner has more objects than a single mutation batch.
	var invalid string
	err := a.tx.QueryRowContext(a.ctx, `SELECT e.id FROM entities e LEFT JOIN graph_types t
 ON t.owner=e.owner AND t.category='entity' AND t.name=e.kind AND t.status='active'
 WHERE e.owner=? AND e.merged_into='' AND e.kind NOT IN ('person','place','project','device','organization') AND t.name IS NULL LIMIT 1`, a.owner).Scan(&invalid)
	if err == nil {
		return Fail("TYPE_REFERENCED", "Active entity "+invalid+" uses an unavailable kind. Retype its instances before retiring the type.")
	}
	if err != sql.ErrNoRows {
		return err
	}
	if err := a.validateRows("SELECT payload FROM graph_types WHERE owner=? AND status='active'", func(p string) error {
		var d GraphType
		if err := decodeGraphJSON([]byte(p), &d); err != nil {
			return err
		}
		for _, kinds := range [][]string{d.SubjectKinds, d.ObjectKinds} {
			for _, kind := range kinds {
				if _, err := activeGraphType(a.ctx, a.tx, a.owner, "entity", kind); err != nil {
					return Fail("TYPE_REFERENCED", "An active definition depends on an unavailable kind. Revise or retire the dependent definitions explicitly.")
				}
			}
		}
		return nil
	}); err != nil {
		return err
	}
	// Validate assertions that can be affected by this batch. Ordinary
	// writes already validate their own references; re-reading every private
	// assertion and memory on every standalone entity creation is unnecessary.
	conditions := []string{}
	args := []any{a.owner}
	keys := make([]string, 0, len(a.seen))
	for key := range a.seen {
		keys = append(keys, key)
	}
	slices.Sort(keys)
	for _, key := range keys {
		parts := strings.SplitN(key, ":", 2)
		switch parts[0] {
		case "entity":
			conditions = append(conditions, "subject_id=? OR object_id=? OR context_id=?")
			args = append(args, parts[1], parts[1], parts[1])
		case "assertion":
			conditions = append(conditions, "id=?")
			args = append(args, parts[1])
		case "type":
			p := strings.SplitN(parts[1], ":", 2)
			if len(p) == 2 && p[0] != "entity" {
				conditions = append(conditions, "(kind=? AND type_name=?)")
				args = append(args, p[0], p[1])
			}
		}
	}
	if len(conditions) > 0 {
		rows, err := a.tx.QueryContext(a.ctx, "SELECT payload FROM graph_assertions WHERE owner=? AND ("+strings.Join(conditions, " OR ")+")", args...)
		if err != nil {
			return err
		}
		for rows.Next() {
			var p string
			if err = rows.Scan(&p); err != nil {
				rows.Close()
				return err
			}
			r, decodeErr := decodeAssertion(p)
			if decodeErr != nil {
				rows.Close()
				return decodeErr
			}
			if err = validateAssertionEntities(a.ctx, a.tx, a.owner, r); err != nil {
				rows.Close()
				return &Error{Code: "INVALID_GRAPH", Message: "An assertion is incompatible; migrate or purge it or restore its dependencies in this batch.", Details: map[string]any{"category": "assertion", "id": r.ID, "cause": Code(err)}}
			}
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return err
		}
	}
	err = a.tx.QueryRowContext(a.ctx, `SELECT m.id FROM memory_entities l JOIN memories m ON m.owner=l.owner AND m.id=l.memory_id
 JOIN entities e ON e.owner=l.owner AND e.id=l.entity_id WHERE m.owner=? AND e.merged_into!='' LIMIT 1`, a.owner).Scan(&invalid)
	if err == nil {
		return &Error{Code: "INVALID_GRAPH", Message: "A memory references a merged identity; retarget its links to the canonical identity.", Details: map[string]any{"category": "memory", "id": invalid}}
	}
	if err != sql.ErrNoRows {
		return err
	}
	for _, key := range keys {
		if strings.HasPrefix(key, "memory:") {
			id := strings.TrimPrefix(key, "memory:")
			// A successful purge in this batch intentionally has no current row.
			// Do not ignore other missing records: they still indicate an error.
			if a.purgedMemories[id] {
				continue
			}
			r, err := sqliteRecord(a.ctx, a.tx, a.owner, id)
			if err != nil {
				return err
			}
			if err = validateMemoryEntities(a.ctx, a.tx, a.owner, r); err != nil {
				return &Error{Code: "INVALID_GRAPH", Message: "A memory has stale links; refresh/retarget them or restore their dependencies.", Details: map[string]any{"category": "memory", "id": r.ID, "cause": Code(err)}}
			}
		}
	}
	return nil
}

func (a *adminBatch) validateRows(query string, check func(string) error) error {
	rows, err := a.tx.QueryContext(a.ctx, query, a.owner)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		var p string
		if err = rows.Scan(&p); err != nil {
			return err
		}
		if err = check(p); err != nil {
			return err
		}
	}
	return rows.Err()
}

func (a *adminBatch) invalidateReceipts(id string) error {
	return a.invalidateFactCopies(id, 0)
}

func (a *adminBatch) invalidateFactCopies(id string, version int64) error {
	if version == 0 {
		for _, table := range []string{"graph_plans", "graph_exports", "graph_imports"} {
			if _, err := a.tx.ExecContext(a.ctx, "DELETE FROM "+table+" WHERE owner=?", a.owner); err != nil {
				return err
			}
		}
	} else {
		if _, err := a.tx.ExecContext(a.ctx, `
DELETE FROM graph_plans WHERE owner=? AND (instr(payload,?)>0 OR instr(dependencies,?)>0);
DELETE FROM graph_exports WHERE owner=? AND id IN (SELECT session_id FROM graph_export_entries WHERE owner=? AND instr(payload,?)>0);
DELETE FROM graph_imports WHERE owner=? AND id IN (SELECT session_id FROM graph_import_entries WHERE owner=? AND instr(payload,?)>0);`,
			a.owner, id, id, a.owner, a.owner, id, a.owner, a.owner, id); err != nil {
			return err
		}
	}
	result, err := a.tx.ExecContext(a.ctx, `UPDATE operations SET hash='',receipt='',purged=1 WHERE owner=? AND purged=0 AND
 (target_id=? OR target_id=? OR key IN (SELECT o.key FROM operations o,json_tree(CASE WHEN json_valid(o.receipt) THEN o.receipt ELSE '{}' END) j
 WHERE o.owner=? AND (j.value=? OR j.value=? OR j.value=? OR j.value=? OR j.value=?)))`, a.owner, id, "type:"+id, a.owner, id, "entity:"+id, "assertion:"+id, "type:"+id, "memory:"+id)
	if err != nil {
		return err
	}
	if version == 0 {
		_, err = a.tx.ExecContext(a.ctx, `UPDATE graph_audit SET source=NULL WHERE owner=? AND
 (target_id=? OR request_key IN (SELECT key FROM operations WHERE owner=? AND purged=1))`, a.owner, id, a.owner)
	} else {
		_, err = a.tx.ExecContext(a.ctx, `UPDATE graph_audit SET source=NULL WHERE owner=? AND
 request_key IN (SELECT request_key FROM graph_audit WHERE owner=? AND target_id=? AND version=?)`, a.owner, a.owner, id, version)
	}
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	a.impact.ReceiptsInvalidated += int(n)
	return err
}

func (a *adminBatch) purgeAssertion(id string) error {
	old, err := sqliteAssertion(a.ctx, a.tx, a.owner, id)
	if err != nil {
		return err
	}
	a.capture("assertion", id, old)
	var n int
	if err = a.tx.QueryRowContext(a.ctx, "SELECT count(*) FROM graph_revisions WHERE owner=? AND assertion_id=?", a.owner, id).Scan(&n); err != nil {
		return err
	}
	a.impact.HistoryRowsPurged += n
	if _, err = a.tx.ExecContext(a.ctx, "DELETE FROM graph_assertions WHERE owner=? AND id=?", a.owner, id); err != nil {
		return err
	}
	if err = a.invalidateReceipts(id); err != nil {
		return err
	}
	if _, err = a.tx.ExecContext(a.ctx, "INSERT OR IGNORE INTO graph_tombstones(owner,category,id) VALUES(?,'assertion',?)", a.owner, id); err != nil {
		return err
	}
	if err = a.mark("assertion", id); err != nil {
		return err
	}
	return a.audit("purge_assertion", id, old.Version)
}

func (a *adminBatch) purgeEntity(e Entity, c GraphChange) error {
	a.capture("entity", e.ID, e)
	a.impact.Permanent = true
	ids, err := a.records(`SELECT id FROM graph_assertions WHERE owner=? AND (subject_id=? OR object_id=? OR context_id=?)
 UNION SELECT assertion_id FROM graph_revisions WHERE owner=? AND (json_extract(payload,'$.subject_id')=? OR json_extract(payload,'$.object_id')=? OR json_extract(payload,'$.context_id')=?) ORDER BY 1`, a.owner, e.ID, e.ID, e.ID, a.owner, e.ID, e.ID, e.ID)
	if err != nil {
		return err
	}
	if len(ids) > 0 && !c.Cascade {
		return Fail("ENTITY_REFERENCED", "Assertions or prior revisions reference this entity. Use cascade to include their complete purge; retain the entity to preserve its history.")
	}
	for _, id := range ids {
		if err = a.purgeAssertion(id); err != nil {
			return err
		}
	}
	memories, err := a.entityMemories(e.ID)
	if err != nil {
		return err
	}
	if len(memories) > 0 && !c.DetachMemories {
		return Fail("ENTITY_REFERENCED", "Memory links remain. Set detach_memories to retain these memories while removing the entity links, or merge_entity.")
	}
	for _, p := range memories {
		r, err := DecodeRecord(p)
		if err != nil {
			return err
		}
		if err = a.rewriteMemory(r, e.ID, nil); err != nil {
			return err
		}
	}
	// Historical memory snapshots are self-contained; purge only the selected
	// entity links while keeping the memory, exact text, source and dates.
	rows, err := a.tx.QueryContext(a.ctx, `SELECT memory_id,version,payload FROM revisions r WHERE owner=? AND
 EXISTS(SELECT 1 FROM json_each(r.payload,'$.entities') WHERE json_extract(value,'$.id')=?) ORDER BY memory_id,version`, a.owner, e.ID)
	if err != nil {
		return err
	}
	type prior struct {
		id      string
		version int64
		payload string
	}
	revisions := []prior{}
	for rows.Next() {
		var r prior
		if err = rows.Scan(&r.id, &r.version, &r.payload); err != nil {
			rows.Close()
			return err
		}
		revisions = append(revisions, r)
		if len(revisions) > 300 {
			rows.Close()
			return Fail("BATCH_TOO_LARGE", "More than 300 historical memory references; process explicit smaller purges.")
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	if len(revisions) > 0 && !c.DetachMemories {
		return Fail("ENTITY_REFERENCED", "Historical memories reference this identity. Set detach_memories to remove these historical links explicitly; retain the entity to preserve its history.")
	}
	for _, prior := range revisions {
		r, err := DecodeRecord(prior.payload)
		if err != nil {
			return err
		}
		r.Entities = slices.DeleteFunc(r.Entities, func(x Entity) bool { return x.ID == e.ID })
		if _, err = a.tx.ExecContext(a.ctx, "UPDATE revisions SET payload=? WHERE owner=? AND memory_id=? AND version=?", JSON(r), a.owner, prior.id, prior.version); err != nil {
			return err
		}
		a.impact.HistoryRowsPurged++
		if err = a.mark("memory", prior.id); err != nil {
			return err
		}
	}
	// Merged identities must not redirect to a purged identity.
	merged, err := a.records("SELECT id FROM entities WHERE owner=? AND merged_into=? ORDER BY id", a.owner, e.ID)
	if err != nil {
		return err
	}
	if len(merged) > 0 && !c.Cascade {
		return Fail("ENTITY_REFERENCED", "Merged identities redirect here. Use cascade to purge those redirections too; retain the entity to preserve its history.")
	}
	for _, id := range merged {
		r, err := sqliteEntity(a.ctx, a.tx, a.owner, id)
		if err != nil {
			return err
		}
		// Clearing a redirection would revive a duplicate. An explicit cascade
		// purges the dependent redirection and its historical references instead.
		if err = a.purgeEntity(r, GraphChange{Action: "purge_entity", ID: id, ExpectedVersion: r.Version, Cascade: true, DetachMemories: c.DetachMemories}); err != nil {
			return err
		}
	}
	referenced, err := a.records(`SELECT DISTINCT category||':'||id FROM admin_revisions WHERE owner=? AND NOT(category='entity' AND id=?) AND
 EXISTS(SELECT 1 FROM json_tree(payload) WHERE key IN ('id','subject_id','object_id','context_id','merged_into') AND value=?)`, a.owner, e.ID, e.ID)
	if err != nil {
		return err
	}
	if len(referenced) > 0 && !c.Cascade {
		return Fail("ENTITY_REFERENCED", "Other identity histories reference this entity. Use cascade to include those snapshots; retain the entity to preserve its history.")
	}
	for _, ref := range referenced {
		parts := strings.SplitN(ref, ":", 2)
		if err = a.mark(parts[0], parts[1]); err != nil {
			return err
		}
	}
	result, err := a.tx.ExecContext(a.ctx, `DELETE FROM admin_revisions WHERE owner=? AND ((category='entity' AND id=?) OR
 EXISTS(SELECT 1 FROM json_tree(payload) WHERE key IN ('id','subject_id','object_id','context_id','merged_into') AND value=?))`, a.owner, e.ID, e.ID)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	a.impact.HistoryRowsPurged += int(n)
	if err = a.invalidateReceipts(e.ID); err != nil {
		return err
	}
	// Explicit purge bypasses only the managed/merge retention guard. Other
	// guards and foreign keys stay enabled, and affected-row count is checked.
	if _, err = a.tx.ExecContext(a.ctx, "UPDATE entities SET managed=0,merged_into='' WHERE owner=? AND id=?", a.owner, e.ID); err != nil {
		return err
	}
	result, err = a.tx.ExecContext(a.ctx, "DELETE FROM entities WHERE owner=? AND id=?", a.owner, e.ID)
	if err != nil {
		return err
	}
	n, err = result.RowsAffected()
	if err != nil {
		return err
	}
	if n != 1 {
		return Fail("ENTITY_REFERENCED", "Unresolved identity references remain; the complete purge was rolled back.")
	}
	if _, err = a.tx.ExecContext(a.ctx, "INSERT INTO graph_tombstones(owner,category,id) VALUES(?,'entity',?)", a.owner, e.ID); err != nil {
		return err
	}
	if err = a.mark("entity", e.ID); err != nil {
		return err
	}
	return a.audit("purge_entity", e.ID, e.Version)
}

func (a *adminBatch) purgeType(d GraphType, c GraphChange) error {
	a.capture("type", d.Category+":"+d.Name, d)
	a.impact.Permanent = true
	id := d.Category + ":" + d.Name
	if d.Category == "entity" {
		deps, err := a.dependentTypes(d.Name)
		if err != nil {
			return err
		}
		if len(deps) > 0 && !c.Cascade {
			return Fail("TYPE_REFERENCED", "Definitions depend on this kind. Use cascade to purge them, or retire_type to retain history.")
		}
		for _, dep := range deps {
			if err = a.purgeType(dep, c); err != nil {
				return err
			}
		}
		ids, err := a.records("SELECT id FROM entities WHERE owner=? AND kind=? ORDER BY id", a.owner, d.Name)
		if err != nil {
			return err
		}
		if len(ids) > 0 && !c.Cascade {
			return Fail("TYPE_REFERENCED", "Entity instances remain. Use cascade to purge their identities, or retire_type.")
		}
		for _, id := range ids {
			e, err := sqliteEntity(a.ctx, a.tx, a.owner, id)
			if Code(err) == "NOT_FOUND" {
				// A previous cascade may already have purged this redirection.
				continue
			}
			if err != nil {
				return err
			}
			if err = a.purgeEntity(e, c); err != nil {
				return err
			}
		}
		if err := a.purgeKindHistory(d.Name, c); err != nil {
			return err
		}
	} else {
		ids, err := a.records(`SELECT id FROM graph_assertions WHERE owner=? AND kind=? AND type_name=? UNION
 SELECT assertion_id FROM graph_revisions WHERE owner=? AND json_extract(payload,'$.kind')=? AND json_extract(payload,'$.type')=? ORDER BY 1`, a.owner, d.Category, d.Name, a.owner, d.Category, d.Name)
		if err != nil {
			return err
		}
		if len(ids) > 0 && !c.Cascade {
			return Fail("TYPE_REFERENCED", "Assertions or historical revisions use this type. Use cascade for a complete purge, or retire_type.")
		}
		for _, id := range ids {
			if err = a.purgeAssertion(id); err != nil {
				return err
			}
		}
	}
	result, err := a.tx.ExecContext(a.ctx, "DELETE FROM admin_revisions WHERE owner=? AND category='type' AND id=?", a.owner, id)
	if err != nil {
		return err
	}
	n, err := result.RowsAffected()
	if err != nil {
		return err
	}
	a.impact.HistoryRowsPurged += int(n)
	if err = a.invalidateReceipts(id); err != nil {
		return err
	}
	if _, err = a.tx.ExecContext(a.ctx, "DELETE FROM graph_types WHERE owner=? AND category=? AND name=?", a.owner, d.Category, d.Name); err != nil {
		return err
	}
	if _, err = a.tx.ExecContext(a.ctx, "INSERT INTO graph_tombstones(owner,category,id) VALUES(?,'type',?)", a.owner, id); err != nil {
		return err
	}
	if err = a.mark("type", id); err != nil {
		return err
	}
	return a.audit("purge_type", id, d.Version)
}

// A retype can remove all current references while older entity/type versions
// and embedded memory snapshots still carry the old kind. A physical purge
// must include those dependencies in the preview as well.
func (a *adminBatch) purgeKindHistory(kind string, c GraphChange) error {
	predicate := `((category='entity' AND json_extract(payload,'$.kind')=?) OR
 (category='type' AND (EXISTS(SELECT 1 FROM json_each(payload,'$.subject_kinds') WHERE value=?) OR
 EXISTS(SELECT 1 FROM json_each(payload,'$.object_kinds') WHERE value=?))))`
	rows, err := a.tx.QueryContext(a.ctx, "SELECT category,id,version FROM admin_revisions WHERE owner=? AND "+predicate+" ORDER BY category,id,version", a.owner, kind, kind, kind)
	if err != nil {
		return err
	}
	type ref struct {
		category, id string
		version      int64
	}
	refs := []ref{}
	for rows.Next() {
		var r ref
		if err = rows.Scan(&r.category, &r.id, &r.version); err != nil {
			rows.Close()
			return err
		}
		refs = append(refs, r)
		if len(refs) > 300 {
			rows.Close()
			return Fail("BATCH_TOO_LARGE", "More than 300 historical type dependencies; retire the type to preserve history.")
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	if len(refs) > 0 && !c.Cascade {
		return Fail("TYPE_REFERENCED", "Prior entity/type versions reference this kind. Include cascade to erase those versions, or retire_type.")
	}
	for _, r := range refs {
		if _, err = a.tx.ExecContext(a.ctx, "DELETE FROM admin_revisions WHERE owner=? AND category=? AND id=? AND version=?", a.owner, r.category, r.id, r.version); err != nil {
			return err
		}
		a.impact.HistoryRowsPurged++
		if err = a.mark(r.category, r.id); err != nil {
			return err
		}
	}
	rows, err = a.tx.QueryContext(a.ctx, `SELECT memory_id,version,payload FROM revisions r WHERE owner=? AND
 EXISTS(SELECT 1 FROM json_each(r.payload,'$.entities') WHERE json_extract(value,'$.kind')=?) ORDER BY memory_id,version`, a.owner, kind)
	if err != nil {
		return err
	}
	type memoryRef struct {
		id      string
		version int64
		payload string
	}
	memories := []memoryRef{}
	for rows.Next() {
		var r memoryRef
		if err = rows.Scan(&r.id, &r.version, &r.payload); err != nil {
			rows.Close()
			return err
		}
		memories = append(memories, r)
		if len(memories) > 300 {
			rows.Close()
			return Fail("BATCH_TOO_LARGE", "More than 300 historical memory dependencies; retire the type to preserve history.")
		}
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	if len(memories) > 0 && !c.DetachMemories {
		return Fail("TYPE_REFERENCED", "Historical memory links use this kind. Include detach_memories to erase these links, or retire_type.")
	}
	for _, prior := range memories {
		r, err := DecodeRecord(prior.payload)
		if err != nil {
			return err
		}
		r.Entities = slices.DeleteFunc(r.Entities, func(e Entity) bool { return e.Kind == kind })
		if _, err = a.tx.ExecContext(a.ctx, "UPDATE revisions SET payload=? WHERE owner=? AND memory_id=? AND version=?", JSON(r), a.owner, prior.id, prior.version); err != nil {
			return err
		}
		a.impact.HistoryRowsPurged++
		if err = a.mark("memory", prior.id); err != nil {
			return err
		}
	}
	result, err := a.tx.ExecContext(a.ctx, `UPDATE operations SET hash='',receipt='',purged=1 WHERE owner=? AND purged=0 AND key IN
 (SELECT o.key FROM operations o,json_tree(CASE WHEN json_valid(o.receipt) THEN o.receipt ELSE '{}' END) j
 WHERE o.owner=? AND j.value=? AND (j.key='kind' OR j.path IN ('$.subject_kinds','$.object_kinds')))`, a.owner, a.owner, kind)
	if err != nil {
		return err
	}
	if _, err = a.tx.ExecContext(a.ctx, `UPDATE graph_audit SET source=NULL WHERE owner=? AND
 (target_id=? OR request_key IN (SELECT key FROM operations WHERE owner=? AND purged=1))`, a.owner, kind, a.owner); err != nil {
		return err
	}
	n, err := result.RowsAffected()
	a.impact.ReceiptsInvalidated += int(n)
	return err
}

func (s *SQLite) GraphHistory(ctx context.Context, owner string, q HistoryQuery) (HistoryPage, error) {
	if q.Limit == 0 {
		q.Limit = 20
	}
	if !oneOf(q.Category, "entity", "type", "assertion", "memory") || q.Limit < 1 || q.Limit > 50 || q.BeforeVersion < 0 {
		return HistoryPage{}, Fail("INVALID_QUERY", "Choose a history category, before_version and a limit of 1–50.")
	}
	return sqliteTransaction(s, ctx, false, func(ctx context.Context, tx *sql.Tx) (HistoryPage, error) {
		var query string
		args := []any{owner, q.ID}
		switch q.Category {
		case "entity":
			if _, err := sqliteEntity(ctx, tx, owner, q.ID); err != nil {
				return HistoryPage{}, err
			}
			query = "SELECT version,payload FROM admin_revisions WHERE owner=? AND id=? AND category='entity'"
		case "type":
			parts := strings.SplitN(q.ID, ":", 2)
			if len(parts) != 2 {
				return HistoryPage{}, Fail("INVALID_QUERY", "Type history ID is category:name.")
			}
			if _, err := sqliteGraphType(ctx, tx, owner, parts[0], parts[1]); err != nil {
				return HistoryPage{}, err
			}
			query = "SELECT version,payload FROM admin_revisions WHERE owner=? AND id=? AND category='type'"
		case "assertion":
			if _, err := sqliteAssertion(ctx, tx, owner, q.ID); err != nil {
				return HistoryPage{}, err
			}
			query = "SELECT version,payload FROM graph_revisions WHERE owner=? AND assertion_id=?"
		case "memory":
			if _, err := sqliteRecord(ctx, tx, owner, q.ID); err != nil {
				return HistoryPage{}, err
			}
			query = "SELECT version,payload FROM revisions WHERE owner=? AND memory_id=?"
		}
		current, currentErr := graphObject(ctx, tx, owner, q.Category, q.ID)
		if currentErr != nil {
			return HistoryPage{}, currentErr
		}
		if q.BeforeVersion > 0 {
			query += " AND version<?"
			args = append(args, q.BeforeVersion)
		}
		query += " ORDER BY version DESC LIMIT ?"
		args = append(args, q.Limit+1)
		rows, err := tx.QueryContext(ctx, query, args...)
		if err != nil {
			return HistoryPage{}, err
		}
		defer rows.Close()
		out := HistoryPage{Items: []HistoryEntry{}, Current: current}
		used := 0
		for rows.Next() {
			var version int64
			var p string
			if err = rows.Scan(&version, &p); err != nil {
				return HistoryPage{}, err
			}
			if len(out.Items) >= q.Limit || (used+len(p) > 48000 && len(out.Items) > 0) {
				out.NextBeforeVersion = out.Items[len(out.Items)-1].Version
				break
			}
			var payload any
			if err = decodeGraphJSON([]byte(p), &payload); err != nil {
				return HistoryPage{}, err
			}
			out.Items = append(out.Items, HistoryEntry{Version: version, Payload: payload})
			used += len(p)
		}
		if err = rows.Err(); err != nil {
			return HistoryPage{}, err
		}
		rows.Close()
		for i := range out.Items {
			// Prefer provenance carried by the next version itself. Import audit
			// describes the transfer, not the historical correction.
			next := out.Items[i].Version + 1
			var following any
			if summary(current).Version == next {
				following = current
			} else {
				var payload string
				var nextErr error
				switch q.Category {
				case "entity", "type":
					nextErr = tx.QueryRowContext(ctx, "SELECT payload FROM admin_revisions WHERE owner=? AND category=? AND id=? AND version=?", owner, q.Category, q.ID, next).Scan(&payload)
				case "memory":
					nextErr = tx.QueryRowContext(ctx, "SELECT payload FROM revisions WHERE owner=? AND memory_id=? AND version=?", owner, q.ID, next).Scan(&payload)
				case "assertion":
					nextErr = tx.QueryRowContext(ctx, "SELECT payload FROM graph_revisions WHERE owner=? AND assertion_id=? AND version=?", owner, q.ID, next).Scan(&payload)
				}
				if nextErr == nil {
					following = json.RawMessage(payload)
				} else if nextErr != sql.ErrNoRows {
					return HistoryPage{}, nextErr
				}
			}
			if following != nil {
				var provenance struct {
					ChangeSource *Source `json:"change_source"`
					Source       *Source `json:"source"`
				}
				if err = json.Unmarshal([]byte(JSON(following)), &provenance); err != nil {
					return HistoryPage{}, err
				}
				out.Items[i].CorrectionSource = provenance.ChangeSource
				if q.Category == "entity" || q.Category == "type" {
					out.Items[i].CorrectionSource = provenance.Source
				}
				if out.Items[i].CorrectionSource != nil {
					continue
				}
			}
			var raw string
			err = tx.QueryRowContext(ctx, "SELECT source FROM graph_audit WHERE owner=? AND target_id=? AND version=? AND source IS NOT NULL AND action NOT LIKE 'import_%' ORDER BY sequence DESC LIMIT 1", owner, q.ID, out.Items[i].Version+1).Scan(&raw)
			if err == nil {
				var source Source
				if err = json.Unmarshal([]byte(raw), &source); err != nil {
					return HistoryPage{}, err
				}
				out.Items[i].CorrectionSource = &source
			} else if err != sql.ErrNoRows {
				return HistoryPage{}, err
			}
		}
		// An import timestamp is not the date of the original correction. Only
		// expose a local audit time when its provenance matches the correction.
		for i := range out.Items {
			if out.Items[i].CorrectionSource == nil {
				continue
			}
			var stamp string
			err := tx.QueryRowContext(ctx, "SELECT created_at FROM graph_audit WHERE owner=? AND target_id=? AND version=? AND source=? AND action NOT LIKE 'import_%' AND action NOT LIKE 'purge_%' ORDER BY sequence DESC LIMIT 1", owner, q.ID, out.Items[i].Version+1, JSON(out.Items[i].CorrectionSource)).Scan(&stamp)
			if err == nil {
				out.Items[i].ChangedAt = stamp
			} else if err != sql.ErrNoRows {
				return HistoryPage{}, err
			}
		}
		return out, nil
	})
}

func saveEntityAliases(ctx context.Context, tx *sql.Tx, owner, id string, aliases []string) error {
	e, err := sqliteEntity(ctx, tx, owner, id)
	if err != nil {
		return err
	}
	e.Aliases = aliases
	return saveEntityNameIndex(ctx, tx, owner, e)
}
func saveEntityNameIndex(ctx context.Context, tx *sql.Tx, owner string, e Entity) error {
	id := e.ID
	if _, err := tx.ExecContext(ctx, "DELETE FROM entity_aliases WHERE owner=? AND entity_id=?", owner, id); err != nil {
		return err
	}
	// This table is a derived lookup index, not the authoritative alias list.
	aliases := e.Aliases
	aliases = append([]string(nil), aliases...)
	if e.Kind == "person" {
		aliases = append(aliases, fullPersonName(e))
		for _, given := range e.GivenNames {
			aliases = append(aliases, given, strings.TrimSpace(given+" "+e.FamilyName))
		}
	}
	for _, alias := range aliases {
		if alias == "" {
			continue
		}
		if _, err := tx.ExecContext(ctx, "INSERT OR IGNORE INTO entity_aliases(owner,entity_id,name_normalized) VALUES(?,?,?)", owner, id, strings.ToLower(alias)); err != nil {
			return err
		}
	}
	return nil
}

// Large dependency cleanups can be reduced through explicit, repeatable
// history batches instead of requiring manual SQL or deleting whole memories.
func (a *adminBatch) historyChange(c GraphChange) error {
	if c.Limit == 0 {
		c.Limit = 50
	}
	if c.Limit < 1 || c.Limit > 50 || c.BeforeVersion < 0 {
		return Fail("INVALID_INPUT", "Use a history limit of 1–50 and a nonnegative before_version.")
	}
	category := c.Category
	if c.Action == "detach_memory_history" {
		category = "memory"
		if c.EntityID == "" && c.Kind == "" || c.EntityID != "" && !ValidID(c.EntityID) || c.Kind != "" && !validGraphName(c.Kind) {
			return Fail("INVALID_INPUT", "Select entity_id and/or kind to remove only matching historical memory links.")
		}
	}
	var version int64
	var err error
	var table, idColumn string
	switch category {
	case "entity":
		var e Entity
		e, err = sqliteEntity(a.ctx, a.tx, a.owner, c.ID)
		version = e.Version
		table, idColumn = "admin_revisions", "id"
	case "type":
		parts := strings.SplitN(c.ID, ":", 2)
		if len(parts) != 2 {
			return Fail("INVALID_INPUT", "Type history ID is category:name.")
		}
		var d GraphType
		d, err = sqliteGraphType(a.ctx, a.tx, a.owner, parts[0], parts[1])
		version = d.Version
		table, idColumn = "admin_revisions", "id"
	case "memory":
		var r Record
		r, err = sqliteRecord(a.ctx, a.tx, a.owner, c.ID)
		version = r.Version
		table, idColumn = "revisions", "memory_id"
	case "assertion":
		var r Assertion
		r, err = sqliteAssertion(a.ctx, a.tx, a.owner, c.ID)
		version = r.Version
		table, idColumn = "graph_revisions", "assertion_id"
	default:
		return Fail("INVALID_INPUT", "Choose entity, type, memory or assertion history.")
	}
	if err != nil {
		return err
	}
	if version != c.ExpectedVersion {
		return Conflict()
	}
	where := "owner=? AND " + idColumn + "=?"
	args := []any{a.owner, c.ID}
	if table == "admin_revisions" {
		where += " AND category=?"
		args = append(args, category)
	}
	if c.BeforeVersion > 0 {
		where += " AND version<?"
		args = append(args, c.BeforeVersion)
	}
	if c.Action == "detach_memory_history" {
		where += " AND EXISTS(SELECT 1 FROM json_each(payload,'$.entities') e WHERE 1=1"
		if c.EntityID != "" {
			where += " AND json_extract(e.value,'$.id')=?"
			args = append(args, c.EntityID)
		}
		if c.Kind != "" {
			where += " AND json_extract(e.value,'$.kind')=?"
			args = append(args, c.Kind)
		}
		where += ")"
	}
	args = append(args, c.Limit)
	rows, err := a.tx.QueryContext(a.ctx, "SELECT version,payload FROM "+table+" WHERE "+where+" ORDER BY version DESC LIMIT ?", args...)
	if err != nil {
		return err
	}
	type revision struct {
		version int64
		payload string
	}
	revisions := []revision{}
	for rows.Next() {
		var r revision
		if err = rows.Scan(&r.version, &r.payload); err != nil {
			rows.Close()
			return err
		}
		revisions = append(revisions, r)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, prior := range revisions {
		if c.Action == "detach_memory_history" {
			r, err := DecodeRecord(prior.payload)
			if err != nil {
				return err
			}
			r.Entities = slices.DeleteFunc(r.Entities, func(e Entity) bool {
				return (c.EntityID == "" || e.ID == c.EntityID) && (c.Kind == "" || e.Kind == c.Kind)
			})
			if _, err = a.tx.ExecContext(a.ctx, "UPDATE revisions SET payload=? WHERE owner=? AND memory_id=? AND version=?", JSON(r), a.owner, c.ID, prior.version); err != nil {
				return err
			}
		} else {
			query := "DELETE FROM " + table + " WHERE owner=? AND " + idColumn + "=? AND version=?"
			args := []any{a.owner, c.ID, prior.version}
			if table == "admin_revisions" {
				query += " AND category=?"
				args = append(args, category)
			}
			if _, err = a.tx.ExecContext(a.ctx, query, args...); err != nil {
				return err
			}
		}
		// A previously exported unexpurgated version cannot overwrite this choice.
		if _, err = a.tx.ExecContext(a.ctx, "INSERT OR IGNORE INTO graph_tombstones(owner,category,id) VALUES(?,?,?)", a.owner, category+"_history", fmt.Sprintf("%s:%d", c.ID, prior.version)); err != nil {
			return err
		}
		a.impact.HistoryRowsPurged++
	}
	if len(revisions) == 0 {
		return nil
	}
	a.impact.Permanent = true
	if err = a.invalidateReceipts(c.ID); err != nil {
		return err
	}
	if err = a.mark(category, c.ID); err != nil {
		return err
	}
	return a.audit(c.Action, c.ID, version)
}
