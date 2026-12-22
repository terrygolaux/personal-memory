package memory

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func legacyArchiveStore(t *testing.T) *SQLite {
	t.Helper()
	s, err := OpenSQLite(filepath.Join(t.TempDir(), "legacy.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close(context.Background()) })
	ctx := context.Background()
	if _, err = s.writer.ExecContext(ctx, sqliteSchema+sqliteGraphSchema+"CREATE INDEX memory_metadata ON memories(owner,id,created_at,status,time_start,time_end,kind);"); err != nil {
		t.Fatal(err)
	}
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err = migrateGraphAdmin(ctx, tx); err != nil {
		t.Fatal(err)
	}
	if err = migrateGraphServices(ctx, tx); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	return s
}

func TestRemoveArchiveMigrationPreservesFactsHistoryAndBackup(t *testing.T) {
	ctx := context.Background()
	s := legacyArchiveStore(t)
	e := legacyNameEntity(t, s, "owner", "person", "Past identity")
	target := legacyNameEntity(t, s, "owner", "person", "Canonical identity")
	merged := legacyNameEntity(t, s, "owner", "person", "Duplicate identity")
	m, err := Prepare("fact", Write{RequestKey: UUID(), Text: "True historical fact", ValidFrom: "2020", ValidTo: "2021", Source: adminSource, Entities: []Entity{{ID: e.ID, Name: e.Name, Kind: e.Kind, Role: "subject"}}}, time.Now())
	if err == nil {
		_, err = sqliteTransaction(s, ctx, true, func(ctx context.Context, tx *sql.Tx) (bool, error) { return true, insertMemory(ctx, tx, "owner", m) })
	}
	if err != nil {
		t.Fatal(err)
	}
	// Simulate the old persisted lifecycle, including a prior identity snapshot.
	if _, err = s.writer.ExecContext(ctx, `INSERT INTO admin_revisions VALUES(?,'entity',?,1,?);
 UPDATE entities SET status='archived',version=2 WHERE owner=? AND id=?;
 UPDATE entities SET status='archived',merged_into=? WHERE owner=? AND id=?`, "owner", e.ID, JSON(e), "owner", e.ID, target.ID, "owner", merged.ID); err != nil {
		t.Fatal(err)
	}
	if err = s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err = s.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	d, err := s.Entity(ctx, "owner", e.ID, 20, "")
	if err != nil || d.Entity.Status != "active" || d.Entity.Version != 5 || Hash(d.Entity.Source) != Hash(e.Source) {
		t.Fatal("past identity not preserved", err)
	}
	md, err := s.Get(ctx, "owner", m.ID)
	if err != nil || Hash(md.Memory) != Hash(m) {
		t.Fatal("migration changed a fact", err)
	}
	h, err := s.GraphHistory(ctx, "owner", HistoryQuery{Category: "entity", ID: e.ID})
	if err != nil || len(h.Items) != 4 {
		t.Fatal("history lost", err)
	}
	prior, err := decodeTransfer[Entity](h.Items[2].Payload)
	if err != nil || prior.Status != "archived" || prior.Version != 2 {
		t.Fatal("archive snapshot lost", err)
	}
	redirect, err := s.Entity(ctx, "owner", merged.ID, 1, "")
	if err != nil || redirect.Entity.Status != "merged" || redirect.Entity.MergedInto != target.ID {
		t.Fatal("merge target lost", err)
	}
	var columns int
	if err = s.reader.QueryRowContext(ctx, "SELECT count(*) FROM pragma_table_info('entities') WHERE name='status'").Scan(&columns); err != nil || columns != 0 {
		t.Fatal("archive column remains", err)
	}
	var integrity string
	if err = s.reader.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&integrity); err != nil || integrity != "ok" {
		t.Fatal("integrity failed", err)
	}
	rows, err := s.reader.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		t.Fatal(err)
	}
	if rows.Next() {
		t.Fatal("foreign key violation")
	}
	rows.Close()
	backups, err := filepath.Glob(s.path + ".before-graph-admin-*.sqlite")
	if err != nil || len(backups) != 1 {
		t.Fatal("missing pre-upgrade backup", err)
	}
	before, err := OpenSQLite(backups[0])
	if err != nil {
		t.Fatal(err)
	}
	defer before.Close(ctx)
	var status string
	if err = before.reader.QueryRowContext(ctx, "SELECT status FROM entities WHERE owner=? AND id=?", "owner", e.ID).Scan(&status); err != nil || status != "archived" {
		t.Fatal("backup is not pre-upgrade", err)
	}
	if err = s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	again, _ := filepath.Glob(s.path + ".before-graph-admin-*.sqlite")
	if len(again) != 1 {
		t.Fatal("migration repeated")
	}
	// New exports still carry the untouched old archived snapshots.
	restored := sqliteTestStore(t, filepath.Join(t.TempDir(), "restored.sqlite"))
	entries := exportAll(t, s, "owner")
	session, err := restored.BeginGraphImport(ctx, "target", ImportStart{RequestKey: UUID(), Source: adminSource})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = restored.StageGraphImport(ctx, "target", ImportChunk{SessionID: session.SessionID, Entries: entries}); err != nil {
		t.Fatal(err)
	}
	if _, err = restored.CommitGraphImport(ctx, "target", ImportCommit{SessionID: session.SessionID, RequestKey: UUID()}); err != nil {
		t.Fatal(err)
	}
	if Hash(entries) != Hash(exportAll(t, restored, "target")) {
		t.Fatal("migration history transfer changed")
	}
}

func TestRemoveArchiveMigrationRollsBackAndRequiresAvailableKinds(t *testing.T) {
	ctx := context.Background()
	s := legacyArchiveStore(t)
	graphType(t, s, "owner", GraphType{Category: "entity", Name: "mission", Description: "Past mission"})
	e := legacyNameEntity(t, s, "owner", "mission", "Past mission")
	if _, err := s.writer.ExecContext(ctx, `UPDATE entities SET status='archived' WHERE owner=? AND id=?;
 UPDATE graph_types SET status='retired' WHERE owner=? AND category='entity' AND name='mission'`, "owner", e.ID, "owner"); err != nil {
		t.Fatal(err)
	}
	err := s.Migrate(ctx)
	requireCode(t, err, "MIGRATION_REQUIRES_TYPE_RESTORE")
	var version int
	if err = s.reader.QueryRowContext(ctx, "SELECT max(version) FROM graph_migrations").Scan(&version); err != nil || version != 3 {
		t.Fatal("partial upgrade", err)
	}
	// Force a DDL failure after history/version changes and check atomic rollback.
	if _, err = s.writer.ExecContext(ctx, `UPDATE graph_types SET status='active' WHERE name='mission';
 CREATE TRIGGER fail_drop_status AFTER UPDATE ON entities WHEN new.status='archived' BEGIN SELECT 1; END;`); err != nil {
		t.Fatal(err)
	}
	if err = s.Migrate(ctx); err == nil {
		t.Fatal("injected DDL failure accepted")
	}
	var revisions int
	if err = s.reader.QueryRowContext(ctx, "SELECT version FROM entities WHERE owner=? AND id=?", "owner", e.ID).Scan(&version); err != nil || version != 1 {
		t.Fatal("partial entity migration", err)
	}
	if err = s.reader.QueryRowContext(ctx, "SELECT count(*) FROM admin_revisions").Scan(&revisions); err != nil || revisions != 0 {
		t.Fatal("partial history migration", err)
	}
	if _, err = s.writer.ExecContext(ctx, "DROP TRIGGER fail_drop_status"); err != nil {
		t.Fatal(err)
	}
	if err = s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestLegacyArchiveImportAndPurgeMergeRedirectionSafety(t *testing.T) {
	ctx := context.Background()
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "memory.sqlite"))
	e := Entity{ID: UUID(), Name: "Legacy archive", Kind: "person", Version: 1, Status: "archived", Source: &adminSource}
	entry := GraphTransferEntry{FormatVersion: 1, Category: "entity", ID: e.ID, Version: 1, Payload: e}
	_, err := s.PlanGraphChanges(ctx, "owner", ChangeSet{Source: adminSource, Changes: []GraphChange{{Action: "import_object", Import: &entry}}})
	requireCode(t, err, "LEGACY_ARCHIVE")
	a := adminEntity(t, s, "owner", "person", "Duplicate")
	b := adminEntity(t, s, "owner", "person", "Canonical")
	adminApply(t, s, "owner", GraphChange{Action: "merge_entity", ID: a.ID, TargetID: b.ID, ExpectedVersion: 1})
	_, err = s.PlanGraphChanges(ctx, "owner", ChangeSet{Source: adminSource, Changes: []GraphChange{{Action: "purge_entity", ID: b.ID, ExpectedVersion: 1}}})
	requireCode(t, err, "ENTITY_REFERENCED")
	adminApply(t, s, "owner", GraphChange{Action: "purge_entity", ID: b.ID, ExpectedVersion: 1, Cascade: true})
	all, err := s.Entities(ctx, "owner", EntityQuery{})
	if err != nil || len(all.Items) != 0 {
		t.Fatal("purge revived a duplicate", err)
	}
}

func TestRetireKindAfterExplicitMigrationKeepsTrueFacts(t *testing.T) {
	ctx := context.Background()
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "memory.sqlite"))
	graphType(t, s, "owner", GraphType{Category: "entity", Name: "mission", Description: "Mission"})
	graphType(t, s, "owner", GraphType{Category: "attribute", Name: "ALLOCATION", Description: "Allocation", SubjectKinds: []string{"mission"}, ValueType: "number"})
	e := adminEntity(t, s, "owner", "mission", "Past mission")
	a, err := s.RememberAssertion(ctx, "owner", AssertionWrite{RequestKey: UUID(), Kind: "attribute", Type: "ALLOCATION", SubjectID: e.ID, Value: 50.0, ValidFrom: "2020", ValidTo: "2021", Source: adminSource})
	if err != nil {
		t.Fatal(err)
	}
	m, err := s.Remember(ctx, "owner", "fact", Write{RequestKey: UUID(), Text: "True past mission", Source: adminSource, Entities: []Entity{{ID: e.ID, Kind: e.Kind, Name: e.Name, Role: "subject"}}})
	if err != nil {
		t.Fatal(err)
	}
	definition := GraphType{Category: "attribute", Name: "ALLOCATION", Description: "Allocation", SubjectKinds: []string{"project"}, ValueType: "number"}
	adminApply(t, s, "owner",
		GraphChange{Action: "retire_type", Category: "entity", Name: "mission", ExpectedVersion: 1},
		GraphChange{Action: "update_entity", ID: e.ID, Kind: "project", ExpectedVersion: 1},
		GraphChange{Action: "revise_type", Category: "attribute", Name: "ALLOCATION", Definition: &definition, ExpectedVersion: 1})
	ad, err := s.GetAssertion(ctx, "owner", a.ID)
	if err != nil || Hash(ad.Assertion) != Hash(a) {
		t.Fatal("schema retirement changed true evidence", err)
	}
	md, err := s.Get(ctx, "owner", m.ID)
	if err != nil || md.Memory.Version != m.Version || len(md.Memory.Entities) != 1 || md.Memory.Entities[0].Kind != "project" || md.Memory.Text != m.Text || Hash(md.Memory.Source) != Hash(m.Source) {
		t.Fatal("schema retirement hid a memory", err)
	}
	all, err := s.Entities(ctx, "owner", EntityQuery{})
	if err != nil || len(all.Items) != 1 || all.Items[0].ID != e.ID {
		t.Fatal("identity disappeared", err)
	}
}

func TestPurgeKindWithMergeRedirectionsDoesNotReviveDuplicates(t *testing.T) {
	ctx := context.Background()
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "memory.sqlite"))
	graphType(t, s, "owner", GraphType{Category: "entity", Name: "mission", Description: "Mission"})
	a := adminEntity(t, s, "owner", "mission", "A")
	b := adminEntity(t, s, "owner", "mission", "B")
	adminApply(t, s, "owner", GraphChange{Action: "merge_entity", ID: a.ID, TargetID: b.ID, ExpectedVersion: 1})
	adminApply(t, s, "owner", GraphChange{Action: "purge_type", Category: "entity", Name: "mission", ExpectedVersion: 1, Cascade: true})
	all, err := s.Entities(ctx, "owner", EntityQuery{})
	if err != nil || len(all.Items) != 0 {
		t.Fatal("type purge left identities", err)
	}
}

func legacyNameEntity(t *testing.T, s *SQLite, owner, kind, name string) Entity {
	t.Helper()
	e := Entity{ID: UUID(), Name: name, Kind: kind, Role: "subject", Version: 1, Status: "active", Source: &adminSource}
	if _, err := s.writer.ExecContext(context.Background(), "INSERT INTO entities(owner,id,name,name_normalized,kind,source,managed) VALUES(?,?,?,?,?,?,1)", owner, e.ID, name, strings.ToLower(name), kind, JSON(e.Source)); err != nil {
		t.Fatal(err)
	}
	return e
}
