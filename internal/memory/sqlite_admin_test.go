package memory

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

var adminSource = Source{OriginalText: "Fictional graph administration requested for tests"}

func adminPlan(t *testing.T, s *SQLite, owner string, changes ...GraphChange) GraphPlan {
	t.Helper()
	p, err := s.PlanGraphChanges(context.Background(), owner, ChangeSet{Changes: changes, Source: adminSource})
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	return p
}
func adminApply(t *testing.T, s *SQLite, owner string, changes ...GraphChange) GraphApplied {
	t.Helper()
	p := adminPlan(t, s, owner, changes...)
	r, err := s.ApplyGraphChanges(context.Background(), owner, ApplyGraphPlan{RequestKey: UUID(), Plan: p})
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	return r
}
func adminEntity(t *testing.T, s *SQLite, owner, kind, name string) Entity {
	t.Helper()
	p := adminPlan(t, s, owner, GraphChange{Action: "create_entity", Kind: kind, Name: name})
	if _, err := s.ApplyGraphChanges(context.Background(), owner, ApplyGraphPlan{RequestKey: UUID(), Plan: p}); err != nil {
		t.Fatal(err)
	}
	d, err := s.Entity(context.Background(), owner, p.ChangeSet.Changes[0].ID, 1, "")
	if err != nil {
		t.Fatal(err)
	}
	return d.Entity
}
func adminClock(t *testing.T, s *SQLite, owner string) int64 {
	t.Helper()
	r, err := sqliteTransaction(s, context.Background(), false, func(ctx context.Context, tx *sql.Tx) (int64, error) { return graphClock(ctx, tx, owner) })
	if err != nil {
		t.Fatal(err)
	}
	return r
}
func requireCode(t *testing.T, err error, code string) {
	t.Helper()
	if err == nil || Code(err) != code {
		t.Fatalf("want %s, got %v", code, err)
	}
}

func TestAdminPastFactsRemainAvailable(t *testing.T) {
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "memory.sqlite"))
	ctx := context.Background()
	graphType(t, s, "owner", GraphType{Category: "entity", Name: "mission", Description: "Historical mission"})
	graphType(t, s, "owner", GraphType{Category: "attribute", Name: "ALLOCATION", Description: "Historical allocation", SubjectKinds: []string{"mission"}, ValueType: "number"})
	e := adminEntity(t, s, "owner", "mission", "Completed mission")
	a, err := s.RememberAssertion(ctx, "owner", AssertionWrite{RequestKey: UUID(), Kind: "attribute", Type: "ALLOCATION", SubjectID: e.ID, Value: 50.0, ValidFrom: "2020", ValidTo: "2021", Source: adminSource})
	if err != nil {
		t.Fatal(err)
	}
	m, err := s.Remember(ctx, "owner", "fact", Write{RequestKey: UUID(), Text: "True historical mission", ValidFrom: "2020", ValidTo: "2021", Source: adminSource, Entities: []Entity{{ID: e.ID, Name: e.Name, Kind: e.Kind, Role: "subject"}}})
	if err != nil {
		t.Fatal(err)
	}
	before := adminClock(t, s, "owner")
	for _, c := range []GraphChange{
		{Action: "archive_entity", ID: e.ID, ExpectedVersion: 1},
		{Action: "restore_entity", ID: e.ID, ExpectedVersion: 1},
		{Action: "retire_type", Category: "entity", Name: "mission", ExpectedVersion: 1, Cascade: true},
		{Action: "retire_type", Category: "attribute", Name: "ALLOCATION", ExpectedVersion: 1, Cascade: true},
	} {
		_, err := s.PlanGraphChanges(ctx, "owner", ChangeSet{Source: adminSource, Changes: []GraphChange{c}})
		requireCode(t, err, "INVALID_INPUT")
	}
	_, err = s.PlanGraphChanges(ctx, "owner", ChangeSet{Source: adminSource, Changes: []GraphChange{{Action: "retire_type", Category: "entity", Name: "mission", ExpectedVersion: 1}}})
	requireCode(t, err, "TYPE_REFERENCED")
	_, err = s.PlanGraphChanges(ctx, "owner", ChangeSet{Source: adminSource, Changes: []GraphChange{{Action: "retire_type", Category: "attribute", Name: "ALLOCATION", ExpectedVersion: 1}}})
	if err == nil {
		t.Fatal("retirement hid a true fact")
	}
	if adminClock(t, s, "owner") != before {
		t.Fatal("rejected retirement mutated the graph")
	}
	entities, err := s.Entities(ctx, "owner", EntityQuery{Kind: "mission"})
	if err != nil || len(entities.Items) != 1 {
		t.Fatal("past identity hidden", err)
	}
	detail, err := s.GetAssertion(ctx, "owner", a.ID)
	if err != nil || Hash(detail.Assertion) != Hash(a) {
		t.Fatal("true past fact changed", err)
	}
	memory, err := s.Get(ctx, "owner", m.ID)
	if err != nil || Hash(memory.Memory) != Hash(m) {
		t.Fatal("historical memory changed", err)
	}
}

func TestAdminStaleTamperedIsolatedAndReplay(t *testing.T) {
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "memory.sqlite"))
	ctx := context.Background()
	p := adminPlan(t, s, "owner", GraphChange{Action: "create_entity", Kind: "person", Name: "Fictional"})
	w := ApplyGraphPlan{RequestKey: UUID(), Plan: p}
	_, err := s.ApplyGraphChanges(ctx, "other", w)
	requireCode(t, err, "INVALID_PLAN")
	tampered := w
	tampered.Plan.Impact.Entities++
	_, err = s.ApplyGraphChanges(ctx, "owner", tampered)
	requireCode(t, err, "INVALID_PLAN")
	_, err = s.Remember(ctx, "other", "fact", Write{RequestKey: UUID(), Text: "Other owner", Source: adminSource})
	if err != nil {
		t.Fatal(err)
	}
	applied, err := s.ApplyGraphChanges(ctx, "owner", w)
	if err != nil {
		t.Fatal(err)
	}
	replay, err := s.ApplyGraphChanges(ctx, "owner", w)
	if err != nil || Hash(replay) != Hash(applied) {
		t.Fatal("replay differs", err)
	}
	p = adminPlan(t, s, "owner", GraphChange{Action: "create_entity", Kind: "person", Name: "Second fictional"})
	_, err = s.Remember(ctx, "owner", "fact", Write{RequestKey: UUID(), Text: "Concurrent write", Source: adminSource})
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.ApplyGraphChanges(ctx, "owner", ApplyGraphPlan{RequestKey: UUID(), Plan: p})
	requireCode(t, err, "STALE_PLAN")
	all, _ := s.Entities(ctx, "owner", EntityQuery{})
	if len(all.Items) != 1 {
		t.Fatal("stale plan partially applied")
	}
	// Reusing a successful key with a different valid plan fails before mutation.
	p = adminPlan(t, s, "owner", GraphChange{Action: "create_entity", Kind: "person", Name: "Third fictional"})
	_, err = s.ApplyGraphChanges(ctx, "owner", ApplyGraphPlan{RequestKey: w.RequestKey, Plan: p})
	requireCode(t, err, "IDEMPOTENCY_CONFLICT")
}

func TestAdminMergeAndRenamePreserveHistory(t *testing.T) {
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "memory.sqlite"))
	ctx := context.Background()
	owner := "owner"
	a := adminEntity(t, s, owner, "person", "Fictional A")
	b := adminEntity(t, s, owner, "person", "Fictional B")
	w := Write{RequestKey: UUID(), Text: "Exact original text", ValidFrom: "2026-10", Source: Source{OriginalText: "Exact original source"}, Entities: []Entity{{ID: a.ID, Name: a.Name, Kind: a.Kind, Role: "participant"}, {ID: b.ID, Name: b.Name, Kind: b.Kind, Role: "subject"}}}
	memory, err := s.Remember(ctx, owner, "fact", w)
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.PlanGraphChanges(ctx, owner, ChangeSet{Source: adminSource, Changes: []GraphChange{{Action: "archive_entity", ID: a.ID, ExpectedVersion: 1}}})
	requireCode(t, err, "INVALID_INPUT")
	adminApply(t, s, owner, GraphChange{Action: "merge_entity", ID: a.ID, TargetID: b.ID, ExpectedVersion: 1})
	d, _ := s.Get(ctx, owner, memory.ID)
	if len(d.Memory.Entities) != 1 || d.Memory.Entities[0].Role != "subject" || Hash(d.Memory.Source) != Hash(w.Source) || d.Memory.Text != w.Text || d.Memory.ValidFrom != w.ValidFrom || len(d.History) != 1 {
		t.Fatal("merge lost content or target role")
	}
	ad, _ := s.Entity(ctx, owner, a.ID, 1, "")
	if ad.Entity.MergedInto != b.ID || ad.Entity.Status != "merged" {
		t.Fatal("merge identity not retained")
	}
	// A real memory correction remains independently versioned.
	w.Text = "Corrected original text"
	if _, err = s.Revise(ctx, owner, Revision{RequestKey: UUID(), ID: memory.ID, ExpectedVersion: 2, Text: w.Text, Source: w.Source}); err != nil {
		t.Fatal(err)
	}
	aliases := []string{"Former name"}
	adminApply(t, s, owner, GraphChange{Action: "update_entity", ID: b.ID, ExpectedVersion: 1, GivenNames: testGivenNames("Renamed fictional B"), Aliases: &aliases})
	d, _ = s.Get(ctx, owner, memory.ID)
	if d.Memory.Entities[0].Name != "Renamed fictional B" || d.Memory.Version != 3 || Hash(d.Memory.Source) != Hash(w.Source) {
		t.Fatal("rename failed")
	}
	h, err := s.GraphHistory(ctx, owner, HistoryQuery{Category: "memory", ID: memory.ID, Limit: 1})
	if err != nil || len(h.Items) != 1 || h.Items[0].Version != 1 || h.NextBeforeVersion != 0 {
		t.Fatal("history pagination failed", err)
	}
	_, err = s.GraphHistory(ctx, "other", HistoryQuery{Category: "entity", ID: b.ID})
	requireCode(t, err, "NOT_FOUND")
	// Aliases, canonical links and correction source remain inspectable.
	bd, _ := s.Entity(ctx, owner, b.ID, 1, "")
	if !slices.Contains(bd.Entity.Aliases, "Former name") || bd.Entity.Source == nil {
		t.Fatal("entity metadata lost")
	}
	all, err := s.Entities(ctx, owner, EntityQuery{})
	if err != nil || len(all.Items) != 2 {
		t.Fatal("merge redirection hidden", err)
	}
	for _, change := range []GraphChange{
		{Action: "update_entity", ID: a.ID, Name: "Cannot edit redirection", ExpectedVersion: 2},
		{Action: "merge_entity", ID: a.ID, TargetID: b.ID, ExpectedVersion: 2},
	} {
		_, err := s.PlanGraphChanges(ctx, owner, ChangeSet{Source: adminSource, Changes: []GraphChange{change}})
		requireCode(t, err, "ENTITY_MERGED")
	}

}

func TestAdminMergedIdentityCannotReceiveNewFacts(t *testing.T) {
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "memory.sqlite"))
	ctx := context.Background()
	graphType(t, s, "owner", GraphType{Category: "attribute", Name: "ENABLED", Description: "Enabled", SubjectKinds: []string{"person"}, ValueType: "boolean"})
	e := adminEntity(t, s, "owner", "person", "Source")
	target := adminEntity(t, s, "owner", "person", "Target")
	adminApply(t, s, "owner", GraphChange{Action: "merge_entity", ID: e.ID, TargetID: target.ID, ExpectedVersion: 1})
	_, err := s.Remember(ctx, "owner", "fact", Write{RequestKey: UUID(), Text: "Evidence", Source: adminSource, Entities: []Entity{{ID: e.ID, Name: e.Name, Kind: e.Kind, Role: "subject"}}})
	requireCode(t, err, "ENTITY_MERGED")
	_, err = s.RememberAssertion(ctx, "owner", AssertionWrite{RequestKey: UUID(), Kind: "attribute", Type: "ENABLED", SubjectID: e.ID, Value: true, Source: adminSource})
	requireCode(t, err, "ENTITY_MERGED")
	h, err := s.GraphHistory(ctx, "owner", HistoryQuery{Category: "entity", ID: e.ID})
	if err != nil || len(h.Items) != 1 {
		t.Fatal("source history lost", err)
	}
}

func TestAdminAtomicTypeMigrationAndRollback(t *testing.T) {
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "memory.sqlite"))
	ctx := context.Background()
	owner := "owner"
	graphType(t, s, owner, GraphType{Category: "entity", Name: "animal", Description: "Fictional animal"})
	graphType(t, s, owner, GraphType{Category: "attribute", Name: "AGE", Description: "Age", SubjectKinds: []string{"person"}, ValueType: "number"})
	e := adminEntity(t, s, owner, "person", "Fictional")
	a, err := s.RememberAssertion(ctx, owner, AssertionWrite{RequestKey: UUID(), Kind: "attribute", Type: "AGE", SubjectID: e.ID, Value: 10.0, Source: adminSource})
	if err != nil {
		t.Fatal(err)
	}
	before := adminClock(t, s, owner)
	_, err = s.PlanGraphChanges(ctx, owner, ChangeSet{Source: adminSource, Changes: []GraphChange{{Action: "update_entity", ID: e.ID, ExpectedVersion: 1, Kind: "animal"}}})
	requireCode(t, err, "INVALID_GRAPH")
	if adminClock(t, s, owner) != before {
		t.Fatal("failed preview changed clock")
	}
	def := GraphType{Category: "attribute", Name: "AGE", Description: "Age", SubjectKinds: []string{"animal"}, ValueType: "number"}
	adminApply(t, s, owner, GraphChange{Action: "update_entity", ID: e.ID, ExpectedVersion: 1, Kind: "animal"}, GraphChange{Action: "revise_type", Category: "attribute", Name: "AGE", ExpectedVersion: 1, Definition: &def})
	d, _ := s.GetAssertion(ctx, owner, a.ID)
	if d.Assertion.Version != 1 {
		t.Fatal("retype needlessly rewrote evidence")
	}
	history, err := s.GraphHistory(ctx, owner, HistoryQuery{Category: "type", ID: "attribute:AGE"})
	if err != nil || len(history.Items) != 1 {
		t.Fatal("type history lost")
	}
}

func TestAdminConcurrentPlansSerialize(t *testing.T) {
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "memory.sqlite"))
	ctx := context.Background()
	e := adminEntity(t, s, "owner", "person", "Fictional")
	p := adminPlan(t, s, "owner", GraphChange{Action: "update_entity", ID: e.ID, ExpectedVersion: 1, GivenNames: testGivenNames("Renamed")})
	var wg sync.WaitGroup
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, err := s.ApplyGraphChanges(ctx, "owner", ApplyGraphPlan{RequestKey: UUID(), Plan: p})
			results <- err
		}()
	}
	wg.Wait()
	close(results)
	success, stale := 0, 0
	for err := range results {
		if err == nil {
			success++
		} else if Code(err) == "STALE_PLAN" {
			stale++
		} else {
			t.Fatal(err)
		}
	}
	if success != 1 || stale != 1 {
		t.Fatal("concurrent plans not serialized")
	}
}

func TestAdminPurgeIncludesHistoricalContextAndReceipts(t *testing.T) {
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "memory.sqlite"))
	ctx := context.Background()
	owner := "owner"
	graphType(t, s, owner, GraphType{Category: "relation", Name: "KNOWS", Description: "Fictional relation", SubjectKinds: []string{"person"}, ObjectKinds: []string{"person"}})
	a := adminEntity(t, s, owner, "person", "Fictional A")
	b := adminEntity(t, s, owner, "person", "Fictional B")
	contextEntity := adminEntity(t, s, owner, "place", "Fictional context")
	mw := Write{RequestKey: UUID(), Text: "Preserve text and dates", ValidFrom: "2026", Source: Source{OriginalText: "Preserve source"}, Entities: []Entity{{ID: contextEntity.ID, Kind: contextEntity.Kind, Name: contextEntity.Name, Role: "place"}}}
	m, err := s.Remember(ctx, owner, "fact", mw)
	if err != nil {
		t.Fatal(err)
	}
	adminApply(t, s, owner, GraphChange{Action: "retarget_memory", ID: m.ID, ExpectedVersion: 1, EntityID: contextEntity.ID})
	aw := AssertionWrite{RequestKey: UUID(), Kind: "relation", Type: "KNOWS", SubjectID: a.ID, ObjectID: b.ID, ContextID: contextEntity.ID, Source: Source{OriginalText: "Private historical context"}}
	assertion, err := s.RememberAssertion(ctx, owner, aw)
	if err != nil {
		t.Fatal(err)
	}
	// Only an old assertion revision and an old memory revision reference the
	// selected context when purging. Current-row-only discovery would miss both.
	adminApply(t, s, owner, GraphChange{Action: "retarget_assertion", ID: assertion.ID, ExpectedVersion: 1, Endpoint: "context"})
	c := GraphChange{Action: "purge_entity", ID: contextEntity.ID, ExpectedVersion: 1}
	_, err = s.PlanGraphChanges(ctx, owner, ChangeSet{Source: adminSource, Changes: []GraphChange{c}})
	requireCode(t, err, "ENTITY_REFERENCED")
	c.Cascade = true
	_, err = s.PlanGraphChanges(ctx, owner, ChangeSet{Source: adminSource, Changes: []GraphChange{c}})
	requireCode(t, err, "ENTITY_REFERENCED")
	c.DetachMemories = true
	p := adminPlan(t, s, owner, c)
	if !p.Impact.Permanent || p.Impact.Assertions != 1 || p.Impact.Memories != 1 || p.Impact.HistoryRowsPurged != 2 || p.Impact.ReceiptsInvalidated < 2 {
		t.Fatalf("incomplete purge impact %#v", p.Impact)
	}
	if _, err = s.ApplyGraphChanges(ctx, owner, ApplyGraphPlan{RequestKey: UUID(), Plan: p}); err != nil {
		t.Fatal(err)
	}
	_, err = s.Entity(ctx, owner, contextEntity.ID, 1, "")
	requireCode(t, err, "NOT_FOUND")
	_, err = s.GetAssertion(ctx, owner, assertion.ID)
	requireCode(t, err, "NOT_FOUND")
	d, err := s.Get(ctx, owner, m.ID)
	if err != nil || d.Memory.Text != mw.Text || d.Memory.ValidFrom != mw.ValidFrom || Hash(d.Memory.Source) != Hash(mw.Source) || len(d.History) != 1 || len(d.History[0].Entities) != 0 {
		t.Fatal("purge damaged retained memory", err)
	}
	_, err = s.Remember(ctx, owner, "fact", mw)
	requireCode(t, err, "MEMORY_PURGED")
	_, err = s.RememberAssertion(ctx, owner, aw)
	requireCode(t, err, "MEMORY_PURGED")
	_, err = s.PlanGraphChanges(ctx, owner, ChangeSet{Source: adminSource, Changes: []GraphChange{{Action: "create_entity", ID: contextEntity.ID, Kind: "place", Name: "Resurrected"}}})
	requireCode(t, err, "MEMORY_PURGED")
}

func TestAdminPurgeTypeIncludesRetypedHistoricalLinks(t *testing.T) {
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "memory.sqlite"))
	ctx := context.Background()
	owner := "owner"
	original := TypeWrite{RequestKey: UUID(), Definition: GraphType{Category: "entity", Name: "legacy", Description: "Old fictional kind"}, Source: adminSource}
	if _, err := s.DefineGraphType(ctx, owner, original); err != nil {
		t.Fatal(err)
	}
	e := adminEntity(t, s, owner, "legacy", "Fictional")
	w := Write{RequestKey: UUID(), Text: "Keep evidence", Source: adminSource, Entities: []Entity{{ID: e.ID, Kind: e.Kind, Name: e.Name, Role: "subject"}}}
	m, err := s.Remember(ctx, owner, "fact", w)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.writer.ExecContext(ctx, "INSERT INTO revisions VALUES(?,?,?,?)", owner, m.ID, m.Version, JSON(m)); err != nil {
		t.Fatal(err)
	}
	if _, err = s.writer.ExecContext(ctx, "UPDATE memories SET version=2,payload=json_set(payload,'$.version',2) WHERE owner=? AND id=?", owner, m.ID); err != nil {
		t.Fatal(err)
	}
	adminApply(t, s, owner, GraphChange{Action: "update_entity", ID: e.ID, ExpectedVersion: 1, Kind: "person"})
	c := GraphChange{Action: "purge_type", Category: "entity", Name: "legacy", ExpectedVersion: 1}
	_, err = s.PlanGraphChanges(ctx, owner, ChangeSet{Source: adminSource, Changes: []GraphChange{c}})
	requireCode(t, err, "TYPE_REFERENCED")
	c.Cascade = true
	c.DetachMemories = true
	p := adminPlan(t, s, owner, c)
	if p.Impact.HistoryRowsPurged < 2 || p.Impact.Memories != 1 || p.Impact.Entities != 1 {
		t.Fatalf("missed historical kind dependencies %#v", p.Impact)
	}
	if _, err = s.ApplyGraphChanges(ctx, owner, ApplyGraphPlan{RequestKey: UUID(), Plan: p}); err != nil {
		t.Fatal(err)
	}
	entity, err := s.Entity(ctx, owner, e.ID, 1, "")
	if err != nil || entity.Entity.Kind != "person" {
		t.Fatal("purge deleted retyped identity")
	}
	d, _ := s.Get(ctx, owner, m.ID)
	if len(d.Memory.Entities) != 1 || len(d.History) != 1 || len(d.History[0].Entities) != 0 || d.Memory.Text != w.Text {
		t.Fatal("kind purge damaged current memory or kept old kind")
	}
	_, err = s.Remember(ctx, owner, "fact", w)
	requireCode(t, err, "MEMORY_PURGED")
	original.RequestKey = UUID()
	_, err = s.DefineGraphType(ctx, owner, original)
	requireCode(t, err, "MEMORY_PURGED")
}

func TestAdminRetargetingPreservesEvidence(t *testing.T) {
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "memory.sqlite"))
	ctx := context.Background()
	owner := "owner"
	a := adminEntity(t, s, owner, "person", "Fictional A")
	b := adminEntity(t, s, owner, "person", "Fictional B")
	m, err := s.Remember(ctx, owner, "fact", Write{RequestKey: UUID(), Text: "Keep evidence", Source: adminSource, Entities: []Entity{{ID: a.ID, Name: a.Name, Kind: a.Kind, Role: "subject"}}})
	if err != nil {
		t.Fatal(err)
	}
	adminApply(t, s, owner, GraphChange{Action: "retarget_memory", ID: m.ID, EntityID: a.ID, TargetID: b.ID, ExpectedVersion: 1})
	d, err := s.Get(ctx, owner, m.ID)
	if err != nil || len(d.Memory.Entities) != 1 || d.Memory.Entities[0].ID != b.ID {
		t.Fatal("retarget failed")
	}
}

func TestAdminMigrationBacksUpV1AndRollsBackDDL(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "memory.sqlite")
	s, err := OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close(ctx) })
	if _, err = s.writer.ExecContext(ctx, sqliteSchema+sqliteGraphSchema); err != nil {
		t.Fatal(err)
	}
	// Seed the exact pre-administration row format without calling new APIs.
	e := Entity{ID: UUID(), Kind: "person", Name: "Fictional legacy entity", Role: "subject"}
	r, err := Prepare("fact", Write{RequestKey: UUID(), Text: "Original legacy memory", Source: Source{OriginalText: "Exact original legacy statement"}, Entities: []Entity{e}}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.writer.ExecContext(ctx, "INSERT INTO entities(owner,id,name,name_normalized,kind) VALUES(?,?,?,?,?)", "owner", e.ID, e.Name, strings.ToLower(e.Name), e.Kind); err != nil {
		t.Fatal(err)
	}
	if _, err = s.writer.ExecContext(ctx, "INSERT INTO memories(owner,id,kind,text,status,version,created_at,time_start,time_end,payload,entity_keys,owner_key) VALUES(?,?,?,?,?,?,?,?,?,?,?,?)", "owner", r.ID, r.Kind, r.Text, "active", r.Version, r.CreatedAt, r.TimeStart, r.TimeEnd, JSON(r), sqliteKeys(r), Hash("owner")); err != nil {
		t.Fatal(err)
	}
	if _, err = s.writer.ExecContext(ctx, "INSERT INTO memory_entities(owner,memory_id,entity_id,role) VALUES(?,?,?,?)", "owner", r.ID, e.ID, e.Role); err != nil {
		t.Fatal(err)
	}
	d := GraphType{Category: "attribute", Name: "ENABLED", Description: "Fictional flag", SubjectKinds: []string{"person"}, ValueType: "boolean", CreatedAt: time.Now().UTC().Format(time.RFC3339Nano), Source: &r.Source}
	if _, err = s.writer.ExecContext(ctx, "INSERT INTO graph_types(owner,category,name,payload) VALUES(?,?,?,?)", "owner", d.Category, d.Name, JSON(d)); err != nil {
		t.Fatal(err)
	}
	if _, err = s.writer.ExecContext(ctx, "CREATE TABLE graph_clock(collision TEXT)"); err != nil {
		t.Fatal(err)
	}
	if err = s.Migrate(ctx); err == nil {
		t.Fatal("injected DDL failure passed")
	}
	var columns int
	if err = s.writer.QueryRowContext(ctx, "SELECT count(*) FROM pragma_table_info('entities') WHERE name='version'").Scan(&columns); err != nil || columns != 0 {
		t.Fatal("partial migration persisted")
	}
	if _, err = s.writer.ExecContext(ctx, "DROP TABLE graph_clock"); err != nil {
		t.Fatal(err)
	}
	if err = s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err = s.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	current, err := s.Get(ctx, "owner", r.ID)
	if err != nil || JSON(current.Memory) != JSON(r) {
		t.Fatal("migration changed source memory")
	}
	entity, err := s.Entity(ctx, "owner", e.ID, 1, "")
	if err != nil || entity.Entity.Version != 3 || entity.Entity.Status != "active" || entity.Entity.Source != nil {
		t.Fatal("legacy entity not initialized correctly")
	}
	types, err := s.GraphSchema(ctx, "owner", SchemaQuery{Category: "attribute"})
	if err != nil || len(types.Items) != 1 || types.Items[0].Version != 1 || Hash(types.Items[0].Source) != Hash(d.Source) {
		t.Fatal("legacy type source lost")
	}
	snapshots, err := filepath.Glob(path + ".before-graph-admin-*.sqlite")
	if err != nil || len(snapshots) != 2 {
		t.Fatalf("missing migration backups %v %v", snapshots, err)
	}
	for _, snapshot := range snapshots {
		info, err := os.Stat(snapshot)
		if err != nil || info.Mode().Perm() != 0600 {
			t.Fatal("migration snapshot not private")
		}
		before, err := OpenSQLite(snapshot)
		if err != nil {
			t.Fatal(err)
		}
		var version int
		err = before.reader.QueryRowContext(ctx, "SELECT max(version) FROM graph_migrations").Scan(&version)
		if err != nil || version != 1 {
			t.Fatal("snapshot not pre-migration")
		}
		old, err := before.Get(ctx, "owner", r.ID)
		if err != nil || Hash(old.Memory) != Hash(r) {
			t.Fatal("snapshot not restorable")
		}
		before.Close(ctx)
	}
	if err = s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	again, _ := filepath.Glob(path + ".before-graph-admin-*.sqlite")
	if len(again) != len(snapshots) {
		t.Fatal("restart repeated migration backup")
	}
	// Old servers accept graph_migrations <= 3; v4 deliberately fails
	// that guard. Rollback therefore needs the private v1 snapshot as well.
	var version int
	if err = s.reader.QueryRowContext(ctx, "SELECT max(version) FROM graph_migrations").Scan(&version); err != nil || version != GraphStorageSchemaVersion {
		t.Fatal("wrong graph version")
	}
}

func TestAdminBatchLimitsRollBackFanout(t *testing.T) {
	ctx := context.Background()
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "memory.sqlite"))
	e := adminEntity(t, s, "owner", "person", "Fictional")
	changes := make([]GraphChange, 51)
	_, err := s.PlanGraphChanges(ctx, "owner", ChangeSet{Source: adminSource, Changes: changes})
	requireCode(t, err, "INVALID_INPUT")
	for i := 0; i < 301; i++ {
		_, err = s.Remember(ctx, "owner", "fact", Write{RequestKey: UUID(), Text: "Fictional evidence", Source: adminSource, Entities: []Entity{{ID: e.ID, Kind: e.Kind, Name: e.Name, Role: "subject"}}})
		if err != nil {
			t.Fatal(err)
		}
	}
	target := adminEntity(t, s, "owner", "person", "Target")
	revision := adminClock(t, s, "owner")
	_, err = s.PlanGraphChanges(ctx, "owner", ChangeSet{Source: adminSource, Changes: []GraphChange{{Action: "merge_entity", ID: e.ID, TargetID: target.ID, ExpectedVersion: 1}}})
	requireCode(t, err, "BATCH_TOO_LARGE")
	if adminClock(t, s, "owner") != revision {
		t.Fatal("oversized preview partially applied")
	}
	d, _ := s.Entity(ctx, "owner", e.ID, 1, "")
	if d.Entity.Status != "active" {
		t.Fatal("oversized batch merged entity")
	}
}

func TestAdminHistoryCleanupIsResumableAndCannotBeReimported(t *testing.T) {
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "memory.sqlite"))
	ctx := context.Background()
	owner := "owner"
	e := adminEntity(t, s, owner, "person", "Fictional")
	m, err := s.Remember(ctx, owner, "fact", Write{RequestKey: UUID(), Text: "Fictional evidence", Source: adminSource, Entities: []Entity{{ID: e.ID, Name: e.Name, Kind: e.Kind, Role: "subject"}}})
	if err != nil {
		t.Fatal(err)
	}
	seedMemoryHistory(t, s, owner, m, 4)
	exported := exportAll(t, s, owner)
	// Explicit history detachment preserves text/source and leaves current links.
	c := GraphChange{Action: "detach_memory_history", ID: m.ID, ExpectedVersion: 5, EntityID: e.ID, Limit: 2}
	first := adminApply(t, s, owner, c)
	second := adminApply(t, s, owner, c)
	third := adminApply(t, s, owner, c)
	if first.Impact.HistoryRowsPurged != 2 || second.Impact.HistoryRowsPurged != 2 || third.Impact.HistoryRowsPurged != 0 {
		t.Fatal("history batches not resumable")
	}
	h, err := s.GraphHistory(ctx, owner, HistoryQuery{Category: "memory", ID: m.ID})
	if err != nil || len(h.Items) != 4 {
		t.Fatal("history snapshots erased instead of links")
	}
	for _, entry := range h.Items {
		r, err := decodeTransfer[Record](entry.Payload)
		if err != nil || len(r.Entities) != 0 || Hash(r.Source) != Hash(adminSource) {
			t.Fatal("history detachment damaged source")
		}
	}
	d, _ := s.Get(ctx, owner, m.ID)
	if len(d.Memory.Entities) != 1 {
		t.Fatal("history detachment touched current links")
	}
	adminApply(t, s, owner, GraphChange{Action: "purge_history", Category: "memory", ID: m.ID, ExpectedVersion: 5, Limit: 2})
	h, _ = s.GraphHistory(ctx, owner, HistoryQuery{Category: "memory", ID: m.ID})
	if len(h.Items) != 2 {
		t.Fatal("bounded history purge failed")
	}
	for _, entry := range exported {
		if entry.Category == "memory_history" {
			_, err = s.PlanGraphChanges(ctx, owner, ChangeSet{Source: adminSource, Changes: []GraphChange{{Action: "import_object", Import: &entry}}})
			requireCode(t, err, "MEMORY_PURGED")
		}
	}
	// A complete transfer keeps scrubbed snapshots together with their guards.
	target := sqliteTestStore(t, filepath.Join(t.TempDir(), "target.sqlite"))
	for _, entry := range exportAll(t, s, owner) {
		adminApply(t, target, "target", GraphChange{Action: "import_object", Import: &entry})
	}
	if Hash(exportAll(t, s, owner)) != Hash(exportAll(t, target, "target")) {
		t.Fatal("history tombstone round trip failed")
	}
}

func TestAdminCanDetachContextWithoutRetractingRelation(t *testing.T) {
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "memory.sqlite"))
	ctx := context.Background()
	graphType(t, s, "owner", GraphType{Category: "relation", Name: "KNOWS", Description: "Fictional relation", SubjectKinds: []string{"person"}, ObjectKinds: []string{"person"}})
	a := adminEntity(t, s, "owner", "person", "Fictional A")
	b := adminEntity(t, s, "owner", "person", "Fictional B")
	contextEntity := adminEntity(t, s, "owner", "place", "Fictional context")
	assertion, err := s.RememberAssertion(ctx, "owner", AssertionWrite{RequestKey: UUID(), Kind: "relation", Type: "KNOWS", SubjectID: a.ID, ObjectID: b.ID, ContextID: contextEntity.ID, Source: adminSource})
	if err != nil {
		t.Fatal(err)
	}
	adminApply(t, s, "owner", GraphChange{Action: "retarget_assertion", ID: assertion.ID, ExpectedVersion: 1, Endpoint: "context"})
	detail, err := s.GetAssertion(ctx, "owner", assertion.ID)
	if err != nil || detail.Assertion.ContextID != "" || len(detail.History) != 1 || detail.History[0].ContextID != contextEntity.ID {
		t.Fatal("context detachment damaged relation", err)
	}
}

func TestAdminEntityMetadataFitsPaginatedResponseBudget(t *testing.T) {
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "memory.sqlite"))
	ctx := context.Background()
	source := Source{OriginalText: strings.Repeat("x", 4096)}
	aliases := []string{}
	for i := 0; i < 20; i++ {
		aliases = append(aliases, strings.Repeat("a", i+1)+strings.Repeat("b", 139-i))
	}
	changes := []GraphChange{}
	for i := 0; i < 18; i++ {
		changes = append(changes, GraphChange{Action: "create_entity", Name: "Fictional " + strings.Repeat("x", i+1), Kind: "person", Aliases: &aliases})
	}
	// Small creation lots keep their input/plan within the HTTP body budget.
	for _, change := range changes {
		p, err := s.PlanGraphChanges(ctx, "owner", ChangeSet{Source: source, Changes: []GraphChange{change}})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = s.ApplyGraphChanges(ctx, "owner", ApplyGraphPlan{RequestKey: UUID(), Plan: p}); err != nil {
			t.Fatal(err)
		}
	}
	q := EntityQuery{}
	seen := map[string]bool{}
	pages := 0
	for {
		p, err := s.Entities(ctx, "owner", q)
		if err != nil {
			t.Fatal(err)
		}
		pages++
		if len(JSON(p)) > 64000 {
			t.Fatal("metadata page exceeds MCP budget")
		}
		for _, e := range p.Items {
			if seen[e.ID] {
				t.Fatal("duplicate entity across byte-limited pages")
			}
			seen[e.ID] = true
		}
		if p.NextCursor == "" {
			break
		}
		q.Cursor = p.NextCursor
	}
	if len(seen) != 18 || pages < 2 {
		t.Fatal("metadata pagination incomplete")
	}
}
