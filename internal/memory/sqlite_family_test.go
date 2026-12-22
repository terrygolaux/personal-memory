package memory

import (
	"context"
	"path/filepath"
	"testing"
)

func TestFamilyPageExplicitLinksPaginationAndIsolation(t *testing.T) {
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "family.sqlite"))
	ctx := context.Background()
	p := graphEntity(t, s, "owner", "person", "Fictional root")
	q := graphEntity(t, s, "owner", "person", "Fictional relative")
	other := graphEntity(t, s, "owner", "person", "Fictional unrelated")
	foreign := graphEntity(t, s, "foreign", "person", "Private identity")
	commune := graphEntity(t, s, "owner", "place", "Fictional commune")
	for _, name := range []string{"EST_PARENT_DE", "EST_MARIE_AVEC", "KNOWS"} {
		graphType(t, s, "owner", GraphType{Category: "relation", Name: name, Description: name, SubjectKinds: []string{"person"}, ObjectKinds: []string{"person"}})
	}
	for _, name := range []string{"EST_NE_DANS_COMMUNE", "EST_DECEDE_DANS_COMMUNE", "RESIDE_A"} {
		graphType(t, s, "owner", GraphType{Category: "relation", Name: name, Description: name, SubjectKinds: []string{"person"}, ObjectKinds: []string{"place"}})
	}
	graphType(t, s, "owner", GraphType{Category: "attribute", Name: "birth_date", Description: "Fictional birth", SubjectKinds: []string{"person"}, ValueType: "date"})
	for _, name := range []string{"sex"} {
		graphType(t, s, "owner", GraphType{Category: "attribute", Name: name, Description: "Fictional biographical field", SubjectKinds: []string{"person"}, ValueType: "string"})
	}
	write := func(a AssertionWrite) Assertion {
		t.Helper()
		a.RequestKey, a.Source = UUID(), Source{OriginalText: "Fictional family evidence"}
		out, err := s.RememberAssertion(ctx, "owner", a)
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	for range 60 {
		write(AssertionWrite{Kind: "relation", Type: "KNOWS", SubjectID: p.ID, ObjectID: q.ID})
	}
	for range 52 {
		write(AssertionWrite{Kind: "relation", Type: "EST_PARENT_DE", SubjectID: q.ID, ObjectID: p.ID})
	}
	write(AssertionWrite{Kind: "attribute", Type: "birth_date", SubjectID: p.ID, Value: "1990"})
	birthPlace := write(AssertionWrite{Kind: "relation", Type: "EST_NE_DANS_COMMUNE", SubjectID: p.ID, ObjectID: commune.ID})
	deathPlace := write(AssertionWrite{Kind: "relation", Type: "EST_DECEDE_DANS_COMMUNE", SubjectID: p.ID, ObjectID: commune.ID})
	write(AssertionWrite{Kind: "relation", Type: "RESIDE_A", SubjectID: p.ID, ObjectID: commune.ID})
	write(AssertionWrite{Kind: "relation", Type: "EST_NE_DANS_COMMUNE", SubjectID: q.ID, ObjectID: commune.ID})
	write(AssertionWrite{Kind: "relation", Type: "EST_PARENT_DE", SubjectID: q.ID, ObjectID: other.ID, ContextID: p.ID})
	retired := write(AssertionWrite{Kind: "relation", Type: "EST_MARIE_AVEC", SubjectID: p.ID, ObjectID: q.ID})
	key := UUID()
	_, err := s.DeleteAssertion(ctx, "owner", Delete{RequestKey: key, ID: retired.ID, ExpectedVersion: retired.Version})
	if err != nil {
		t.Fatal(err)
	}
	for field, value := range map[string]string{"sex": "female"} {
		write(AssertionWrite{Kind: "attribute", Type: field, SubjectID: p.ID, Value: value})
	}
	if _, err := s.UpdateEntity(ctx, "owner", EntityUpdate{RequestKey: UUID(), ID: p.ID, ExpectedVersion: 1, GivenNames: testGivenNames("Camille Alex"), FamilyName: testNamePart("Exemple"), Source: adminSource}); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	placesSeen := false
	after := ""
	for pageIndex := 0; ; pageIndex++ {
		page, err := s.FamilyPage(ctx, "owner", p.ID, after)
		if err != nil {
			t.Fatal(err)
		}
		if len(page.Assertions) > 50 || len(page.RelatedEntities) > 2 {
			t.Fatalf("unexpected family page: %#v", page)
		}
		for _, entity := range page.RelatedEntities {
			if entity.ID != q.ID && entity.ID != commune.ID {
				t.Fatalf("unexpected related identity: %s", entity.ID)
			}
			placesSeen = placesSeen || entity.ID == commune.ID
		}
		for _, a := range page.Assertions {
			if seen[a.ID] || a.Type == "KNOWS" || a.ContextID == p.ID || a.Source.OriginalText == "" {
				t.Fatalf("invalid family fact: %#v", a)
			}
			seen[a.ID] = true
		}
		if page.NextCursor == "" {
			break
		}
		if pageIndex > 2 {
			t.Fatal("family pagination did not terminate")
		}
		after = page.NextCursor
	}
	if len(seen) != 56 || !seen[birthPlace.ID] || !seen[deathPlace.ID] || !placesSeen {
		t.Fatalf("family facts lost: %d", len(seen))
	}
	if _, err := s.FamilyPage(ctx, "owner", foreign.ID, ""); Code(err) != "NOT_FOUND" {
		t.Fatal("cross-owner family exposed", err)
	}
	if _, err := s.FamilyPage(ctx, "owner", p.ID, "bad"); Code(err) != "INVALID_QUERY" {
		t.Fatal("invalid cursor accepted", err)
	}
}
