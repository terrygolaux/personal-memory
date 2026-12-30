package memory

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func graphType(t *testing.T, s *SQLite, owner string, d GraphType) GraphType {
	t.Helper()
	r, err := s.DefineGraphType(context.Background(), owner, TypeWrite{RequestKey: UUID(), Definition: d, Source: Source{OriginalText: "Define " + d.Name}})
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func graphEntity(t *testing.T, s *SQLite, owner, kind, name string) Entity {
	t.Helper()
	r, err := s.Remember(context.Background(), owner, "fact", Write{RequestKey: UUID(), Text: "Test entity " + name, Source: Source{OriginalText: "Test entity " + name}, Entities: []Entity{{Kind: kind, Name: name, Role: "subject"}}})
	if err != nil {
		t.Fatal(err)
	}
	return r.Entities[0]
}

func TestGraphSchoolRelationsAndExtensibleEntities(t *testing.T) {
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "memory.sqlite"))
	ctx := context.Background()
	owner := "owner"
	graphType(t, s, owner, GraphType{Category: "entity", Name: "class", Description: "School class"})
	teacher := graphEntity(t, s, owner, "person", "Teacher A (fictional)")
	child := graphEntity(t, s, owner, "person", "Child (fictional)")
	atsem := graphEntity(t, s, owner, "person", "Assistant (fictional)")
	class := graphEntity(t, s, owner, "class", "Class 2026-2027 (fictional)")
	school := graphEntity(t, s, owner, "organization", "School (fictional)")
	for _, d := range []GraphType{
		{Category: "relation", Name: "ENSEIGNANTE_DE", Description: "Teaches a child", SubjectKinds: []string{"person"}, ObjectKinds: []string{"person"}},
		{Category: "relation", Name: "ATSEM_DE", Description: "Assists a class", SubjectKinds: []string{"person"}, ObjectKinds: []string{"class"}},
		{Category: "relation", Name: "SCOLARISEE_DANS", Description: "Attends school or class", SubjectKinds: []string{"person"}, ObjectKinds: []string{"organization", "class"}},
	} {
		graphType(t, s, owner, d)
	}
	for _, w := range []AssertionWrite{
		{Kind: "relation", Type: "ENSEIGNANTE_DE", SubjectID: teacher.ID, ObjectID: child.ID},
		{Kind: "relation", Type: "ATSEM_DE", SubjectID: atsem.ID, ObjectID: class.ID},
		{Kind: "relation", Type: "SCOLARISEE_DANS", SubjectID: child.ID, ObjectID: school.ID},
		{Kind: "relation", Type: "SCOLARISEE_DANS", SubjectID: child.ID, ObjectID: class.ID},
	} {
		w.RequestKey, w.ContextID, w.PeriodLabel, w.Source = UUID(), school.ID, "2026-2027", Source{OriginalText: "Fictional school relation for 2026-2027"}
		r, err := s.RememberAssertion(ctx, owner, w)
		if err != nil {
			t.Fatal(err)
		}
		if r.TimeStart != "" || r.TimeEnd != "" || r.PeriodLabel != "2026-2027" {
			t.Fatal("invented calendar boundaries")
		}
	}
	page, err := s.SearchGraph(ctx, owner, GraphQuery{ObjectID: child.ID, Type: "ENSEIGNANTE_DE", ContextID: school.ID, PeriodLabel: "2026-2027"})
	if err != nil || len(page.Items) != 1 || page.Items[0].SubjectID != teacher.ID {
		t.Fatalf("typed school lookup %#v %v", page, err)
	}
	classLinks, err := s.SearchGraph(ctx, owner, GraphQuery{ObjectID: class.ID, ContextID: school.ID, PeriodLabel: "2026-2027"})
	if err != nil || len(classLinks.Items) != 2 {
		t.Fatalf("class membership and ATSEM lookup: %#v %v", classLinks, err)
	}
	if next, err := s.SearchGraph(ctx, owner, GraphQuery{PeriodLabel: "2027-2028"}); err != nil || len(next.Items) != 0 {
		t.Fatal("school-year filters ignored")
	}
	entities, err := s.Entities(ctx, owner, EntityQuery{Kind: "class"})
	if err != nil || len(entities.Items) != 1 || entities.Items[0].ID != class.ID {
		t.Fatalf("custom entity query: %#v %v", entities, err)
	}
	// Next year is a new assertion, not a rewrite of the previous teacher.
	newTeacher := graphEntity(t, s, owner, "person", "Teacher B (fictional)")
	_, err = s.RememberAssertion(ctx, owner, AssertionWrite{RequestKey: UUID(), Kind: "relation", Type: "ENSEIGNANTE_DE", SubjectID: newTeacher.ID, ObjectID: child.ID, ContextID: school.ID, PeriodLabel: "2027-2028", Source: Source{OriginalText: "Fictional new teacher in 2027-2028"}})
	if err != nil {
		t.Fatal(err)
	}
	page, err = s.SearchGraph(ctx, owner, GraphQuery{ObjectID: child.ID, Type: "ENSEIGNANTE_DE"})
	if err != nil || len(page.Items) != 2 {
		t.Fatal("next year overwrote history")
	}
}

func TestGraphTypesAreImmutableBoundedAndIsolated(t *testing.T) {
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "memory.sqlite"))
	ctx := context.Background()
	w := TypeWrite{RequestKey: UUID(), Definition: GraphType{Category: "entity", Name: "animal", Description: "Animal"}, Source: Source{OriginalText: "Remember pets as animals"}}
	a, err := s.DefineGraphType(ctx, "owner", w)
	if err != nil {
		t.Fatal(err)
	}
	b, err := s.DefineGraphType(ctx, "owner", w)
	if err != nil || JSON(a) != JSON(b) {
		t.Fatal("type replay failed")
	}
	// Recording defines a type once: even an identical definition under a new
	// key is refused, and existing types are reused by name.
	w.RequestKey = UUID()
	if _, err = s.DefineGraphType(ctx, "owner", w); Code(err) != "TYPE_CONFLICT" {
		t.Fatalf("type defined twice: %v", err)
	}
	w.RequestKey = UUID()
	w.Definition.Description = "Changed"
	if _, err = s.DefineGraphType(ctx, "owner", w); Code(err) != "TYPE_CONFLICT" {
		t.Fatalf("type overwritten: %v", err)
	}
	w.RequestKey = UUID()
	w.Definition.Name = "person"
	if _, err = s.DefineGraphType(ctx, "owner", w); Code(err) != "TYPE_CONFLICT" {
		t.Fatal("builtin redefined")
	}
	w.Definition = GraphType{Category: "relation", Name: "OWNS", Description: "Owns", SubjectKinds: []string{"person"}, ObjectKinds: []string{"animal"}}
	w.RequestKey = UUID()
	// Another owner's "animal" kind is not visible: the endpoint kind is unavailable.
	if _, err = s.DefineGraphType(ctx, "other", w); Code(err) != "TYPE_REFERENCED" {
		t.Fatalf("owner's types leaked: %v", err)
	}
	for _, name := range []string{"DROP TABLE entities", "animal;DELETE", "", "SCOLARISÉE_DANS"} {
		w.RequestKey = UUID()
		w.Definition.Name = name
		if _, err = s.DefineGraphType(ctx, "owner", w); Code(err) != "INVALID_TYPE" {
			t.Fatalf("unsafe identifier %q: %v", name, err)
		}
	}
	w.RequestKey = UUID()
	w.Definition = GraphType{Category: "relation", Name: "HAS", Description: "Has", SubjectKinds: []string{"person", "person"}, ObjectKinds: []string{"animal"}}
	if _, err = s.DefineGraphType(ctx, "owner", w); Code(err) != "INVALID_TYPE" {
		t.Fatal("duplicate endpoint kinds accepted")
	}
	seen := map[string]bool{}
	q := SchemaQuery{Limit: 2}
	for {
		p, err := s.GraphSchema(ctx, "owner", q)
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range p.Items {
			if seen[d.Category+":"+d.Name] {
				t.Fatal("duplicate schema page")
			}
			seen[d.Category+":"+d.Name] = true
		}
		if p.NextCursor == "" {
			break
		}
		q.Cursor = p.NextCursor
		if _, err = s.GraphSchema(ctx, "other", q); Code(err) != "INVALID_CURSOR" {
			t.Fatal("cross-account schema cursor accepted")
		}
	}
	if len(seen) != 6 {
		t.Fatalf("missing builtin or custom types: %v", seen)
	}
	// Reject an unknown custom kind atomically, including earlier entity inserts.
	_, err = s.Remember(ctx, "owner", "fact", Write{RequestKey: UUID(), Text: "invalid", Source: Source{OriginalText: "invalid"}, Entities: []Entity{{Kind: "person", Name: "Must rollback", Role: "subject"}, {Kind: "unknown", Name: "Unknown", Role: "subject"}}})
	if Code(err) != "UNKNOWN_TYPE" {
		t.Fatalf("unknown kind accepted: %v", err)
	}
	page, err := s.Entities(ctx, "owner", EntityQuery{})
	if err != nil || len(page.Items) != 0 {
		t.Fatal("partial entity insertion survived")
	}
}

func TestGraphAttributesValidateScalarsAndDates(t *testing.T) {
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "memory.sqlite"))
	ctx := context.Background()
	e := graphEntity(t, s, "owner", "person", "Person")
	for _, tc := range []struct {
		name, kind string
		good, bad  any
	}{{"ENABLED", "boolean", false, "false"}, {"COUNT", "number", float64(0), "0"}, {"BIRTH", "date", "2026-10", "tomorrow"}, {"LABEL", "string", "Example", map[string]any{"sql": "DELETE"}}} {
		graphType(t, s, "owner", GraphType{Category: "attribute", Name: tc.name, Description: tc.name, SubjectKinds: []string{"person"}, ValueType: tc.kind})
		w := AssertionWrite{RequestKey: UUID(), Kind: "attribute", Type: tc.name, SubjectID: e.ID, Value: tc.good, Source: Source{OriginalText: "Fictional attribute"}}
		r, err := s.RememberAssertion(ctx, "owner", w)
		if err != nil {
			t.Fatal(err)
		}
		d, err := s.GetAssertion(ctx, "owner", r.ID)
		if err != nil || JSON(d.Assertion.Value) != JSON(tc.good) {
			t.Fatalf("scalar lost: %#v %v", d, err)
		}
		w.RequestKey, w.Value = UUID(), tc.bad
		if _, err = s.RememberAssertion(ctx, "owner", w); Code(err) != "INVALID_VALUE" {
			t.Fatalf("bad %s accepted: %v", tc.kind, err)
		}
	}
}

func TestGraphTemporalPaginationCorrectionsAndPurge(t *testing.T) {
	dir := t.TempDir()
	s := sqliteTestStore(t, filepath.Join(dir, "memory.sqlite"))
	ctx := context.Background()
	a := graphEntity(t, s, "owner", "person", "A")
	b := graphEntity(t, s, "owner", "person", "B")
	school := graphEntity(t, s, "owner", "organization", "School")
	graphType(t, s, "owner", GraphType{Category: "relation", Name: "TEACHES", Description: "Teaches", SubjectKinds: []string{"person"}, ObjectKinds: []string{"person"}})
	w := AssertionWrite{RequestKey: UUID(), Kind: "relation", Type: "TEACHES", SubjectID: a.ID, ObjectID: b.ID, ContextID: school.ID, ValidFrom: "2026-09", ValidTo: "2027-06", Source: Source{OriginalText: "ASSERTION_PURGE_SENTINEL_7a2ec"}}
	r, err := s.RememberAssertion(ctx, "owner", w)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		date  string
		count int
	}{{"2026-08", 0}, {"2026-09", 1}, {"2027-06-30", 1}, {"2027-07", 0}} {
		p, err := s.SearchGraph(ctx, "owner", GraphQuery{At: tc.date})
		if err != nil || len(p.Items) != tc.count {
			t.Fatalf("date %s: %#v %v", tc.date, p, err)
		}
	}
	if _, err = s.GetAssertion(ctx, "other", r.ID); Code(err) != "NOT_FOUND" {
		t.Fatal("cross-owner read")
	}
	if _, err = s.RememberAssertion(ctx, "other", w); Code(err) != "UNKNOWN_TYPE" {
		t.Fatal("cross-owner type lookup")
	}
	graphType(t, s, "other", GraphType{Category: "relation", Name: "TEACHES", Description: "Teaches", SubjectKinds: []string{"person"}, ObjectKinds: []string{"person"}})
	if _, err = s.RememberAssertion(ctx, "other", w); Code(err) != "NOT_FOUND" {
		t.Fatal("cross-owner endpoint accepted")
	}
	for i := 0; i < 3; i++ {
		copy := w
		copy.RequestKey = UUID()
		copy.Source.OriginalText = "Other fictional claim"
		if _, err = s.RememberAssertion(ctx, "owner", copy); err != nil {
			t.Fatal(err)
		}
	}
	p, err := s.SearchGraph(ctx, "owner", GraphQuery{EntityID: b.ID, Limit: 2})
	if err != nil || len(p.Items) != 2 || p.NextCursor == "" {
		t.Fatalf("first page %#v %v", p, err)
	}
	q := GraphQuery{EntityID: b.ID, Limit: 2, Cursor: p.NextCursor}
	next, err := s.SearchGraph(ctx, "owner", q)
	if err != nil || len(next.Items) != 2 || next.NextCursor != "" || next.Items[0].ID == p.Items[0].ID {
		t.Fatalf("next page %#v %v", next, err)
	}
	q.Type = "TEACHES"
	if _, err = s.SearchGraph(ctx, "owner", q); Code(err) != "INVALID_CURSOR" {
		t.Fatal("changed-filter cursor accepted")
	}
	w2 := w
	w2.RequestKey = UUID()
	w2.ValidTo = "2026-12"
	rev := AssertionRevision{RequestKey: w2.RequestKey, ID: r.ID, ExpectedVersion: 1, Replacement: w2}
	corrected, err := s.ReviseAssertion(ctx, "owner", rev)
	if err != nil || corrected.Version != 2 {
		t.Fatalf("correction %v", err)
	}
	if replay, err := s.ReviseAssertion(ctx, "owner", rev); err != nil || replay.Version != 2 {
		t.Fatal("revision replay failed")
	}
	rev.RequestKey = UUID()
	rev.Replacement.RequestKey = rev.RequestKey
	if _, err = s.ReviseAssertion(ctx, "owner", rev); Code(err) != "VERSION_CONFLICT" {
		t.Fatal("stale revision accepted")
	}
	d, err := s.GetAssertion(ctx, "owner", r.ID)
	if err != nil || len(d.History) != 0 || d.Assertion.ValidTo != "2026-12" {
		t.Fatal("correction retained the replaced version")
	}
	p, err = s.SearchGraph(ctx, "owner", GraphQuery{})
	if err != nil || len(p.Items) != 4 {
		t.Fatal("corrected assertion missing")
	}
	del := Delete{RequestKey: UUID(), ID: r.ID, ExpectedVersion: 2}
	if _, err = s.DeleteAssertion(ctx, "other", del); Code(err) != "NOT_FOUND" {
		t.Fatal("cross-owner delete")
	}
	if _, err = s.DeleteAssertion(ctx, "owner", del); err != nil {
		t.Fatal(err)
	}
	if _, err = s.DeleteAssertion(ctx, "owner", del); err != nil {
		t.Fatal("delete replay failed")
	}
	if _, err = s.RememberAssertion(ctx, "owner", w); Code(err) != "MEMORY_PURGED" {
		t.Fatal("purged assertion resurrected")
	}
	if _, err = s.GetAssertion(ctx, "owner", r.ID); Code(err) != "NOT_FOUND" {
		t.Fatal("purged assertion retained")
	}
	snapshot := filepath.Join(dir, "purged.sqlite")
	if err = s.Backup(ctx, snapshot); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(data, []byte("ASSERTION_PURGE_SENTINEL_7a2ec")) {
		t.Fatal("purged private content survives snapshot")
	}
}

func TestGraphConcurrentReplayAndMemoryPurgeKeepsReferencedEntities(t *testing.T) {
	path := filepath.Join(t.TempDir(), "memory.sqlite")
	s := sqliteTestStore(t, path)
	other := sqliteTestStore(t, path)
	ctx := context.Background()
	graphType(t, s, "owner", GraphType{Category: "relation", Name: "KNOWS", Description: "Knows", SubjectKinds: []string{"person"}, ObjectKinds: []string{"person"}})
	m, err := s.Remember(ctx, "owner", "fact", Write{RequestKey: UUID(), Text: "Fictional people", Source: Source{OriginalText: "Fictional people"}, Entities: []Entity{{Kind: "person", Name: "A", Role: "subject"}, {Kind: "person", Name: "B", Role: "participant"}}})
	if err != nil {
		t.Fatal(err)
	}
	w := AssertionWrite{RequestKey: UUID(), Kind: "relation", Type: "KNOWS", SubjectID: m.Entities[0].ID, ObjectID: m.Entities[1].ID, Source: Source{OriginalText: "A knows B"}}
	var wg sync.WaitGroup
	ids := make(chan string, 8)
	errs := make(chan error, 8)
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			store := s
			if i%2 == 0 {
				store = other
			}
			r, err := store.RememberAssertion(ctx, "owner", w)
			ids <- r.ID
			errs <- err
		}(i)
	}
	wg.Wait()
	close(ids)
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	first := ""
	for id := range ids {
		if first == "" {
			first = id
		}
		if id != first {
			t.Fatal("concurrent replay duplicated assertion")
		}
	}
	w.Value = true
	if _, err = s.RememberAssertion(ctx, "owner", w); Code(err) != "INVALID_ASSERTION" {
		t.Fatal("invalid relation value accepted")
	}
	w.Value = nil
	w.ContextID = m.Entities[1].ID
	if _, err = s.RememberAssertion(ctx, "owner", w); Code(err) != "IDEMPOTENCY_CONFLICT" {
		t.Fatal("request key changed payload")
	}
	if _, err = s.Delete(ctx, "owner", Delete{RequestKey: UUID(), ID: m.ID, ExpectedVersion: 1}); err != nil {
		t.Fatal(err)
	}
	for _, e := range m.Entities {
		if _, err = s.Entity(ctx, "owner", e.ID, 20, ""); err != nil {
			t.Fatal("memory purge removed structured endpoint")
		}
	}
	page, err := s.SearchGraph(ctx, "owner", GraphQuery{})
	if err != nil || len(page.Items) != 1 {
		t.Fatal("memory purge removed independent assertion")
	}
	var n int
	if err = s.reader.QueryRowContext(ctx, "SELECT count(*) FROM graph_audit WHERE action='create_assertion'").Scan(&n); err != nil || n != 1 {
		t.Fatal("replay duplicated audit")
	}
}

func TestGraphMigrationBacksUpV1AndRollsBackAtomically(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "memory.sqlite")
	s, err := OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close(ctx)
	if _, err = s.writer.ExecContext(ctx, sqliteSchema); err != nil {
		t.Fatal(err)
	}
	m, err := s.Remember(ctx, "owner", "fact", Write{RequestKey: UUID(), Text: "Existing v1 data", Source: Source{OriginalText: "Existing v1 data"}})
	if err != nil {
		t.Fatal(err)
	}
	// Force a DDL failure midway and verify the entire graph migration rolls back.
	if _, err = s.writer.ExecContext(ctx, "CREATE TABLE graph_assertions(collision TEXT)"); err != nil {
		t.Fatal(err)
	}
	if err = s.Migrate(ctx); err == nil {
		t.Fatal("failed migration reported success")
	}
	var count int
	if err = s.writer.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master WHERE name='graph_types'").Scan(&count); err != nil || count != 0 {
		t.Fatal("partial migration persisted")
	}
	if _, err = s.Get(ctx, "owner", m.ID); err != nil {
		t.Fatal("failed migration damaged existing memory")
	}
	if _, err = s.writer.ExecContext(ctx, "DROP TABLE graph_assertions"); err != nil {
		t.Fatal(err)
	}
	if err = s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	snapshots, err := filepath.Glob(path + ".before-graph-v1-*.sqlite")
	if err != nil || len(snapshots) != 2 {
		t.Fatalf("missing pre-upgrade snapshots %v %v", snapshots, err)
	}
	for _, snapshot := range snapshots {
		info, err := os.Stat(snapshot)
		if err != nil || info.Mode().Perm() != 0600 {
			t.Fatal("snapshot is not private")
		}
		before, err := OpenSQLite(snapshot)
		if err != nil {
			t.Fatal(err)
		}
		if _, err = before.Get(ctx, "owner", m.ID); err != nil {
			t.Fatal("snapshot cannot restore existing memory")
		}
		if err = before.reader.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master WHERE name='graph_migrations'").Scan(&count); err != nil || count != 0 {
			t.Fatal("snapshot was taken after upgrade")
		}
		before.Close(ctx)
	}
	if err = s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	again, _ := filepath.Glob(path + ".before-graph-v1-*.sqlite")
	if len(again) != 2 {
		t.Fatal("idempotent migration created another snapshot")
	}
	if err = s.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Get(ctx, "owner", m.ID); err != nil {
		t.Fatal("upgrade lost v1 data")
	}
}

func TestGraphFailedCorrectionIsAtomicAndResponsesAreBounded(t *testing.T) {
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "memory.sqlite"))
	ctx := context.Background()
	person := graphEntity(t, s, "owner", "person", "Fictional person")
	school := graphEntity(t, s, "owner", "organization", "Fictional school")
	graphType(t, s, "owner", GraphType{Category: "attribute", Name: "NOTE", Description: "Note", SubjectKinds: []string{"person"}, ValueType: "string"})
	w := AssertionWrite{RequestKey: UUID(), Kind: "attribute", Type: "NOTE", SubjectID: person.ID, ContextID: school.ID, Value: strings.Repeat("v", 1024), Source: Source{OriginalText: strings.Repeat("s", 4096)}}
	a, err := s.RememberAssertion(ctx, "owner", w)
	if err != nil {
		t.Fatal(err)
	}
	bad := w
	bad.RequestKey, bad.SubjectID = UUID(), school.ID
	revision := AssertionRevision{RequestKey: bad.RequestKey, ID: a.ID, ExpectedVersion: 1, Replacement: bad}
	if _, err = s.ReviseAssertion(ctx, "owner", revision); Code(err) != "TYPE_MISMATCH" {
		t.Fatalf("incorrect endpoint kind: %v", err)
	}
	d, err := s.GetAssertion(ctx, "owner", a.ID)
	if err != nil || d.Assertion.Version != 1 || len(d.History) != 0 {
		t.Fatal("failed correction changed current assertion/history")
	}
	var count int
	if err = s.reader.QueryRowContext(ctx, "SELECT count(*) FROM operations WHERE key=?", bad.RequestKey).Scan(&count); err != nil || count != 0 {
		t.Fatal("failed correction committed a receipt")
	}
	if err = s.reader.QueryRowContext(ctx, "SELECT count(*) FROM graph_audit WHERE action='revise_assertion'").Scan(&count); err != nil || count != 0 {
		t.Fatal("failed correction committed audit")
	}
	for i := 0; i < 24; i++ {
		w.RequestKey = UUID()
		if _, err = s.RememberAssertion(ctx, "owner", w); err != nil {
			t.Fatal(err)
		}
	}
	// Even requesting 50 large assertions stays below the 64 KiB tool ceiling.
	q := GraphQuery{EntityID: person.ID, Limit: 50}
	seen := map[string]bool{}
	for {
		page, err := s.SearchGraph(ctx, "owner", q)
		if err != nil {
			t.Fatal(err)
		}
		if len(JSON(page)) > 64000 {
			t.Fatal("graph response exceeds MCP limit")
		}
		for _, r := range page.Items {
			if seen[r.ID] {
				t.Fatal("size-limited pagination duplicated an assertion")
			}
			seen[r.ID] = true
		}
		if page.NextCursor == "" {
			break
		}
		q.Cursor = page.NextCursor
	}
	if len(seen) != 25 {
		t.Fatal("size-limited pagination dropped assertions")
	}
	// Owner/account is part of both the cursor fingerprint and the SQL filters.
	page, err := s.SearchGraph(ctx, "owner", GraphQuery{Limit: 1})
	if err != nil || page.NextCursor == "" {
		t.Fatal("missing graph cursor")
	}
	if _, err = s.SearchGraph(ctx, "other", GraphQuery{Limit: 1, Cursor: page.NextCursor}); Code(err) != "INVALID_CURSOR" {
		t.Fatal("cross-owner graph cursor accepted")
	}
	rows, err := s.reader.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	if rows.Next() {
		t.Fatal("broken graph foreign keys")
	}
}

func TestCivilRecordStoresOneLongTranscription(t *testing.T) {
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "memory.sqlite"))
	ctx := context.Background()
	const owner = "owner"
	graphType(t, s, owner, GraphType{Category: "entity", Name: "civil_record", Description: "Acte fictif"})
	graphType(t, s, owner, GraphType{Category: "attribute", Name: civilRecordTranscriptionType, Description: "Transcription intégrale", SubjectKinds: []string{"civil_record"}, ValueType: "string"})
	act := graphEntity(t, s, owner, "civil_record", "Acte fictif numéro 1")
	source := Source{OriginalText: "Acte fictif pour le test."}
	initial := strings.Repeat("Ligne avec accents et témoins.\n", 200)
	write := AssertionWrite{RequestKey: UUID(), Kind: "attribute", Type: civilRecordTranscriptionType, SubjectID: act.ID, Value: initial, Source: source}
	saved, err := s.RememberAssertion(ctx, owner, write)
	if err != nil {
		t.Fatal(err)
	}
	write.RequestKey = UUID()
	write.Value = "Une autre version."
	if _, err := s.RememberAssertion(ctx, owner, write); Code(err) != "DUPLICATE_TRANSCRIPTION" {
		t.Fatalf("seconde transcription du même acte : %v", err)
	}
	write.RequestKey = UUID()
	write.Value = initial + "[Lecture incertaine.]"
	edited, err := s.ReviseAssertion(ctx, owner, AssertionRevision{ID: saved.ID, RequestKey: write.RequestKey, ExpectedVersion: saved.Version, Replacement: write})
	if err != nil || edited.Value != write.Value {
		t.Fatalf("correction de la transcription : %v", err)
	}
	write.RequestKey = UUID()
	write.Value = strings.Repeat("é", 8001)
	if _, err := s.ReviseAssertion(ctx, owner, AssertionRevision{ID: saved.ID, RequestKey: write.RequestKey, ExpectedVersion: edited.Version, Replacement: write}); Code(err) != "INVALID_VALUE" {
		t.Fatalf("transcription hors limite : %v", err)
	}
}
