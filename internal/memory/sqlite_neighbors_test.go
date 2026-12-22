package memory

import (
	"context"
	"fmt"
	"path/filepath"
	"testing"
)

func TestNeighborhoodCountsWholeGraphAndPreservesSemantics(t *testing.T) {
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "neighbors.sqlite"))
	ctx, owner := context.Background(), "fixture-owner"
	a := graphEntity(t, s, owner, "person", "A fictional")
	b := graphEntity(t, s, owner, "person", "B fictional")
	c := graphEntity(t, s, owner, "person", "C fictional")
	graphType(t, s, owner, GraphType{Category: "relation", Name: "LINK", Description: "Fictional link", SubjectKinds: []string{"person"}, ObjectKinds: []string{"person"}})
	add := func(from, to, contextID, label string) Assertion {
		t.Helper()
		v, err := s.RememberAssertion(ctx, owner, AssertionWrite{RequestKey: UUID(), Kind: "relation", Type: "LINK", SubjectID: from, ObjectID: to, ContextID: contextID, PeriodLabel: label, Source: Source{OriginalText: "Fictional source"}})
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	for i := 0; i < 25; i++ {
		add(a.ID, b.ID, "", fmt.Sprintf("Period %d", i))
	}
	add(b.ID, a.ID, "", "Incoming")
	add(b.ID, c.ID, a.ID, "Context only")
	retracted := add(a.ID, c.ID, "", "Retracted")
	if _, err := s.writer.ExecContext(ctx, "DELETE FROM graph_assertions WHERE owner=? AND id=?", owner, retracted.ID); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		_, err := s.Remember(ctx, owner, "fact", Write{RequestKey: UUID(), Text: fmt.Sprintf("Fictional shared memory %d", i), Source: Source{OriginalText: "Fictional shared source"}, Entities: []Entity{{ID: a.ID, Kind: a.Kind, Name: a.Name, Role: "subject"}, {ID: c.ID, Kind: c.Kind, Name: c.Name, Role: "participant"}}})
		if err != nil {
			t.Fatal(err)
		}
	}
	profile, err := s.EntityProfile(ctx, owner, EntityProfileQuery{ID: a.ID, GraphLimit: 1, Limit: 1})
	if err != nil || profile.Assertions.NextCursor == "" {
		t.Fatal("fixture must span multiple pages", err)
	}
	n, err := s.EntityNeighborhood(ctx, owner, a.ID)
	if err != nil {
		t.Fatal(err)
	}
	if n.Total != 2 || n.Partial || len(n.Groups) != 2 {
		t.Fatalf("wrong unique neighborhood: %#v", n)
	}
	if n.Groups[0].Key != "relation:LINK" || n.Groups[0].Neighbors != 1 || n.Groups[0].Connections != 26 {
		t.Fatalf("relations: %#v", n.Groups[0])
	}
	if n.Groups[1].Key != "shared" || n.Groups[1].Neighbors != 1 || n.Groups[1].Connections != 2 {
		t.Fatalf("co-mentions: %#v", n.Groups[1])
	}
	if _, err := s.EntityNeighborhood(ctx, "different-owner", a.ID); Code(err) != "NOT_FOUND" {
		t.Fatal("owner boundary failed", err)
	}
	if _, err := s.EntityNeighborhood(ctx, owner, "invalid"); Code(err) != "INVALID_QUERY" {
		t.Fatal("invalid identity accepted", err)
	}
}
