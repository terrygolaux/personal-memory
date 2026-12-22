package memory

import (
	"context"
	"path/filepath"
	"testing"
)

func TestSQLiteCorrectionsSeparateEvidenceFromChangeSource(t *testing.T) {
	for _, mode := range []string{"direct", "batch_inherited", "batch_explicit"} {
		t.Run(mode, func(t *testing.T) {
			ctx := context.Background()
			s := sqliteTestStore(t, filepath.Join(t.TempDir(), "source.sqlite"))
			e := adminEntity(t, s, "owner", "person", "Élodie fictive")
			graphType(t, s, "owner", GraphType{Category: "attribute", Name: "birth_period", Description: "Fictional birth period", SubjectKinds: []string{"person"}, ValueType: "date"})
			original := Source{OriginalText: "Élodie fictive est née en 1970.", Client: "fixture"}
			correction := Source{OriginalText: "Correction : elle est née en février 1971.", Client: "fixture"}
			proof := Source{OriginalText: "Le document fictif confirme une naissance en février 1971.", Client: "fixture document"}
			m, err := s.Remember(ctx, "owner", "event", Write{RequestKey: UUID(), Text: original.OriginalText, OccurredAt: "1970", Source: original, Entities: []Entity{{ID: e.ID, Name: e.Name, Kind: e.Kind, Role: "subject"}}})
			if err != nil {
				t.Fatal(err)
			}
			a, err := s.RememberAssertion(ctx, "owner", AssertionWrite{RequestKey: UUID(), Kind: "attribute", Type: "birth_period", SubjectID: e.ID, Value: "1970", Source: original})
			if err != nil {
				t.Fatal(err)
			}
			date := "1971-02"
			text := "Élodie fictive est née en février 1971."
			wantSource := original
			if mode == "direct" {
				w := Revision{RequestKey: UUID(), ID: m.ID, ExpectedVersion: m.Version, Text: text, OccurredAt: &date, Source: correction}
				first, err := s.Revise(ctx, "owner", w)
				if err != nil {
					t.Fatal(err)
				}
				replayed, err := s.Revise(ctx, "owner", w)
				if err != nil || Hash(first) != Hash(replayed) {
					t.Fatal("memory correction replay changed evidence", err)
				}
				key := UUID()
				aw := AssertionRevision{RequestKey: key, ID: a.ID, ExpectedVersion: a.Version, Replacement: AssertionWrite{RequestKey: key, Kind: "attribute", Type: a.Type, SubjectID: e.ID, Value: date, Source: correction}}
				assertion, err := s.ReviseAssertion(ctx, "owner", aw)
				if err != nil {
					t.Fatal(err)
				}
				assertionReplay, err := s.ReviseAssertion(ctx, "owner", aw)
				if err != nil || Hash(assertion) != Hash(assertionReplay) {
					t.Fatal("assertion correction replay changed evidence", err)
				}
			} else {
				mc := MemoryContent{Text: text, OccurredAt: date, Entities: []EntityReference{{ID: e.ID, Role: "subject"}}}
				ac := AssertionContent{Kind: "attribute", Type: a.Type, SubjectID: e.ID, Value: date}
				if mode == "batch_explicit" {
					mc.Source, ac.Source = &proof, &proof
					wantSource = proof
				}
				p, err := s.PlanGraphChanges(ctx, "owner", ChangeSet{Source: correction, Changes: []GraphChange{
					{Action: "update_memory", ID: m.ID, ExpectedVersion: m.Version, Memory: &mc},
					{Action: "update_assertion", ID: a.ID, ExpectedVersion: a.Version, Assertion: &ac},
				}})
				if err != nil {
					t.Fatal(err)
				}
				preview, err := s.Get(ctx, "owner", m.ID)
				if err != nil || Hash(preview.Memory) != Hash(m) {
					t.Fatal("preview changed factual evidence", err)
				}
				w := ApplyGraphPlan{RequestKey: UUID(), PlanID: p.PlanID}
				first, err := s.ApplyGraphChanges(ctx, "owner", w)
				if err != nil {
					t.Fatal(err)
				}
				replayed, err := s.ApplyGraphChanges(ctx, "owner", w)
				if err != nil || Hash(first) != Hash(replayed) {
					t.Fatal("batch correction replay changed evidence", err)
				}
			}
			detail, err := s.Get(ctx, "owner", m.ID)
			if err != nil {
				t.Fatal(err)
			}
			if detail.Memory.Source != wantSource || detail.Memory.ChangeSource == nil || *detail.Memory.ChangeSource != correction || detail.Memory.Version != 2 || detail.Memory.Text != text || detail.Memory.OccurredAt != date || len(detail.History) != 0 {
				t.Fatalf("memory lost original evidence, correction or date precision: %s", JSON(detail))
			}
			assertion, err := s.GetAssertion(ctx, "owner", a.ID)
			if err != nil {
				t.Fatal(err)
			}
			if assertion.Assertion.Source != wantSource || assertion.Assertion.ChangeSource == nil || *assertion.Assertion.ChangeSource != correction || assertion.Assertion.Version != 2 || assertion.Assertion.Value != date || len(assertion.History) != 0 {
				t.Fatalf("assertion lost original evidence or added detail: %s", JSON(assertion))
			}
			for category, id := range map[string]string{"memory": m.ID, "assertion": a.ID} {
				history, err := s.GraphHistory(ctx, "owner", HistoryQuery{Category: category, ID: id})
				if err != nil || len(history.Items) != 0 {
					t.Fatal("replaced version remains in full history", category, err)
				}
			}
			// A transfer must preserve both pieces of evidence, not replace them
			// with the statement authorizing the import.
			entries := exportAll(t, s, "owner")
			target := sqliteTestStore(t, filepath.Join(t.TempDir(), "target.sqlite"))
			changes := make([]GraphChange, 0, len(entries))
			for i := range entries {
				changes = append(changes, GraphChange{Action: "import_object", Import: &entries[i]})
			}
			adminApply(t, target, "copy", changes...)
			if Hash(exportAll(t, target, "copy")) != Hash(entries) {
				t.Fatal("export/import changed factual or correction evidence")
			}
		})
	}
}
