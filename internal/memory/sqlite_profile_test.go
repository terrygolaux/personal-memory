package memory

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func TestEntityProfileEvidenceAndEndpointRoles(t *testing.T) {
	ctx := context.Background()
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "memory.sqlite"))
	person := adminEntity(t, s, "owner", "person", "Élodie fictive")
	peer := adminEntity(t, s, "owner", "person", "Alice fictive")
	school := adminEntity(t, s, "owner", "organization", "École fictive")
	aliases := []string{person.Name, "Lolo fictive"}
	if _, err := s.UpdateEntity(ctx, "owner", EntityUpdate{RequestKey: UUID(), ID: person.ID, ExpectedVersion: 1, Aliases: &aliases, Source: adminSource}); err != nil {
		t.Fatal(err)
	}
	graphType(t, s, "owner", GraphType{Category: "relation", Name: "TEACHES", Description: "Fictional teaching", SubjectKinds: []string{"person"}, ObjectKinds: []string{"person"}})
	graphType(t, s, "owner", GraphType{Category: "attribute", Name: "SCORE", Description: "Fictional number", SubjectKinds: []string{"person"}, ValueType: "number"})
	source := Source{OriginalText: "Fictional source preserved exactly"}
	m, err := s.Remember(ctx, "owner", "fact", Write{RequestKey: UUID(), Text: "Fictional preference", ValidFrom: "2025", ValidTo: "2025", Source: source, Entities: []Entity{{ID: person.ID, Name: person.Name, Kind: "person", Role: "subject"}}})
	if err != nil {
		t.Fatal(err)
	}
	correction := Source{OriginalText: "Fictional corrected evidence"}
	m, err = s.Revise(ctx, "owner", Revision{RequestKey: UUID(), ID: m.ID, ExpectedVersion: 1, Text: "Corrected fictional preference", Source: correction})
	if err != nil {
		t.Fatal(err)
	}
	writes := []AssertionWrite{
		{Kind: "relation", Type: "TEACHES", SubjectID: peer.ID, ObjectID: person.ID, ContextID: school.ID, PeriodLabel: "2025-2026"},
		{Kind: "relation", Type: "TEACHES", SubjectID: person.ID, ObjectID: peer.ID, PeriodLabel: "2026-2027"},
		{Kind: "relation", Type: "TEACHES", SubjectID: peer.ID, ObjectID: peer.ID, ContextID: person.ID},
		{Kind: "attribute", Type: "SCORE", SubjectID: person.ID, Value: json.Number("9007199254740993")},
		{Kind: "attribute", Type: "SCORE", SubjectID: person.ID, Value: json.Number("7")},
	}
	for _, w := range writes {
		w.RequestKey, w.Source = UUID(), source
		if _, err = s.RememberAssertion(ctx, "owner", w); err != nil {
			t.Fatal(err)
		}
	}
	profile, err := s.EntityProfile(ctx, "owner", EntityProfileQuery{Name: "LOLO FICTIVE"})
	if err != nil {
		t.Fatal(err)
	}
	if profile.Entity.ID != person.ID || profile.Assertions == nil || len(profile.Assertions.Items) != 5 || len(profile.Memories.Items) != 1 || len(profile.RelatedEntities) != 2 {
		t.Fatalf("incomplete profile: %s", JSON(profile))
	}
	if Hash(profile.Memories.Items[0]) != Hash(m) || profile.Memories.Items[0].ChangeSource == nil {
		t.Fatal("memory dates, evidence or correction changed")
	}
	for _, a := range profile.Assertions.Items {
		if a.Source != source {
			t.Fatal("assertion source changed")
		}
	}
	if !strings.Contains(JSON(profile), "9007199254740993") || !strings.Contains(JSON(profile), "2025-2026") || !strings.Contains(JSON(profile), "2026-2027") {
		t.Fatal("number or successive periods lost")
	}
	for _, label := range profile.RelatedEntities {
		if label.ID != peer.ID && label.ID != school.ID {
			t.Fatal("unrelated endpoint included")
		}
	}
	// An active row with old validity is preserved; the reader must not silently choose a current truth.
	if profile.Memories.Items[0].ValidTo != "2025" {
		t.Fatal("past evidence filtered or rewritten")
	}
}

func TestEntityProfileResolutionIsolationAndMergeRedirections(t *testing.T) {
	ctx := context.Background()
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "memory.sqlite"))
	a := adminEntity(t, s, "owner", "person", "Same name")
	b := adminEntity(t, s, "owner", "place", "Other name")
	aliases := []string{"Same name"}
	if _, err := s.UpdateEntity(ctx, "owner", EntityUpdate{RequestKey: UUID(), ID: b.ID, ExpectedVersion: 1, Aliases: &aliases, Source: adminSource}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.EntityProfile(ctx, "owner", EntityProfileQuery{Name: "Same name"}); Code(err) != "AMBIGUOUS_ENTITY" {
		t.Fatal("name/alias collision silently resolved", err)
	}
	p, err := s.EntityProfile(ctx, "owner", EntityProfileQuery{Name: "same NAME", Kind: "person"})
	if err != nil || p.Entity.ID != a.ID {
		t.Fatal("kind did not disambiguate", err)
	}
	for _, q := range []EntityProfileQuery{{}, {ID: a.ID, Name: a.Name}, {ID: a.ID, Kind: "person"}, {ID: "bad"}, {ID: a.ID, Limit: -1}, {ID: a.ID, GraphLimit: 51}, {ID: a.ID, GraphCursor: "bad"}} {
		if _, err := s.EntityProfile(ctx, "owner", q); err == nil {
			t.Fatalf("invalid query accepted: %+v", q)
		}
	}
	for _, q := range []EntityProfileQuery{{ID: a.ID}, {Name: a.Name}} {
		if _, err := s.EntityProfile(ctx, "other-owner", q); Code(err) != "NOT_FOUND" {
			t.Fatal("profile crossed owner boundary", err)
		}
	}
	if _, err := s.EntityProfile(ctx, "owner", EntityProfileQuery{Name: "Same"}); Code(err) != "NOT_FOUND" {
		t.Fatal("prefix silently resolved", err)
	}
	adminApply(t, s, "owner", GraphChange{Action: "merge_entity", ID: a.ID, TargetID: b.ID, ExpectedVersion: 1})
	p, err = s.EntityProfile(ctx, "owner", EntityProfileQuery{Name: a.Name, Kind: "person"})
	if err != nil || p.Entity.Status != "merged" || p.Entity.MergedInto != b.ID {
		t.Fatal("merge redirection not resolved", err)
	}

	p, err = s.EntityProfile(ctx, "owner", EntityProfileQuery{ID: a.ID})
	if err != nil || p.Entity.Status != "merged" {
		t.Fatal("merged ID lookup changed", err)
	}
}

func TestEntityProfileIndependentPaginationAfterDeletion(t *testing.T) {
	ctx := context.Background()
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "memory.sqlite"))
	e := adminEntity(t, s, "owner", "person", "Fictional person")
	other := adminEntity(t, s, "owner", "person", "Unrelated person")
	graphType(t, s, "owner", GraphType{Category: "attribute", Name: "FLAG", Description: "Fictional flag", SubjectKinds: []string{"person"}, ValueType: "boolean"})
	for i := 0; i < 3; i++ {
		m, err := s.Remember(ctx, "owner", "fact", Write{RequestKey: UUID(), Text: fmt.Sprintf("Fictional %d", i), Source: adminSource, Entities: []Entity{{ID: e.ID, Name: e.Name, Kind: e.Kind, Role: "subject"}}})
		if err != nil {
			t.Fatal(err)
		}
		w := AssertionWrite{RequestKey: UUID(), Kind: "attribute", Type: "FLAG", SubjectID: e.ID, Value: false, Source: adminSource}
		a, err := s.RememberAssertion(ctx, "owner", w)
		if err != nil {
			t.Fatal(err)
		}
		if i == 2 {
			if _, err := s.Delete(ctx, "owner", Delete{RequestKey: UUID(), ID: m.ID, ExpectedVersion: 1}); err != nil {
				t.Fatal(err)
			}
			if _, err := s.DeleteAssertion(ctx, "owner", Delete{RequestKey: UUID(), ID: a.ID, ExpectedVersion: 1}); err != nil {
				t.Fatal(err)
			}
		}
	}
	first, err := s.EntityProfile(ctx, "owner", EntityProfileQuery{ID: e.ID, Limit: 1, GraphLimit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if first.Memories.NextCursor == "" || first.Assertions.NextCursor == "" {
		t.Fatal("missing independent cursors")
	}
	second, err := s.EntityProfile(ctx, "owner", EntityProfileQuery{ID: e.ID, Limit: 1, GraphLimit: 1, Cursor: first.Memories.NextCursor, GraphCursor: first.Assertions.NextCursor})
	if err != nil {
		t.Fatal(err)
	}
	if second.Memories.Items[0].ID == first.Memories.Items[0].ID || second.Assertions.Items[0].ID == first.Assertions.Items[0].ID || second.Memories.NextCursor != "" || second.Assertions.NextCursor != "" {
		t.Fatal("pagination repeated/skipped records or included deleted objects")
	}
	graphOnly, err := s.EntityProfile(ctx, "owner", EntityProfileQuery{ID: e.ID, Limit: 1, GraphLimit: 1, GraphCursor: first.Assertions.NextCursor})
	if err != nil || graphOnly.Memories.Items[0].ID != first.Memories.Items[0].ID || graphOnly.Assertions.Items[0].ID != second.Assertions.Items[0].ID {
		t.Fatal("section cursors are coupled", err)
	}
	selectedGraph, err := s.EntityProfile(ctx, "owner", EntityProfileQuery{ID: e.ID, Sections: []string{"assertions"}, GraphLimit: 1, GraphCursor: first.Assertions.NextCursor})
	if err != nil || len(selectedGraph.Memories.Items) != 0 || selectedGraph.Assertions.Items[0].ID != second.Assertions.Items[0].ID {
		t.Fatal("could not continue only the remaining graph section", err)
	}
	selectedMemories, err := s.EntityProfile(ctx, "owner", EntityProfileQuery{ID: e.ID, Sections: []string{"memories"}, Limit: 1, Cursor: first.Memories.NextCursor})
	if err != nil || selectedMemories.Assertions != nil || selectedMemories.Memories.Items[0].ID != second.Memories.Items[0].ID {
		t.Fatal("could not continue only the remaining memory section", err)
	}
	for _, q := range []EntityProfileQuery{
		{ID: other.ID, Limit: 1, GraphLimit: 1, Cursor: first.Memories.NextCursor},
		{ID: other.ID, Limit: 1, GraphLimit: 1, GraphCursor: first.Assertions.NextCursor},
		{ID: e.ID, Limit: 1, GraphLimit: 2, GraphCursor: first.Assertions.NextCursor},
	} {
		if _, err := s.EntityProfile(ctx, "owner", q); Code(err) != "INVALID_CURSOR" {
			t.Fatal("cursor reused with different filters", err)
		}
	}
	all, err := s.EntityProfile(ctx, "owner", EntityProfileQuery{ID: e.ID})
	if err != nil || len(all.Memories.Items) != 2 || len(all.Assertions.Items) != 2 {
		t.Fatal("deleted objects remained in the profile", err)
	}
	selectedAll, err := s.EntityProfile(ctx, "owner", EntityProfileQuery{ID: e.ID, Sections: []string{"assertions"}, GraphType: "FLAG"})
	if err != nil || len(selectedAll.Assertions.Items) != 2 || len(selectedAll.Memories.Items) != 0 {
		t.Fatal("deleted assertion remained in selected profile", err)
	}
}

func TestEntityProfileByteBudgetResumesWithoutLoss(t *testing.T) {
	ctx := context.Background()
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "memory.sqlite"))
	e := adminEntity(t, s, "owner", "person", "Fictional hub")
	graphType(t, s, "owner", GraphType{Category: "relation", Name: "KNOWS", Description: "Fictional connection", SubjectKinds: []string{"person"}, ObjectKinds: []string{"person"}})
	for i := 0; i < 55; i++ {
		peer := adminEntity(t, s, "owner", "person", fmt.Sprintf("%03d%s", i, strings.Repeat("é", 78)))
		contextEntity := adminEntity(t, s, "owner", "place", fmt.Sprintf("%03d%s", i, strings.Repeat("x", 157)))
		if _, err := s.RememberAssertion(ctx, "owner", AssertionWrite{RequestKey: UUID(), Kind: "relation", Type: "KNOWS", SubjectID: e.ID, ObjectID: peer.ID, ContextID: contextEntity.ID, Source: adminSource}); err != nil {
			t.Fatal(err)
		}
		if i < 8 {
			if _, err := s.Remember(ctx, "owner", "fact", Write{RequestKey: UUID(), Text: strings.Repeat("é", 2000), Source: Source{OriginalText: strings.Repeat("s", 4000)}, Entities: []Entity{{ID: e.ID, Kind: e.Kind, Name: e.Name, Role: "subject"}}}); err != nil {
				t.Fatal(err)
			}
		}
	}
	q := EntityProfileQuery{ID: e.ID, Limit: 50, GraphLimit: 50}
	seenMem, seenGraph := map[string]bool{}, map[string]bool{}
	memDone, graphDone := false, false
	for i := 0; i < 20; i++ {
		p, err := s.EntityProfile(ctx, "owner", q)
		if err != nil {
			t.Fatal(err)
		}
		if size := len(JSON(p)); size > 64000 {
			t.Fatalf("profile exceeds MCP budget: %d", size)
		}
		if i == 0 && (p.Memories.NextCursor == "" || p.Assertions.NextCursor == "") {
			t.Fatal("byte budget silently truncated sections")
		}
		if i == 0 {
			raw, err := s.SearchGraph(ctx, "owner", GraphQuery{EntityID: e.ID, Limit: 50})
			if err != nil || len(p.Assertions.Items) >= len(raw.Items) {
				t.Fatal("fixture did not exercise the label-inclusive byte budget", err)
			}
		}
		labels := map[string]bool{e.ID: true}
		for _, label := range p.RelatedEntities {
			labels[label.ID] = true
		}
		for _, a := range p.Assertions.Items {
			if !labels[a.SubjectID] || !labels[a.ObjectID] || !labels[a.ContextID] {
				t.Fatal("missing endpoint label")
			}
			if !graphDone {
				if seenGraph[a.ID] {
					t.Fatal("assertion repeated at byte boundary")
				}
				seenGraph[a.ID] = true
			}
		}
		if !memDone {
			for _, m := range p.Memories.Items {
				if seenMem[m.ID] {
					t.Fatal("memory repeated at byte boundary")
				}
				seenMem[m.ID] = true
			}
		}
		if p.Memories.NextCursor == "" {
			memDone = true
		} else if !memDone {
			q.Cursor = p.Memories.NextCursor
		}
		if p.Assertions.NextCursor == "" {
			graphDone = true
		} else if !graphDone {
			q.GraphCursor = p.Assertions.NextCursor
		}
		if memDone && graphDone {
			break
		}
	}
	if len(seenMem) != 8 || len(seenGraph) != 55 {
		t.Fatalf("lost items: %d memories, %d assertions", len(seenMem), len(seenGraph))
	}
	q = EntityProfileQuery{ID: e.ID, Sections: []string{"assertions"}, GraphType: "KNOWS", GraphLimit: 50}
	filteredSeen := map[string]bool{}
	for {
		p, err := s.EntityProfile(ctx, "owner", q)
		if err != nil {
			t.Fatal(err)
		}
		if len(JSON(p)) > 64000 {
			t.Fatal("filtered profile exceeds MCP budget")
		}
		for _, a := range p.Assertions.Items {
			if filteredSeen[a.ID] || !seenGraph[a.ID] {
				t.Fatal("filtered byte pagination repeated/unexpected assertion")
			}
			filteredSeen[a.ID] = true
		}
		if p.Assertions.NextCursor == "" {
			break
		}
		q.GraphCursor = p.Assertions.NextCursor
	}
	if len(filteredSeen) != 55 {
		t.Fatal("filtered byte pagination lost assertions")
	}
}

func TestEntityProfileSnapshotDuringConcurrentRename(t *testing.T) {
	ctx := context.Background()
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "memory.sqlite"))
	hub := adminEntity(t, s, "owner", "person", "Fictional hub")
	peer := adminEntity(t, s, "owner", "person", "Fictional peer")
	graphType(t, s, "owner", GraphType{Category: "relation", Name: "KNOWS", Description: "Fictional connection", SubjectKinds: []string{"person"}, ObjectKinds: []string{"person"}})
	if _, err := s.Remember(ctx, "owner", "fact", Write{RequestKey: UUID(), Text: "Fictional connection", Source: adminSource, Entities: []Entity{{ID: hub.ID, Kind: hub.Kind, Name: hub.Name, Role: "subject"}, {ID: peer.ID, Kind: peer.Kind, Name: peer.Name, Role: "participant"}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.RememberAssertion(ctx, "owner", AssertionWrite{RequestKey: UUID(), Kind: "relation", Type: "KNOWS", SubjectID: hub.ID, ObjectID: peer.ID, Source: adminSource}); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		version := int64(1)
		for i := 0; i < 50; i++ {
			_, err := s.UpdateEntity(ctx, "owner", EntityUpdate{RequestKey: UUID(), ID: peer.ID, ExpectedVersion: version, GivenNames: testGivenNames(fmt.Sprintf("Fictional peer %d", i)), Source: adminSource})
			if err != nil {
				done <- err
				return
			}
			version++
		}
		done <- nil
	}()
	// Drain the writer before test cleanup even if a snapshot assertion fails.
	defer func() {
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	for i := 0; i < 50; i++ {
		p, err := s.EntityProfile(ctx, "owner", EntityProfileQuery{ID: hub.ID})
		if err != nil {
			t.Fatal(err)
		}
		if len(p.RelatedEntities) != 1 {
			t.Fatal("missing peer label")
		}
		for _, e := range p.Memories.Items[0].Entities {
			if e.ID == peer.ID && e.Name != p.RelatedEntities[0].Name {
				t.Fatal("mixed snapshots across memory and graph endpoint labels")
			}
		}
	}
}
