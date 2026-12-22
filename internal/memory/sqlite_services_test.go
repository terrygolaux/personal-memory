package memory

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestIdentityRenameWithOneThousandMemoriesAndAssertions(t *testing.T) {
	ctx := context.Background()
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "memory.sqlite"))
	e := adminEntity(t, s, "owner", "person", "Fictional person")
	graphType(t, s, "owner", GraphType{Category: "attribute", Name: "SCORE", Description: "Fictional score", SubjectKinds: []string{"person"}, ValueType: "number"})
	first := ""
	for i := 0; i < 1000; i++ {
		m, err := s.Remember(ctx, "owner", "fact", Write{RequestKey: UUID(), Text: "Fictional evidence", Source: adminSource, Entities: []Entity{{ID: e.ID, Name: e.Name, Kind: e.Kind, Role: "subject"}}})
		if err != nil {
			t.Fatal(err)
		}
		if first == "" {
			first = m.ID
		}
		if _, err = s.RememberAssertion(ctx, "owner", AssertionWrite{RequestKey: UUID(), Kind: "attribute", Type: "SCORE", SubjectID: e.ID, Value: i, Source: adminSource}); err != nil {
			t.Fatal(err)
		}
	}
	p := adminPlan(t, s, "owner", GraphChange{Action: "update_entity", ID: e.ID, ExpectedVersion: 1, GivenNames: testGivenNames("Renamed fictional person")})
	if p.Impact.Entities != 1 || p.Impact.Assertions != 0 || p.Impact.Memories != 0 || p.Impact.LinkedViewsRefreshed != 1000 {
		t.Fatalf("unexpected rename impact: %#v", p.Impact)
	}
	w := ApplyGraphPlan{PlanID: p.PlanID, RequestKey: UUID()}
	if _, err := s.ApplyGraphChanges(ctx, "owner", w); err != nil {
		t.Fatal(err)
	}
	d, err := s.Get(ctx, "owner", first)
	if err != nil {
		t.Fatal(err)
	}
	if d.Memory.Version != 1 || len(d.History) != 0 || d.Memory.Entities[0].Name != "Renamed fictional person" {
		t.Fatal("rename changed factual history or left stale labels")
	}
	dependencies, err := s.GraphDependencies(ctx, "owner", DependencyQuery{Category: "entity", ID: e.ID, Limit: 50})
	if err != nil || len(dependencies.Items) != 50 || dependencies.NextCursor == "" {
		t.Fatal("high-degree dependencies are not paginated", err)
	}
}

func TestBatchCreatesReferencesAndConvertsAttributeAtomically(t *testing.T) {
	ctx := context.Background()
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "memory.sqlite"))
	definition := GraphType{Category: "attribute", Name: "SCORE", Description: "Fictional score", SubjectKinds: []string{"person"}, ValueType: "number"}
	p := adminPlan(t, s, "owner",
		GraphChange{Action: "define_type", Category: "attribute", Name: "SCORE", Definition: &definition},
		GraphChange{Action: "create_entity", Ref: "person", Kind: "person", Name: "Fictional A"},
		GraphChange{Action: "create_assertion", Ref: "score", Assertion: &AssertionContent{Kind: "attribute", Type: "SCORE", SubjectID: "$person", Value: 42}},
		GraphChange{Action: "create_memory", Ref: "evidence", Kind: "fact", Memory: &MemoryContent{Text: "Fictional evidence", Entities: []EntityReference{{ID: "$person"}}}},
	)
	if _, err := s.ApplyGraphChanges(ctx, "owner", ApplyGraphPlan{PlanID: p.PlanID, RequestKey: UUID()}); err != nil {
		t.Fatal(err)
	}
	id := p.ChangeSet.Changes[1].ID
	assertionID := p.ChangeSet.Changes[2].ID
	memoryID := p.ChangeSet.Changes[3].ID
	d, err := s.Get(ctx, "owner", memoryID)
	if err != nil || d.Memory.Entities[0].ID != id || d.Memory.Entities[0].Name != "Fictional A" {
		t.Fatal("local memory reference not resolved", err)
	}
	_, err = s.GetAssertion(ctx, "owner", assertionID)
	if err != nil {
		t.Fatal(err)
	}
	definition.ValueType = "string"
	correction := Source{OriginalText: "Fictional request: convert the score to text and correct its evidence"}
	replacement := AssertionContent{Kind: "attribute", Type: "SCORE", SubjectID: id, Value: "42", Source: &Source{OriginalText: "Fictional score is now the text 42"}}
	p, err = s.PlanGraphChanges(ctx, "owner", ChangeSet{Source: correction, Changes: []GraphChange{
		{Action: "update_assertion", ID: assertionID, ExpectedVersion: 1, Assertion: &replacement},
		{Action: "revise_type", Category: "attribute", Name: "SCORE", ExpectedVersion: 1, Definition: &definition},
		{Action: "update_memory", ID: memoryID, ExpectedVersion: 1, Kind: "decision", Memory: &MemoryContent{Text: "Fictional decision to use text scores", Entities: []EntityReference{{ID: id}}}},
	}})
	if err != nil {
		t.Fatal(err)
	}
	if len(p.Impact.Effects) != 3 {
		t.Fatal("missing before/after effects")
	}
	if _, err = s.ApplyGraphChanges(ctx, "owner", ApplyGraphPlan{PlanID: p.PlanID, RequestKey: UUID()}); err != nil {
		t.Fatal(err)
	}
	current, err := s.GetAssertion(ctx, "owner", assertionID)
	if err != nil || current.Assertion.Value != "42" || current.Assertion.ChangeSource == nil || *current.Assertion.ChangeSource != correction || len(current.History) != 0 {
		t.Fatal("conversion lost provenance/history", err)
	}
	history, err := s.GraphHistory(ctx, "owner", HistoryQuery{Category: "assertion", ID: assertionID})
	if err != nil || len(history.Items) != 0 {
		t.Fatal("incorrect version remains in history", err)
	}
	d, err = s.Get(ctx, "owner", memoryID)
	if err != nil || d.Memory.Kind != "decision" || d.Memory.Version != 2 {
		t.Fatal("memory replacement was not atomic", err)
	}
	// Invalid final schema must roll back a valid first operation.
	bad := definition
	bad.ValueType = "boolean"
	_, err = s.PlanGraphChanges(ctx, "owner", ChangeSet{Source: correction, Changes: []GraphChange{{Action: "update_entity", ID: id, ExpectedVersion: 1, GivenNames: testGivenNames("Should roll back")}, {Action: "revise_type", Category: "attribute", Name: "SCORE", ExpectedVersion: 2, Definition: &bad}}})
	requireCode(t, err, "INVALID_GRAPH")
	entity, _ := s.Entity(ctx, "owner", id, 1, "")
	if entity.Entity.Name != "Fictional A" {
		t.Fatal("failed preview leaked a rename")
	}
}

func TestStoredPlansReadDependenciesExpiryAndReplay(t *testing.T) {
	ctx := context.Background()
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "memory.sqlite"))
	e := adminEntity(t, s, "owner", "person", "Fictional A")
	p := adminPlan(t, s, "owner", GraphChange{Action: "update_entity", ID: e.ID, ExpectedVersion: 1, GivenNames: testGivenNames("Renamed A")})
	if _, err := s.Remember(ctx, "owner", "fact", Write{RequestKey: UUID(), Text: "Unrelated fictional fact", Source: adminSource}); err != nil {
		t.Fatal(err)
	}
	w := ApplyGraphPlan{PlanID: p.PlanID, RequestKey: UUID()}
	first, err := s.ApplyGraphChanges(ctx, "owner", w)
	if err != nil {
		t.Fatal("unrelated write invalidated a plan", err)
	}
	replay, err := s.ApplyGraphChanges(ctx, "owner", w)
	if err != nil || Hash(first) != Hash(replay) {
		t.Fatal("stored plan replay changed", err)
	}
	_, err = s.ApplyGraphChanges(ctx, "owner", ApplyGraphPlan{PlanID: p.PlanID, RequestKey: UUID()})
	requireCode(t, err, "PLAN_APPLIED")
	p = adminPlan(t, s, "owner", GraphChange{Action: "update_entity", ID: e.ID, ExpectedVersion: 2, GivenNames: testGivenNames("Another name")})
	if _, err = s.UpdateEntity(ctx, "owner", EntityUpdate{RequestKey: UUID(), ID: e.ID, ExpectedVersion: 2, GivenNames: testGivenNames("Concurrent correction"), Source: adminSource}); err != nil {
		t.Fatal(err)
	}
	_, err = s.ApplyGraphChanges(ctx, "owner", ApplyGraphPlan{PlanID: p.PlanID, RequestKey: UUID()})
	requireCode(t, err, "STALE_PLAN")
	_, err = s.GetGraphPlan(ctx, "other", PlanQuery{PlanID: p.PlanID})
	requireCode(t, err, "PLAN_NOT_FOUND")
	if _, err = s.writer.ExecContext(ctx, "UPDATE graph_plans SET expires_at=? WHERE owner=? AND id=?", time.Now().Add(-time.Hour).UTC().Format(time.RFC3339Nano), "owner", p.PlanID); err != nil {
		t.Fatal(err)
	}
	_, err = s.ApplyGraphChanges(ctx, "owner", ApplyGraphPlan{PlanID: p.PlanID, RequestKey: UUID()})
	requireCode(t, err, "PLAN_EXPIRED")
	// A history-only edit changes the dependency clock, even if the current version is unchanged.
	m, err := s.Remember(ctx, "owner", "fact", Write{RequestKey: UUID(), Text: "Old fictional fact", Source: adminSource})
	if err != nil {
		t.Fatal(err)
	}
	seedMemoryHistory(t, s, "owner", m, 1)
	p = adminPlan(t, s, "owner", GraphChange{Action: "purge_memory", ID: m.ID, ExpectedVersion: 2})
	adminApply(t, s, "owner", GraphChange{Action: "purge_history", Category: "memory", ID: m.ID, ExpectedVersion: 2})
	// Purges discard pending plans as well as sensitive transfer payloads.
	_, err = s.ApplyGraphChanges(ctx, "owner", ApplyGraphPlan{PlanID: p.PlanID, RequestKey: UUID()})
	requireCode(t, err, "PLAN_NOT_FOUND")
}

func TestPlanPreviewPaginatesEffectsWithoutEchoingSources(t *testing.T) {
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "memory.sqlite"))
	changes := []GraphChange{}
	for i := 0; i < 25; i++ {
		changes = append(changes, GraphChange{Action: "create_entity", Kind: "person", Name: "Fictional " + strings.Repeat("x", i+1)})
	}
	p := adminPlan(t, s, "owner", changes...)
	first := PreviewPlan(p, PlanQuery{})
	second := PreviewPlan(p, PlanQuery{Offset: first.NextOffset, Limit: 10})
	third := PreviewPlan(p, PlanQuery{Offset: second.NextOffset, Limit: 10})
	if len(first.Impact.Effects) != 10 || len(second.Impact.Effects) != 10 || len(third.Impact.Effects) != 5 || third.NextOffset != 0 {
		t.Fatal("effect pages incomplete")
	}
	if strings.Contains(JSON(first), adminSource.OriginalText) || strings.Contains(JSON(first), "change_set") {
		t.Fatal("preview echoed raw input/source")
	}
}

func TestTransferSnapshotAndUnorderedAtomicImport(t *testing.T) {
	ctx := context.Background()
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "source.sqlite"))
	target := sqliteTestStore(t, filepath.Join(t.TempDir(), "target.sqlite"))
	a := adminEntity(t, s, "source", "person", "Fictional A")
	b := adminEntity(t, s, "source", "person", "Fictional B")
	graphType(t, s, "source", GraphType{Category: "relation", Name: "KNOWS", Description: "Fictional relation", SubjectKinds: []string{"person"}, ObjectKinds: []string{"person"}})
	if _, err := s.RememberAssertion(ctx, "source", AssertionWrite{RequestKey: UUID(), Kind: "relation", Type: "KNOWS", SubjectID: a.ID, ObjectID: b.ID, Source: adminSource}); err != nil {
		t.Fatal(err)
	}
	adminApply(t, s, "source", GraphChange{Action: "merge_entity", ID: a.ID, ExpectedVersion: 1, TargetID: b.ID})
	first, err := s.ExportGraph(ctx, "source", GraphExportQuery{Limit: 1, RequestKey: UUID()})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.UpdateEntity(ctx, "source", EntityUpdate{RequestKey: UUID(), ID: b.ID, ExpectedVersion: 1, GivenNames: testGivenNames("Later B"), Source: adminSource}); err != nil {
		t.Fatal(err)
	}
	entries := append([]GraphTransferEntry{}, first.Entries...)
	cursor := first.NextCursor
	for cursor != "" {
		p, err := s.ExportGraph(ctx, "source", GraphExportQuery{Cursor: cursor, Limit: 1})
		if err != nil {
			t.Fatal(err)
		}
		entries = append(entries, p.Entries...)
		cursor = p.NextCursor
	}
	if strings.Contains(JSON(entries), "Later B") {
		t.Fatal("snapshot changed across pages")
	}
	start := ImportStart{RequestKey: UUID(), Source: adminSource}
	session, err := target.BeginGraphImport(ctx, "target", start)
	if err != nil {
		t.Fatal(err)
	}
	repeated, err := target.BeginGraphImport(ctx, "target", start)
	if err != nil || repeated.SessionID != session.SessionID {
		t.Fatal("import session replay failed")
	}
	for i := len(entries) - 1; i >= 0; i-- {
		chunk := ImportChunk{SessionID: session.SessionID, Entries: []GraphTransferEntry{entries[i]}}
		if _, err = target.StageGraphImport(ctx, "target", chunk); err != nil {
			t.Fatal(err)
		}
		if _, err = target.StageGraphImport(ctx, "target", chunk); err != nil {
			t.Fatal("chunk replay failed", err)
		}
	}
	visible, err := target.Entities(ctx, "target", EntityQuery{})
	if err != nil || len(visible.Items) != 0 {
		t.Fatal("staged objects leaked", err)
	}
	request := ImportCommit{SessionID: session.SessionID, RequestKey: UUID()}
	result, err := target.CommitGraphImport(ctx, "target", request)
	if err != nil {
		t.Fatal(err)
	}
	replay, err := target.CommitGraphImport(ctx, "target", request)
	if err != nil || Hash(result) != Hash(replay) {
		t.Fatal("import replay failed", err)
	}
	if Hash(entries) != Hash(exportAll(t, target, "target")) {
		t.Fatal("unordered import changed data/history")
	}
	_, err = target.StageGraphImport(ctx, "other", ImportChunk{SessionID: session.SessionID, Entries: entries[:1]})
	requireCode(t, err, "IMPORT_EXPIRED")
}

func TestImportFailureIsAtomicAndSessionsCanBeCancelled(t *testing.T) {
	ctx := context.Background()
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "source.sqlite"))
	target := sqliteTestStore(t, filepath.Join(t.TempDir(), "target.sqlite"))
	e := adminEntity(t, s, "source", "person", "Fictional A")
	graphType(t, s, "source", GraphType{Category: "attribute", Name: "FLAG", Description: "Fictional flag", SubjectKinds: []string{"person"}, ValueType: "boolean"})
	if _, err := s.RememberAssertion(ctx, "source", AssertionWrite{RequestKey: UUID(), Kind: "attribute", Type: "FLAG", SubjectID: e.ID, Value: true, Source: adminSource}); err != nil {
		t.Fatal(err)
	}
	entries := exportAll(t, s, "source")
	session, err := target.BeginGraphImport(ctx, "target", ImportStart{RequestKey: UUID(), Source: adminSource})
	if err != nil {
		t.Fatal(err)
	}
	for i := range entries {
		if entries[i].Category == "assertion" {
			var assertion Assertion
			b, _ := json.Marshal(entries[i].Payload)
			_ = json.Unmarshal(b, &assertion)
			assertion.Value = "invalid boolean"
			entries[i].Payload = assertion
		}
	}
	if _, err = target.StageGraphImport(ctx, "target", ImportChunk{SessionID: session.SessionID, Entries: entries}); err != nil {
		t.Fatal(err)
	}
	_, err = target.CommitGraphImport(ctx, "target", ImportCommit{SessionID: session.SessionID, RequestKey: UUID()})
	requireCode(t, err, "INVALID_VALUE")
	overview, err := target.GraphOverview(ctx, "target")
	if err != nil || len(overview.Counts) != 0 {
		t.Fatal("failed import left business objects", err)
	}
	if _, err = target.CancelGraphTransfer(ctx, "target", TransferCancel{SessionID: session.SessionID}); err != nil {
		t.Fatal(err)
	}
	_, err = target.CommitGraphImport(ctx, "target", ImportCommit{SessionID: session.SessionID, RequestKey: UUID()})
	requireCode(t, err, "IMPORT_EXPIRED")
}

func TestImportMoreThanOneMutationBatchAndMissingDependencyRetry(t *testing.T) {
	ctx := context.Background()
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "memory.sqlite"))
	session, err := s.BeginGraphImport(ctx, "owner", ImportStart{RequestKey: UUID(), Source: adminSource})
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 310; i++ {
		entity := Entity{ID: UUID(), Kind: "person", Name: "Fictional", Role: "subject", Version: 1, Status: "active", Source: &adminSource}
		entry := GraphTransferEntry{FormatVersion: 1, Category: "entity", ID: entity.ID, Version: 1, Payload: entity}
		if _, err = s.StageGraphImport(ctx, "owner", ImportChunk{SessionID: session.SessionID, Entries: []GraphTransferEntry{entry}}); err != nil {
			t.Fatal(err)
		}
	}
	result, err := s.CommitGraphImport(ctx, "owner", ImportCommit{SessionID: session.SessionID, RequestKey: UUID()})
	if err != nil || result.Impact.Entities != 310 || !result.Impact.AffectedTruncated || len(result.Impact.Affected) != 300 {
		t.Fatal("large atomic import failed", err)
	}
	// Missing targets can be staged after a failed publication, without starting over.
	session, err = s.BeginGraphImport(ctx, "other", ImportStart{RequestKey: UUID(), Source: adminSource})
	if err != nil {
		t.Fatal(err)
	}
	target := Entity{ID: UUID(), Kind: "person", Name: "Target", Role: "subject", Version: 1, Status: "active", Source: &adminSource}
	archived := Entity{ID: UUID(), Kind: "person", Name: "Archived", Role: "subject", Version: 1, Status: "archived", MergedInto: target.ID, Source: &adminSource}
	stage := func(entity Entity) {
		t.Helper()
		_, err := s.StageGraphImport(ctx, "other", ImportChunk{SessionID: session.SessionID, Entries: []GraphTransferEntry{{FormatVersion: 1, Category: "entity", ID: entity.ID, Version: 1, Payload: entity}}})
		if err != nil {
			t.Fatal(err)
		}
	}
	stage(archived)
	request := ImportCommit{SessionID: session.SessionID, RequestKey: UUID()}
	_, err = s.CommitGraphImport(ctx, "other", request)
	requireCode(t, err, "IMPORT_DEPENDENCY")
	stage(target)
	if _, err = s.CommitGraphImport(ctx, "other", request); err != nil {
		t.Fatal("missing dependency could not be resumed", err)
	}
}

func TestStrictActionsAndTransferRetention(t *testing.T) {
	ctx := context.Background()
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "memory.sqlite"))
	_, err := s.PlanGraphChanges(ctx, "owner", ChangeSet{Source: adminSource, Changes: []GraphChange{{Action: "set_memory_status", ID: UUID(), ExpectedVersion: 1}}})
	requireCode(t, err, "INVALID_INPUT")
	_, err = s.PlanGraphChanges(ctx, "owner", ChangeSet{Source: adminSource, Changes: []GraphChange{{Action: "create_entity", Name: "Fictional", Kind: "person", Ref: "same"}, {Action: "create_entity", Name: "Other", Kind: "person", Ref: "same"}}})
	requireCode(t, err, "INVALID_REFERENCE")
	for i := 0; i < 8; i++ {
		if _, err = s.BeginGraphImport(ctx, "owner", ImportStart{RequestKey: UUID(), Source: adminSource}); err != nil {
			t.Fatal(err)
		}
	}
	_, err = s.BeginGraphImport(ctx, "owner", ImportStart{RequestKey: UUID(), Source: adminSource})
	requireCode(t, err, "SESSION_LIMIT")
	if _, err = s.writer.ExecContext(ctx, "UPDATE graph_imports SET expires_at=? WHERE owner=?", time.Now().Add(-time.Hour).UTC().Format(time.RFC3339Nano), "owner"); err != nil {
		t.Fatal(err)
	}
	if _, err = s.BeginGraphImport(ctx, "owner", ImportStart{RequestKey: UUID(), Source: adminSource}); err != nil {
		t.Fatal("expired sessions still consume quota", err)
	}
}

func TestRetargetCorrectionSurvivesTransferAndPurgeErasesServiceCopies(t *testing.T) {
	ctx := context.Background()
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "source.sqlite"))
	target := sqliteTestStore(t, filepath.Join(t.TempDir(), "target.sqlite"))
	a := adminEntity(t, s, "owner", "person", "Fictional A")
	b := adminEntity(t, s, "owner", "person", "Fictional B")
	c := adminEntity(t, s, "owner", "person", "Fictional C")
	graphType(t, s, "owner", GraphType{Category: "relation", Name: "KNOWS", Description: "Fictional relation", SubjectKinds: []string{"person"}, ObjectKinds: []string{"person"}})
	original := Source{OriginalText: "Original private evidence SERVICE_PURGE_SENTINEL_791e"}
	reason := Source{OriginalText: "Correction SERVICE_PURGE_SENTINEL_791e: C was intended instead of B"}
	assertion, err := s.RememberAssertion(ctx, "owner", AssertionWrite{RequestKey: UUID(), Kind: "relation", Type: "KNOWS", SubjectID: a.ID, ObjectID: b.ID, Source: original})
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.PlanGraphChanges(ctx, "owner", ChangeSet{Source: reason, Changes: []GraphChange{{Action: "retarget_assertion", ID: assertion.ID, ExpectedVersion: 1, Endpoint: "object", TargetID: c.ID}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.ApplyGraphChanges(ctx, "owner", ApplyGraphPlan{PlanID: p.PlanID, RequestKey: UUID()}); err != nil {
		t.Fatal(err)
	}
	corrected, err := s.GetAssertion(ctx, "owner", assertion.ID)
	if err != nil || corrected.Assertion.Source != original || corrected.Assertion.ChangeSource == nil || *corrected.Assertion.ChangeSource != reason {
		t.Fatal("retarget lost original/correction provenance", err)
	}
	entries := exportAll(t, s, "owner")
	session, err := target.BeginGraphImport(ctx, "target", ImportStart{RequestKey: UUID(), Source: Source{OriginalText: "Different import reason"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if _, err = target.StageGraphImport(ctx, "target", ImportChunk{SessionID: session.SessionID, Entries: []GraphTransferEntry{entry}}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = target.CommitGraphImport(ctx, "target", ImportCommit{SessionID: session.SessionID, RequestKey: UUID()}); err != nil {
		t.Fatal(err)
	}
	history, err := target.GraphHistory(ctx, "target", HistoryQuery{Category: "assertion", ID: assertion.ID})
	if err != nil || history.Items[0].CorrectionSource == nil || *history.Items[0].CorrectionSource != reason {
		t.Fatal("import reason replaced historical correction", err)
	}
	// A pending plan, export snapshot and staged import all contain the private object.
	pending := adminPlan(t, s, "owner", GraphChange{Action: "purge_assertion", ID: assertion.ID, ExpectedVersion: 2})
	exported, err := s.ExportGraph(ctx, "owner", GraphExportQuery{Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	staged, err := s.BeginGraphImport(ctx, "owner", ImportStart{RequestKey: UUID(), Source: adminSource})
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if entry.Category == "assertion" {
			if _, err = s.StageGraphImport(ctx, "owner", ImportChunk{SessionID: staged.SessionID, Entries: []GraphTransferEntry{entry}}); err != nil {
				t.Fatal(err)
			}
		}
	}
	if _, err = s.DeleteAssertion(ctx, "owner", Delete{RequestKey: UUID(), ID: assertion.ID, ExpectedVersion: 2}); err != nil {
		t.Fatal(err)
	}
	_, err = s.GetGraphPlan(ctx, "owner", PlanQuery{PlanID: pending.PlanID})
	requireCode(t, err, "PLAN_NOT_FOUND")
	_, err = s.ExportGraph(ctx, "owner", GraphExportQuery{SessionID: exported.SessionID})
	requireCode(t, err, "EXPORT_EXPIRED")
	_, err = s.CommitGraphImport(ctx, "owner", ImportCommit{SessionID: staged.SessionID, RequestKey: UUID()})
	requireCode(t, err, "IMPORT_EXPIRED")
	snapshot := filepath.Join(t.TempDir(), "purged.sqlite")
	if err = s.Backup(ctx, snapshot); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(raw, []byte("SERVICE_PURGE_SENTINEL_791e")) {
		t.Fatal("purge retained private service/audit copies")
	}
}

func TestTransferRetriesPreserveOpaqueNumbersAndRejectConflicts(t *testing.T) {
	ctx := context.Background()
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "source.sqlite"))
	target := sqliteTestStore(t, filepath.Join(t.TempDir(), "target.sqlite"))
	e := adminEntity(t, s, "owner", "person", "Fictional A")
	graphType(t, s, "owner", GraphType{Category: "attribute", Name: "NUMBER", Description: "Fictional number", SubjectKinds: []string{"person"}, ValueType: "number"})
	if _, err := s.RememberAssertion(ctx, "owner", AssertionWrite{RequestKey: UUID(), Kind: "attribute", Type: "NUMBER", SubjectID: e.ID, Value: json.Number("9007199254740993"), Source: adminSource}); err != nil {
		t.Fatal(err)
	}
	entries := exportAll(t, s, "owner")
	if !strings.Contains(JSON(entries), "9007199254740993") {
		t.Fatal("export rounded an opaque scalar")
	}
	session, err := target.BeginGraphImport(ctx, "target", ImportStart{RequestKey: UUID(), Source: adminSource})
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		request := ImportChunk{SessionID: session.SessionID, Entries: []GraphTransferEntry{entry}}
		if _, err = target.StageGraphImport(ctx, "target", request); err != nil {
			t.Fatal(err)
		}
		raw, _ := json.Marshal(request)
		var roundTrip ImportChunk
		if err = json.Unmarshal(raw, &roundTrip); err != nil {
			t.Fatal(err)
		}
		if _, err = target.StageGraphImport(ctx, "target", roundTrip); err != nil {
			t.Fatal("wire retry changed payload identity", err)
		}
	}
	if _, err = target.CommitGraphImport(ctx, "target", ImportCommit{SessionID: session.SessionID, RequestKey: UUID()}); err != nil {
		t.Fatal(err)
	}
	if Hash(entries) != Hash(exportAll(t, target, "target")) {
		t.Fatal("opaque scalar changed during import")
	}
	session, err = target.BeginGraphImport(ctx, "another", ImportStart{RequestKey: UUID(), Source: adminSource})
	if err != nil {
		t.Fatal(err)
	}
	entry := GraphTransferEntry{FormatVersion: 1, Category: "entity", ID: e.ID, Version: 1, Payload: e}
	if _, err = target.StageGraphImport(ctx, "another", ImportChunk{SessionID: session.SessionID, Entries: []GraphTransferEntry{entry}}); err != nil {
		t.Fatal(err)
	}
	e.Name = "Conflicting payload"
	entry.Payload = e
	_, err = target.StageGraphImport(ctx, "another", ImportChunk{SessionID: session.SessionID, Entries: []GraphTransferEntry{entry}})
	requireCode(t, err, "IMPORT_CONFLICT")
}

func TestGraphV2MigrationSnapshotsAndPreservesBusinessData(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "v2.sqlite")
	s, err := OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close(ctx)
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, ddl := range []string{sqliteSchema, sqliteGraphSchema} {
		if _, err = tx.ExecContext(ctx, ddl); err != nil {
			t.Fatal(err)
		}
	}
	if err = migrateGraphAdmin(ctx, tx); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	record, err := s.Remember(ctx, "owner", "fact", Write{RequestKey: UUID(), Text: "Fictional pre-v3 data", Source: adminSource})
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err = s.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	got, err := s.Get(ctx, "owner", record.ID)
	if err != nil || Hash(got.Memory) != Hash(record) {
		t.Fatal("v3 changed existing business data", err)
	}
	snapshots, err := filepath.Glob(path + ".before-graph-admin-*.sqlite")
	if err != nil || len(snapshots) != 1 {
		t.Fatal("missing v2 recovery snapshot", err)
	}
	before, err := OpenSQLite(snapshots[0])
	if err != nil {
		t.Fatal(err)
	}
	defer before.Close(ctx)
	var version int
	if err = before.reader.QueryRowContext(ctx, "SELECT max(version) FROM graph_migrations").Scan(&version); err != nil || version != 2 {
		t.Fatal("snapshot does not contain the original v2 graph", err)
	}
	if err = s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	again, _ := filepath.Glob(path + ".before-graph-admin-*.sqlite")
	if len(again) != 1 {
		t.Fatal("restart created another backup")
	}
}

func TestStoredPlanPreservesNumericValuesThroughApplyReplayAndHistory(t *testing.T) {
	ctx := context.Background()
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "memory.sqlite"))
	e := adminEntity(t, s, "owner", "person", "Fictional number owner")
	graphType(t, s, "owner", GraphType{Category: "attribute", Name: "NUMBER", Description: "Exact fictional number", SubjectKinds: []string{"person"}, ValueType: "number"})
	p := adminPlan(t, s, "owner", GraphChange{Action: "create_assertion", Assertion: &AssertionContent{Kind: "attribute", Type: "NUMBER", SubjectID: e.ID, Value: json.Number("9007199254740993")}})
	stored, err := s.GetGraphPlan(ctx, "owner", PlanQuery{PlanID: p.PlanID})
	if err != nil || !strings.Contains(JSON(stored), "9007199254740993") {
		t.Fatal("stored preview rounded a number", err)
	}
	w := ApplyGraphPlan{PlanID: p.PlanID, RequestKey: UUID()}
	first, err := s.ApplyGraphChanges(ctx, "owner", w)
	if err != nil {
		t.Fatal(err)
	}
	replay, err := s.ApplyGraphChanges(ctx, "owner", w)
	if err != nil || JSON(first) != JSON(replay) {
		t.Fatal("replay rounded a number", err)
	}
	id := p.ChangeSet.Changes[0].ID
	current, err := s.GetAssertion(ctx, "owner", id)
	if err != nil || JSON(current.Assertion.Value) != "9007199254740993" {
		t.Fatal("read rounded a number", err)
	}
	second := adminEntity(t, s, "owner", "person", "Second fictional number owner")
	p = adminPlan(t, s, "owner", GraphChange{Action: "retarget_assertion", ID: id, ExpectedVersion: 1, Endpoint: "subject", TargetID: second.ID})
	if _, err = s.ApplyGraphChanges(ctx, "owner", ApplyGraphPlan{PlanID: p.PlanID, RequestKey: UUID()}); err != nil {
		t.Fatal(err)
	}
	history, err := s.GraphHistory(ctx, "owner", HistoryQuery{Category: "assertion", ID: id})
	if err != nil || !strings.Contains(JSON(history), "9007199254740993") {
		t.Fatal("history rounded a number", err)
	}
}
