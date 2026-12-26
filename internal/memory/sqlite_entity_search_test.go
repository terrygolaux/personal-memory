package memory

import (
	"context"
	"fmt"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
)

func TestEntitySearchCreationOrderAcrossPagesAndFilters(t *testing.T) {
	ctx := context.Background()
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "search.sqlite"))
	old := adminEntity(t, s, "owner", "person", "A ancien")
	newest := adminEntity(t, s, "owner", "place", "Z nouveau")
	tie := adminEntity(t, s, "owner", "person", "B même date")
	unknown := adminEntity(t, s, "owner", "person", "C inconnu")
	legacy, err := s.Remember(ctx, "owner", "fact", Write{RequestKey: UUID(), Text: "Fictional legacy identity", Source: adminSource, Entities: []Entity{{Name: "D sans audit", Kind: "person", Role: "subject"}}})
	if err != nil {
		t.Fatal(err)
	}
	unknown2 := legacy.Entities[0]
	foreign := adminEntity(t, s, "foreign", "person", "Autre compte")
	for _, e := range []Entity{old, newest, tie} {
		stamp := "2026-10-01T12:00:00Z"
		if e.ID != old.ID {
			stamp = "2026-10-16T12:00:00Z"
		}
		if _, err := s.writer.ExecContext(ctx, "UPDATE graph_audit SET created_at=? WHERE owner='owner' AND target_id=? AND action='create_entity'", stamp, e.ID); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := s.writer.ExecContext(ctx, "UPDATE graph_audit SET action='import_entity' WHERE owner='owner' AND target_id=?", unknown.ID); err != nil {
		t.Fatal(err)
	}
	aliases := []string{"Nouveau alias"}
	if _, err := s.UpdateEntity(ctx, "owner", EntityUpdate{RequestKey: UUID(), ID: newest.ID, ExpectedVersion: newest.Version, Aliases: &aliases, Source: adminSource}); err != nil {
		t.Fatal(err)
	}
	for order, want := range map[string][]string{
		"created-desc": {tie.ID, newest.ID, old.ID, unknown.ID, unknown2.ID},
		"created-asc":  {old.ID, tie.ID, newest.ID, unknown.ID, unknown2.ID},
		"name":         {old.ID, tie.ID, unknown.ID, unknown2.ID, newest.ID},
	} {
		q := EntityQuery{Limit: 1}
		got := []string{}
		for {
			page, err := s.EntitySearch(ctx, "owner", q, order)
			if err != nil {
				t.Fatal(err)
			}
			for _, e := range page.Items {
				got = append(got, e.ID)
				if e.ID == foreign.ID || (e.ID == unknown.ID || e.ID == unknown2.ID) && page.CreationDates[e.ID] != "" {
					t.Fatal("foreign or imported creation date", page)
				}
				if order != "name" && e.ID == newest.ID && page.CreationDates[e.ID] != "2026-10-16T12:00:00.000Z" {
					t.Fatal("correction changed creation date", page)
				}
			}
			q.Cursor = page.NextCursor
			if q.Cursor == "" {
				break
			}
			if len(got) > 5 {
				t.Fatal("pagination repeated identities", got)
			}
		}
		if !reflect.DeepEqual(got, want) {
			t.Fatal(order, got, want)
		}
	}
	page, err := s.EntitySearch(ctx, "owner", EntityQuery{Name: "nouveau", Kind: "place", Limit: 1}, "created-desc")
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != newest.ID || page.NextCursor != "" {
		t.Fatal("alias/type filter", page, err)
	}
	first, err := s.EntitySearch(ctx, "owner", EntityQuery{Limit: 1}, "created-desc")
	if err != nil || first.NextCursor == "" {
		t.Fatal(first, err)
	}
	for _, tc := range []struct {
		owner, order string
		query        EntityQuery
	}{
		{"owner", "created-asc", EntityQuery{Limit: 1, Cursor: first.NextCursor}},
		{"foreign", "created-desc", EntityQuery{Limit: 1, Cursor: first.NextCursor}},
		{"owner", "created-desc", EntityQuery{Name: "A", Limit: 1, Cursor: first.NextCursor}},
		{"owner", "created-desc", EntityQuery{Kind: "person", Limit: 1, Cursor: first.NextCursor}},
	} {
		if _, err := s.EntitySearch(ctx, tc.owner, tc.query, tc.order); Code(err) != "INVALID_CURSOR" {
			t.Fatal("cursor crossed query/order/owner", err)
		}
	}
	if _, err := s.EntitySearch(ctx, "owner", EntityQuery{}, "unsupported"); Code(err) != "INVALID_QUERY" {
		t.Fatal(err)
	}
}

func TestEntitySearchActivityOrder(t *testing.T) {
	ctx := context.Background()
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "activity.sqlite"))
	graphType(t, s, "owner", GraphType{Category: "attribute", Name: "NOTE", Description: "Fictional note", SubjectKinds: []string{"place"}, ValueType: "string"})
	graphType(t, s, "owner", GraphType{Category: "relation", Name: "NEAR", Description: "Fictional proximity", SubjectKinds: []string{"place"}, ObjectKinds: []string{"place"}})
	first := adminEntity(t, s, "owner", "place", "A")
	second := adminEntity(t, s, "owner", "place", "B")
	third := adminEntity(t, s, "owner", "place", "C")
	foreign := adminEntity(t, s, "foreign", "place", "Autre compte")
	// Each step happens on its own day, so the order never depends on the clock.
	day := 0
	settle := func() {
		t.Helper()
		day++
		if _, err := s.writer.ExecContext(ctx, "UPDATE graph_audit SET created_at=? WHERE created_at>'2026-02'", fmt.Sprintf("2026-01-%02dT12:00:00Z", day)); err != nil {
			t.Fatal(err)
		}
	}
	check := func(step string, want ...string) {
		t.Helper()
		settle()
		got, q := []string{}, EntityQuery{Limit: 1}
		for {
			page, err := s.EntitySearch(ctx, "owner", q, "activity-desc")
			if err != nil || len(page.CreationDates) != 0 {
				t.Fatal(step, page, err)
			}
			for _, e := range page.Items {
				got = append(got, e.ID)
			}
			if q.Cursor = page.NextCursor; q.Cursor == "" || len(got) > len(want) {
				break
			}
		}
		if !reflect.DeepEqual(got, want) || slices.Contains(got, foreign.ID) {
			t.Fatal(step, got, want)
		}
	}
	check("creation", first.ID, second.ID, third.ID)
	note, err := s.RememberAssertion(ctx, "owner", AssertionWrite{RequestKey: UUID(), Kind: "attribute", Type: "NOTE", SubjectID: third.ID, Value: "x", Source: adminSource})
	if err != nil {
		t.Fatal(err)
	}
	check("attribute added", third.ID, first.ID, second.ID)
	aliases := []string{"Bis"}
	if _, err = s.UpdateEntity(ctx, "owner", EntityUpdate{RequestKey: UUID(), ID: second.ID, ExpectedVersion: second.Version, Aliases: &aliases, Source: adminSource}); err != nil {
		t.Fatal(err)
	}
	check("identity updated", second.ID, third.ID, first.ID)
	if _, err = s.RememberAssertion(ctx, "owner", AssertionWrite{RequestKey: UUID(), Kind: "relation", Type: "NEAR", SubjectID: first.ID, ObjectID: third.ID, Source: adminSource}); err != nil {
		t.Fatal(err)
	}
	check("relation ignored", second.ID, third.ID, first.ID)
	apply := func(c GraphChange) {
		t.Helper()
		if _, err := s.ApplyGraphChanges(ctx, "owner", ApplyGraphPlan{RequestKey: UUID(), Plan: adminPlan(t, s, "owner", c)}); err != nil {
			t.Fatal(err)
		}
	}
	apply(GraphChange{Action: "update_assertion", ID: note.ID, ExpectedVersion: note.Version, Assertion: &AssertionContent{Kind: "attribute", Type: "NOTE", SubjectID: third.ID, Value: "y"}})
	check("attribute corrected", third.ID, second.ID, first.ID)
	apply(GraphChange{Action: "merge_entity", ID: first.ID, ExpectedVersion: first.Version, TargetID: second.ID})
	check("merged identity hidden", third.ID, second.ID)
}

func TestEntitySearchRelevanceAcrossPages(t *testing.T) {
	ctx := context.Background()
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "relevance.sqlite"))
	person, err := s.CreateEntity(ctx, "owner", EntityCreate{
		RequestKey: UUID(), Kind: "person", GivenNames: GivenNames{"Terry", "Élodie"}, FamilyName: "Exemple", Source: adminSource,
	})
	if err != nil {
		t.Fatal(err)
	}
	home := adminEntity(t, s, "owner", "place", "Foyer de Terry et Flora")
	secondHome := adminEntity(t, s, "owner", "place", "La maison de Terry")
	other := adminEntity(t, s, "owner", "place", "InterRent")
	adminEntity(t, s, "foreign", "place", "Terr")
	aliases := []string{"Maison Étoilée"}
	if _, err := s.UpdateEntity(ctx, "owner", EntityUpdate{RequestKey: UUID(), ID: home.ID, ExpectedVersion: home.Version, Aliases: &aliases, Source: adminSource}); err != nil {
		t.Fatal(err)
	}

	q := EntityQuery{Name: "terr", Limit: 1}
	wantPages := []string{person.ID, home.ID, secondHome.ID, other.ID}
	for i, want := range wantPages {
		page, err := s.EntitySearch(ctx, "owner", q, "relevance")
		if err != nil || len(page.Items) != 1 || page.Items[0].ID != want || (page.NextCursor != "") != (i < len(wantPages)-1) {
			t.Fatalf("page %d: %+v, %v", i, page, err)
		}
		q.Cursor = page.NextCursor
		if i == 0 {
			if _, err := s.EntitySearch(ctx, "owner", q, "name"); Code(err) != "INVALID_CURSOR" {
				t.Fatal("relevance cursor reused with another sort", err)
			}
		}
	}
	for _, tc := range []struct{ query, kind, order, want string }{
		{"flor terr", "", "relevance", home.ID},
		{"etoil mais", "place", "relevance", home.ID},
		{"ELODIE exe", "", "relevance", person.ID},
		{"terr", "person", "name", person.ID},
		{"etoil", "place", "created-desc", home.ID},
	} {
		page, err := s.EntitySearch(ctx, "owner", EntityQuery{Name: tc.query, Kind: tc.kind}, tc.order)
		if err != nil || len(page.Items) != 1 || page.Items[0].ID != tc.want {
			t.Fatalf("%q: %+v, %v", tc.query, page, err)
		}
	}
	legacy, err := s.Entities(ctx, "owner", EntityQuery{Name: "terr"})
	if err != nil || len(legacy.Items) != 1 || legacy.Items[0].ID != person.ID {
		t.Fatal("legacy lookup lost prefix semantics", legacy, err)
	}
}

func TestEntitySearchToleratesTypingErrors(t *testing.T) {
	ctx := context.Background()
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "typos.sqlite"))
	terry := adminEntity(t, s, "owner", "person", "Terry Exemple")
	jean := adminEntity(t, s, "owner", "person", "Jean-Pierre Fictif")
	christine := adminEntity(t, s, "owner", "person", "Christine Imaginaire")
	land := adminEntity(t, s, "owner", "place", "Territoire 2024")
	heart := adminEntity(t, s, "owner", "place", "Sacré-Cœur")
	adminEntity(t, s, "foreign", "person", "Terri")
	for _, tc := range []struct {
		query, kind, order string
		want               []string
	}{
		{"tery", "", "relevance", []string{terry.ID, land.ID}},  // whole word before beginning of word
		{"terrry", "", "relevance", []string{terry.ID}},         // extra letter
		{"tarry", "", "relevance", []string{terry.ID}},          // wrong letter
		{"etrry exemple", "", "relevance", []string{}},          // short term, wrong first letter
		{"tery exmeple", "", "relevance", []string{terry.ID}},   // one error in each term
		{"kristine", "", "relevance", []string{christine.ID}},   // two errors in a long term
		{"jeanpierre", "", "relevance", []string{jean.ID}},      // joined compound
		{"sacre coeur", "", "relevance", []string{heart.ID}},    // ligature
		{"terri", "", "relevance", []string{land.ID, terry.ID}}, // direct match first
		{"terri", "", "name", []string{land.ID}},                // direct matches only
		{"terri", "person", "name", []string{terry.ID}},         // fallback respects the type
		{"terrry", "", "created-desc", []string{terry.ID}},      // fallback by date
		{"2025", "", "relevance", []string{}},                   // numbers stay exact
		{"tey", "", "relevance", []string{}},                    // short terms stay exact
		{"terry inconnu", "", "relevance", []string{}},          // every term is required
	} {
		q := EntityQuery{Name: tc.query, Kind: tc.kind, Limit: 1}
		got := []string{}
		for {
			page, err := s.EntitySearch(ctx, "owner", q, tc.order)
			if err != nil {
				t.Fatalf("%q: %v", tc.query, err)
			}
			for _, e := range page.Items {
				got = append(got, e.ID)
			}
			if q.Cursor = page.NextCursor; q.Cursor == "" || len(got) > 5 {
				break
			}
		}
		if !reflect.DeepEqual(got, tc.want) {
			t.Errorf("%q by %s: got %v, want %v", tc.query, tc.order, got, tc.want)
		}
	}
	if legacy, err := s.Entities(ctx, "owner", EntityQuery{Name: "tery"}); err != nil || len(legacy.Items) != 0 {
		t.Fatal("literal lookup became approximate", legacy, err)
	}
}
