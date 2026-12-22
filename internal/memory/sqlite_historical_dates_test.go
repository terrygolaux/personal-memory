package memory

import (
	"context"
	"path/filepath"
	"testing"
)

func TestHistoricalBirthDateMigrationPreservesEvidence(t *testing.T) {
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "memory.sqlite"))
	ctx := context.Background()
	for _, d := range []GraphType{
		{Category: "attribute", Name: "historical_birth_date", Description: "Historical workaround", SubjectKinds: []string{"person"}, ValueType: "string"},
		{Category: "attribute", Name: "birth_date", Description: "Birth date", SubjectKinds: []string{"person"}, ValueType: "date"},
	} {
		graphType(t, s, "owner", d)
	}
	e := graphEntity(t, s, "owner", "person", "Fictional ancestor")
	source := Source{OriginalText: "Fictional birth certificate", Client: "archives"}
	old, err := s.RememberAssertion(ctx, "owner", AssertionWrite{RequestKey: UUID(), Kind: "attribute", Type: "historical_birth_date", SubjectID: e.ID, Value: "1893-10-16", Source: source})
	if err != nil {
		t.Fatal(err)
	}
	plan := adminPlan(t, s, "owner",
		GraphChange{Action: "migrate_assertion_type", ID: old.ID, ExpectedVersion: old.Version, TargetType: "birth_date"},
		GraphChange{Action: "retire_type", Category: "attribute", Name: "historical_birth_date", ExpectedVersion: 1},
	)
	if plan.Impact.Permanent || plan.Impact.HistoryRowsPurged != 0 || plan.Impact.Assertions != 1 || plan.Impact.Types != 1 {
		t.Fatalf("unexpected migration scope: %+v", plan.Impact)
	}
	preview, err := s.GetAssertion(ctx, "owner", old.ID)
	if err != nil || Hash(preview.Assertion) != Hash(old) {
		t.Fatal("preview mutated the original assertion", err)
	}
	if _, err = s.ApplyGraphChanges(ctx, "owner", ApplyGraphPlan{Plan: plan, RequestKey: UUID()}); err != nil {
		t.Fatal(err)
	}
	detail, err := s.GetAssertion(ctx, "owner", old.ID)
	if err != nil {
		t.Fatal(err)
	}
	got := detail.Assertion
	if got.Type != "birth_date" || got.Version != old.Version+1 || got.Source != source || got.CreatedAt != old.CreatedAt || got.SubjectID != old.SubjectID || got.Value != old.Value || got.ChangeSource == nil || *got.ChangeSource != adminSource {
		t.Fatalf("migration lost identity, value or evidence: %+v", got)
	}
	if len(detail.History) != 1 || Hash(detail.History[0]) != Hash(old) {
		t.Fatalf("original assertion history was not retained: %+v", detail.History)
	}
	// Native historical dates also work in dated events and validity filters.
	if _, err = s.Remember(ctx, "owner", "event", Write{RequestKey: UUID(), Text: "Fictional historical event", OccurredAt: "1893-10-16", Source: source}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.RememberAssertion(ctx, "owner", AssertionWrite{RequestKey: UUID(), Kind: "attribute", Type: "birth_date", SubjectID: e.ID, Value: "1867", ValidFrom: "1867", ValidTo: "1893", Source: source}); err != nil {
		t.Fatal(err)
	}
	page, err := s.SearchGraph(ctx, "owner", GraphQuery{Type: "birth_date", At: "1890"})
	if err != nil || len(page.Items) != 2 {
		t.Fatal("historical validity filter failed", err, page)
	}
	if err = validateGraphValue("1800-02-29", "date"); Code(err) != "INVALID_VALUE" {
		t.Fatal("migration bypassed calendar validation", err)
	}
}
