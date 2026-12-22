package memory

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

const serviceSchema = `
DROP TRIGGER memory_update;
CREATE TRIGGER memory_update AFTER UPDATE OF text,entity_keys,owner_key ON memories BEGIN
 INSERT INTO memory_fts(memory_fts,rowid,text,entity_keys,owner_key) VALUES('delete',old.rowid,old.text,old.entity_keys,old.owner_key);
 INSERT INTO memory_fts(rowid,text,entity_keys,owner_key) VALUES(new.rowid,new.text,new.entity_keys,new.owner_key);
END;
ALTER TABLE graph_audit ADD COLUMN source TEXT CHECK(source IS NULL OR json_valid(source));
CREATE TABLE graph_plans(owner TEXT NOT NULL,id TEXT NOT NULL,expires_at TEXT NOT NULL,payload TEXT NOT NULL,dependencies TEXT NOT NULL,applied_key TEXT NOT NULL DEFAULT '',
 PRIMARY KEY(owner,id)) WITHOUT ROWID;
CREATE INDEX graph_plan_expiry ON graph_plans(expires_at);
CREATE TABLE graph_exports(owner TEXT NOT NULL,id TEXT NOT NULL,expires_at TEXT NOT NULL,revision INTEGER NOT NULL,PRIMARY KEY(owner,id)) WITHOUT ROWID;
CREATE TABLE graph_export_entries(owner TEXT NOT NULL,session_id TEXT NOT NULL,position INTEGER NOT NULL,payload TEXT NOT NULL,
 PRIMARY KEY(owner,session_id,position),FOREIGN KEY(owner,session_id) REFERENCES graph_exports(owner,id) ON DELETE CASCADE) WITHOUT ROWID;
CREATE TABLE graph_imports(owner TEXT NOT NULL,id TEXT NOT NULL,request_key TEXT NOT NULL,expires_at TEXT NOT NULL,source TEXT NOT NULL,status TEXT NOT NULL DEFAULT 'staging',
 PRIMARY KEY(owner,id),UNIQUE(owner,request_key)) WITHOUT ROWID;
CREATE TABLE graph_import_entries(owner TEXT NOT NULL,session_id TEXT NOT NULL,category TEXT NOT NULL,id TEXT NOT NULL,version INTEGER NOT NULL,payload TEXT NOT NULL,sort_key TEXT NOT NULL,processed INTEGER NOT NULL DEFAULT 0,
 PRIMARY KEY(owner,session_id,category,id,version),FOREIGN KEY(owner,session_id) REFERENCES graph_imports(owner,id) ON DELETE CASCADE) WITHOUT ROWID;
CREATE INDEX import_order ON graph_import_entries(owner,session_id,processed,sort_key);
INSERT INTO graph_migrations VALUES(3,strftime('%Y-%m-%dT%H:%M:%fZ','now'));
`

type dependency struct {
	Clock    int64  `json:"clock"`
	Category string `json:"category"`
	ID       string `json:"id"`
	Hash     string `json:"hash"`
}
type readTracker struct {
	Tx      *sql.Tx
	Owner   string
	Err     error
	Items   map[string]dependency
	Created map[string]bool
}
type trackerKey struct{}

func trackRead(ctx context.Context, category, id string, v any) {
	tracker, _ := ctx.Value(trackerKey{}).(*readTracker)
	if tracker == nil {
		return
	}
	key := category + ":" + id
	if tracker.Created[key] {
		return
	}
	if _, ok := tracker.Items[key]; ok {
		return
	}
	clock, err := objectClock(ctx, tracker.Tx, tracker.Owner, category, id)
	if err != nil {
		tracker.Err = err
		return
	}
	tracker.Items[key] = dependency{Category: category, ID: id, Hash: canonicalHash(v), Clock: clock}
}
func newTracker(c ChangeSet) *readTracker {
	r := &readTracker{Items: map[string]dependency{}, Created: map[string]bool{}}
	for _, v := range c.Changes {
		if strings.HasPrefix(v.Action, "create_") {
			r.Created[strings.TrimPrefix(v.Action, "create_")+":"+v.ID] = true
		}
		if v.Action == "define_type" {
			r.Created["type:"+v.Category+":"+v.Name] = true
		}
		if v.Action == "import_object" && v.Import != nil && !strings.HasSuffix(v.Import.Category, "_history") {
			r.Created[v.Import.Category+":"+v.Import.ID] = true
		}
	}
	return r
}
func expireServices(ctx context.Context, tx *sql.Tx, owner string) error {
	now := time.Now().UTC().Format(time.RFC3339Nano)
	for _, table := range []string{"graph_plans", "graph_exports", "graph_imports"} {
		if _, err := tx.ExecContext(ctx, "DELETE FROM "+table+" WHERE owner=? AND expires_at<?", owner, now); err != nil {
			return err
		}
	}
	return nil
}
func (s *SQLite) applyStoredPlan(ctx context.Context, owner string, w ApplyGraphPlan) (GraphApplied, error) {
	if !ValidID(w.RequestKey) || !ValidID(w.PlanID) || w.Plan.Digest != "" {
		return GraphApplied{}, Fail("INVALID_PLAN", "Supply plan_id and request_key only.")
	}
	hash := canonicalHash(struct{ Operation, PlanID string }{"apply_stored_graph_plan", w.PlanID})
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
		var raw, expires, deps, appliedKey string
		err = tx.QueryRowContext(ctx, "SELECT payload,expires_at,dependencies,applied_key FROM graph_plans WHERE owner=? AND id=?", owner, w.PlanID).Scan(&raw, &expires, &deps, &appliedKey)
		if errors.Is(err, sql.ErrNoRows) {
			return GraphApplied{}, Fail("PLAN_NOT_FOUND", "Plan is absent or expired; request a new preview.")
		}
		if err != nil {
			return GraphApplied{}, err
		}
		if appliedKey != "" {
			return GraphApplied{}, Fail("PLAN_APPLIED", "This plan has already been applied; retry its original request_key.")
		}
		expiration, err := time.Parse(time.RFC3339Nano, expires)
		if err != nil {
			return GraphApplied{}, err
		}
		if !time.Now().Before(expiration) {
			return GraphApplied{}, Fail("PLAN_EXPIRED", "Request a new preview.")
		}
		var plan GraphPlan
		var dependencies []dependency
		if err = decodeGraphJSON([]byte(raw), &plan); err != nil {
			return GraphApplied{}, err
		}
		if err = json.Unmarshal([]byte(deps), &dependencies); err != nil {
			return GraphApplied{}, err
		}
		for _, dep := range dependencies {
			current, readErr := graphObject(ctx, tx, owner, dep.Category, dep.ID)
			clock, clockErr := objectClock(ctx, tx, owner, dep.Category, dep.ID)
			if clockErr != nil {
				return GraphApplied{}, clockErr
			}
			if readErr != nil || clock != dep.Clock || canonicalHash(current) != dep.Hash {
				return GraphApplied{}, &Error{Code: "STALE_PLAN", Message: "A dependency changed; request a new preview.", Details: map[string]any{"category": dep.Category, "id": dep.ID}}
			}
		}
		impact, err := executeChanges(ctx, tx, owner, plan.ChangeSet, w.RequestKey)
		if err != nil {
			return GraphApplied{}, err
		}
		if canonicalHash(impact) != canonicalHash(plan.Impact) {
			return GraphApplied{}, Fail("STALE_PLAN", "The dependency impact changed; request a new preview.")
		}
		revision, err := graphClock(ctx, tx, owner)
		if err != nil {
			return GraphApplied{}, err
		}
		out := boundedApplied(revision, impact)
		if _, err = tx.ExecContext(ctx, "UPDATE graph_plans SET applied_key=? WHERE owner=? AND id=?", w.RequestKey, owner, w.PlanID); err != nil {
			return GraphApplied{}, err
		}
		if err = sqliteSaveReceipt(ctx, tx, owner, w.RequestKey, hash, "admin:"+w.RequestKey, out); err != nil {
			return GraphApplied{}, err
		}
		return out, nil
	})
}

type PlanQuery struct {
	Offset int    `json:"offset,omitempty"`
	Limit  int    `json:"limit,omitempty"`
	PlanID string `json:"plan_id"`
}

func (s *SQLite) GetGraphPlan(ctx context.Context, owner string, q PlanQuery) (GraphPlan, error) {
	if !validPlanQuery(q) {
		return GraphPlan{}, Fail("INVALID_QUERY", "Supply a plan UUID.")
	}
	return sqliteTransaction(s, ctx, false, func(ctx context.Context, tx *sql.Tx) (GraphPlan, error) {
		var raw string
		err := tx.QueryRowContext(ctx, "SELECT payload FROM graph_plans WHERE owner=? AND id=? AND expires_at>?", owner, q.PlanID, time.Now().UTC().Format(time.RFC3339Nano)).Scan(&raw)
		if errors.Is(err, sql.ErrNoRows) {
			return GraphPlan{}, Fail("PLAN_NOT_FOUND", "Plan is absent or expired.")
		}
		var out GraphPlan
		if err == nil {
			err = decodeGraphJSON([]byte(raw), &out)
		}
		return out, err
	})
}

func migrateGraphServices(ctx context.Context, tx *sql.Tx) error {
	if _, err := tx.ExecContext(ctx, serviceSchema); err != nil {
		return err
	}
	if _, err := tx.ExecContext(ctx, "CREATE TABLE graph_object_clock(owner TEXT NOT NULL,category TEXT NOT NULL,id TEXT NOT NULL,version INTEGER NOT NULL,PRIMARY KEY(owner,category,id)) WITHOUT ROWID"); err != nil {
		return err
	}
	for _, table := range []struct{ Name, Category, ID string }{
		{"entities", "'entity'", "id"}, {"memories", "'memory'", "id"}, {"graph_assertions", "'assertion'", "id"},
		{"graph_types", "'type'", "category||':'||%s.name"}, {"revisions", "'memory'", "memory_id"}, {"graph_revisions", "'assertion'", "assertion_id"}, {"admin_revisions", "%s.category", "id"},
	} {
		for _, operation := range []string{"INSERT", "UPDATE", "DELETE"} {
			row := "new"
			if operation == "DELETE" {
				row = "old"
			}
			category := table.Category
			if strings.Contains(category, "%s") {
				category = fmt.Sprintf(category, row)
			}
			id := row + "." + table.ID
			if strings.Contains(id, "%s") {
				id = fmt.Sprintf(id, row)
			}
			statement := fmt.Sprintf(`CREATE TRIGGER object_clock_%s_%s AFTER %s ON %s BEGIN
 INSERT INTO graph_object_clock(owner,category,id,version) VALUES(%s.owner,%s,%s,1)
 ON CONFLICT(owner,category,id) DO UPDATE SET version=version+1; END;`, table.Name, operation, operation, table.Name, row, category, id)
			if _, err := tx.ExecContext(ctx, statement); err != nil {
				return err
			}
		}
	}
	return nil
}
func objectClock(ctx context.Context, tx *sql.Tx, owner, category, id string) (int64, error) {
	var v int64
	err := tx.QueryRowContext(ctx, "SELECT coalesce((SELECT version FROM graph_object_clock WHERE owner=? AND category=? AND id=?),0)", owner, category, id).Scan(&v)
	return v, err
}
func checkSessionLimit(ctx context.Context, tx *sql.Tx, table, owner string) error {
	var n int
	if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM "+table+" WHERE owner=?", owner).Scan(&n); err != nil {
		return err
	}
	if n >= 8 {
		return Fail("SESSION_LIMIT", "Cancel an existing transfer or wait for its one-hour expiry before starting another.")
	}
	return nil
}

// Persisted graph payloads contain opaque scalar values. Decode numbers without
// a float64 round trip so plans, receipts and historical evidence stay exact.
func decodeGraphJSON(raw []byte, value any) error {
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.UseNumber()
	return decoder.Decode(value)
}
