package memory

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func exportAll(t *testing.T, s *SQLite, owner string) []GraphTransferEntry {
	t.Helper()
	q := GraphExportQuery{Limit: 2}
	all := []GraphTransferEntry{}
	seen := map[string]bool{}
	for {
		p, err := s.ExportGraph(context.Background(), owner, q)
		if err != nil {
			t.Fatal(err)
		}
		if p.FormatVersion != 1 {
			t.Fatal("wrong format")
		}
		for _, entry := range p.Entries {
			key := entry.Category + ":" + entry.ID + ":" + JSON(entry.Version)
			if seen[key] {
				t.Fatal("duplicate export entry")
			}
			seen[key] = true
			all = append(all, entry)
		}
		if p.NextCursor == "" {
			return all
		}
		q.Cursor = p.NextCursor
	}
}

func TestAdminExportImportRoundTripPreservesCompleteHistory(t *testing.T) {
	ctx := context.Background()
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "source.sqlite"))
	target := sqliteTestStore(t, filepath.Join(t.TempDir(), "target.sqlite"))
	owner := "source"
	graphType(t, s, owner, GraphType{Category: "entity", Name: "animal", Description: "Fictional animal"})
	graphType(t, s, owner, GraphType{Category: "attribute", Name: "AGE", Description: "Fictional age", SubjectKinds: []string{"animal"}, ValueType: "number"})
	e := adminEntity(t, s, owner, "animal", "Fictional animal")
	mw := Write{RequestKey: UUID(), Text: "Original evidence", ValidFrom: "2026-10", Tags: []string{"Été"}, Source: Source{OriginalText: "Original fictional statement"}, Entities: []Entity{{ID: e.ID, Name: e.Name, Kind: e.Kind, Role: "subject"}}}
	m, err := s.Remember(ctx, owner, "fact", mw)
	if err != nil {
		t.Fatal(err)
	}
	aw := AssertionWrite{RequestKey: UUID(), Kind: "attribute", Type: "AGE", SubjectID: e.ID, Value: 10.0, Source: Source{OriginalText: "Fictional animal is ten"}}
	a, err := s.RememberAssertion(ctx, owner, aw)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 4; i++ {
		adminApply(t, s, owner, GraphChange{Action: "update_entity", ID: e.ID, ExpectedVersion: int64(i + 1), Name: "Renamed " + strings.Repeat("x", i+1)})
	}
	seedMemoryHistory(t, s, owner, mustGetMemory(t, s, owner, m.ID), 4)
	revised := GraphType{Category: "attribute", Name: "AGE", Description: "Fictional numeric age", SubjectKinds: []string{"animal"}, ValueType: "number"}
	adminApply(t, s, owner, GraphChange{Action: "revise_type", Category: "attribute", Name: "AGE", ExpectedVersion: 1, Definition: &revised})
	// Schema retirement remains available after explicit migration of its uses.
	graphType(t, s, owner, GraphType{Category: "entity", Name: "unused", Description: "Unused historical definition"})
	adminApply(t, s, owner, GraphChange{Action: "retire_type", Category: "entity", Name: "unused", ExpectedVersion: 1})
	// Include purge tombstones but never import write receipts.
	deleted := adminEntity(t, s, owner, "place", "Discarded fictional place")
	adminApply(t, s, owner, GraphChange{Action: "purge_entity", ID: deleted.ID, ExpectedVersion: 1})
	entries := exportAll(t, s, owner)
	before := adminClock(t, target, "target")
	for _, entry := range entries {
		p := adminPlan(t, target, "target", GraphChange{Action: "import_object", Import: &entry})
		if adminClock(t, target, "target") != before {
			t.Fatal("import preview committed")
		}
		wire, err := json.Marshal(p)
		if err != nil {
			t.Fatal(err)
		}
		var roundTrip GraphPlan
		if err = json.Unmarshal(wire, &roundTrip); err != nil {
			t.Fatal(err)
		}
		result, err := target.ApplyGraphChanges(ctx, "target", ApplyGraphPlan{RequestKey: UUID(), Plan: roundTrip})
		if err != nil {
			t.Fatalf("%s %s: %v", entry.Category, entry.ID, err)
		}
		before = result.Revision
	}
	received := exportAll(t, target, "target")
	if Hash(entries) != Hash(received) {
		t.Fatalf("round-trip data/history differ\nsource %s\ntarget %s", JSON(entries), JSON(received))
	}
	d, err := target.Get(ctx, "target", m.ID)
	if err != nil || d.Memory.Text != mw.Text || Hash(d.Memory.Source) != Hash(mw.Source) || JSON(d.Memory.Tags) != JSON(mw.Tags) {
		t.Fatal("memory provenance lost")
	}
	h, err := target.GraphHistory(ctx, "target", HistoryQuery{Category: "memory", ID: m.ID})
	if err != nil || len(h.Items) != 4 {
		t.Fatalf("full memory history lost: got %d entries: %v", len(h.Items), err)
	}
	assertion, err := target.GetAssertion(ctx, "target", a.ID)
	if err != nil || Hash(assertion.Assertion.Source) != Hash(aw.Source) {
		t.Fatal("assertion provenance lost")
	}
	_, err = target.CreateEntity(ctx, "target", EntityCreate{RequestKey: UUID(), Kind: "unused", Name: "Unavailable", Source: adminSource})
	requireCode(t, err, "TYPE_RETIRED")
	var receipts int
	if err = target.reader.QueryRowContext(ctx, "SELECT count(*) FROM operations WHERE owner=? AND key IN (?,?)", "target", mw.RequestKey, aw.RequestKey).Scan(&receipts); err != nil || receipts != 0 {
		t.Fatal("source request keys were imported")
	}
	_, err = target.PlanGraphChanges(ctx, "target", ChangeSet{Source: adminSource, Changes: []GraphChange{{Action: "create_entity", ID: deleted.ID, Kind: "place", Name: "Resurrected"}}})
	requireCode(t, err, "MEMORY_PURGED")
}

func TestAdminTransferRejectsCollisionsInvalidDataAndStaleExports(t *testing.T) {
	ctx := context.Background()
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "memory.sqlite"))
	e := adminEntity(t, s, "owner", "person", "Fictional")
	p, err := s.ExportGraph(ctx, "owner", GraphExportQuery{Limit: 1})
	if err != nil || len(p.Entries) != 1 {
		t.Fatal(err)
	}
	collision := p.Entries[0]
	_, err = s.PlanGraphChanges(ctx, "owner", ChangeSet{Source: adminSource, Changes: []GraphChange{{Action: "import_object", Import: &collision}}})
	requireCode(t, err, "IMPORT_CONFLICT")
	invalid := collision
	invalid.FormatVersion = 2
	_, err = s.PlanGraphChanges(ctx, "other", ChangeSet{Source: adminSource, Changes: []GraphChange{{Action: "import_object", Import: &invalid}}})
	requireCode(t, err, "INVALID_IMPORT")
	invalid = collision
	invalid.ID = UUID()
	invalid.Payload = map[string]any{"id": invalid.ID, "version": 1, "kind": "person", "name": "Fictional", "role": "subject", "status": "active", "sql": "DROP TABLE entities"}
	_, err = s.PlanGraphChanges(ctx, "other", ChangeSet{Source: adminSource, Changes: []GraphChange{{Action: "import_object", Import: &invalid}}})
	requireCode(t, err, "INVALID_IMPORT")
	// Unknown endpoint IDs must not be created implicitly by importing a memory.
	m, err := s.Remember(ctx, "owner", "fact", Write{RequestKey: UUID(), Text: "Fictional", Source: adminSource, Entities: []Entity{{ID: e.ID, Name: e.Name, Kind: e.Kind, Role: "subject"}}})
	if err != nil {
		t.Fatal(err)
	}
	entry := GraphTransferEntry{FormatVersion: 1, Category: "memory", ID: m.ID, Version: m.Version, Payload: m}
	_, err = s.PlanGraphChanges(ctx, "other", ChangeSet{Source: adminSource, Changes: []GraphChange{{Action: "import_object", Import: &entry}}})
	requireCode(t, err, "IMPORT_DEPENDENCY")
	first, err := s.ExportGraph(ctx, "owner", GraphExportQuery{Limit: 1})
	if err != nil || first.NextCursor == "" {
		t.Fatal("missing cursor", err)
	}
	_, err = s.ExportGraph(ctx, "other", GraphExportQuery{Cursor: first.NextCursor})
	requireCode(t, err, "INVALID_CURSOR")
	adminApply(t, s, "owner", GraphChange{Action: "update_entity", ID: e.ID, ExpectedVersion: 1, GivenNames: testGivenNames("Renamed")})
	_, err = s.ExportGraph(ctx, "owner", GraphExportQuery{Cursor: first.NextCursor})
	if err != nil {
		t.Fatalf("snapshot changed after a concurrent write: %v", err)
	}
	// A bad second import rolls back a valid first entry in the same batch.
	valid := collision
	entity := e
	entity.ID = UUID()
	valid.ID = entity.ID
	valid.Payload = entity
	revision := adminClock(t, s, "other")
	_, err = s.PlanGraphChanges(ctx, "other", ChangeSet{Source: adminSource, Changes: []GraphChange{{Action: "import_object", Import: &valid}, {Action: "import_object", Import: &invalid}}})
	requireCode(t, err, "INVALID_IMPORT")
	if adminClock(t, s, "other") != revision {
		t.Fatal("failed import left partial writes")
	}
}
