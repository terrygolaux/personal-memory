package memory

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func TestTargetedProfileEvidencePaginationAndScope(t *testing.T) {
	ctx := context.Background()
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "memory.sqlite"))
	person := adminEntity(t, s, "owner", "person", "Élodie fictive")
	peer := adminEntity(t, s, "owner", "person", "Alice fictive")
	place := adminEntity(t, s, "owner", "place", "Lieu fictif")
	graphType(t, s, "owner", GraphType{Category: "relation", Name: "KNOWS", Description: "Connection", SubjectKinds: []string{"person"}, ObjectKinds: []string{"person"}})
	graphType(t, s, "owner", GraphType{Category: "attribute", Name: "SCORE", Description: "Number", SubjectKinds: []string{"person"}, ValueType: "number"})
	m, err := s.Remember(ctx, "owner", "fact", Write{RequestKey: UUID(), Text: strings.Repeat("Fictional narrative. ", 150), Source: adminSource, Entities: []Entity{{ID: person.ID, Name: person.Name, Kind: person.Kind, Role: "subject"}}})
	if err != nil {
		t.Fatal(err)
	}
	var expected []Assertion
	for _, w := range []AssertionWrite{
		{Kind: "relation", Type: "KNOWS", SubjectID: person.ID, ObjectID: peer.ID, ContextID: place.ID, ValidFrom: "2025", ValidTo: "2025", PeriodLabel: "Old season"},
		{Kind: "attribute", Type: "SCORE", SubjectID: person.ID, Value: json.Number("9007199254740993")},
		{Kind: "relation", Type: "KNOWS", SubjectID: peer.ID, ObjectID: person.ID, ContextID: place.ID, ValidFrom: "2026", ValidTo: "2026", PeriodLabel: "New season"},
		{Kind: "relation", Type: "KNOWS", SubjectID: peer.ID, ObjectID: peer.ID, ContextID: person.ID, PeriodLabel: "Context only"},
	} {
		w.RequestKey, w.Source = UUID(), adminSource
		a, err := s.RememberAssertion(ctx, "owner", w)
		if err != nil {
			t.Fatal(err)
		}
		if w.Type == "KNOWS" {
			expected = append(expected, a)
		}
	}
	full, err := s.EntityProfile(ctx, "owner", EntityProfileQuery{Name: person.Name})
	if err != nil || full.Scope != nil || len(full.Memories.Items) != 1 || len(full.Assertions.Items) != 4 {
		t.Fatal("historical profile changed", err)
	}
	q := EntityProfileQuery{Name: person.Name, Sections: []string{"assertions"}, GraphType: "KNOWS", GraphLimit: 1}
	for i, want := range expected {
		p, err := s.EntityProfile(ctx, "owner", q)
		if err != nil {
			t.Fatal(err)
		}
		if p.Scope == nil || JSON(p.Scope.Sections) != `["identity","assertions"]` || p.Scope.GraphType != "KNOWS" || len(p.Memories.Items) != 0 || p.Memories.NextCursor != "" {
			t.Fatalf("misleading scope: %s", JSON(p))
		}
		if len(p.Assertions.Items) != 1 || Hash(p.Assertions.Items[0]) != Hash(want) {
			t.Fatal("filtered pagination changed evidence")
		}
		if i < 2 && p.Assertions.NextCursor == "" || i == 2 && p.Assertions.NextCursor != "" {
			t.Fatal("incorrect pagination boundary")
		}
		if i == 0 {
			for _, changed := range []EntityProfileQuery{
				{ID: person.ID, Sections: []string{"assertions"}, GraphType: "SCORE", GraphLimit: 1, GraphCursor: p.Assertions.NextCursor},
				{ID: person.ID, Sections: []string{"assertions"}, GraphType: "KNOWS", At: "2026", GraphLimit: 1, GraphCursor: p.Assertions.NextCursor},
				{ID: person.ID, Sections: []string{"assertions"}, GraphType: "KNOWS", PeriodLabel: "New season", GraphLimit: 1, GraphCursor: p.Assertions.NextCursor},
			} {
				if _, err := s.EntityProfile(ctx, "owner", changed); Code(err) != "INVALID_CURSOR" {
					t.Fatal("changed filter accepted cursor", err)
				}
			}
		}
		q.ID, q.Name, q.GraphCursor = p.Entity.ID, "", p.Assertions.NextCursor
	}
	for _, test := range []struct {
		q   EntityProfileQuery
		ids []string
	}{
		{EntityProfileQuery{ID: person.ID, Sections: []string{"assertions"}, GraphType: "KNOWS", At: "2025", PeriodLabel: "Old season"}, []string{expected[0].ID}},
		{EntityProfileQuery{ID: person.ID, Sections: []string{"assertions"}, GraphType: "KNOWS", At: "2026", PeriodLabel: "Old season"}, nil},
		{EntityProfileQuery{ID: person.ID, Sections: []string{"assertions"}, GraphType: "KNOWS", PeriodLabel: "Context only"}, []string{expected[2].ID}},
	} {
		p, err := s.EntityProfile(ctx, "owner", test.q)
		if err != nil || len(p.Assertions.Items) != len(test.ids) {
			t.Fatal("period/context filtering failed", err)
		}
		for i, id := range test.ids {
			if p.Assertions.Items[i].ID != id {
				t.Fatal("wrong period/context assertion")
			}
		}
	}
	identity, err := s.EntityProfile(ctx, "owner", EntityProfileQuery{Name: person.Name, Sections: []string{"identity"}})
	if err != nil || identity.Assertions != nil || len(identity.Memories.Items) != 0 || JSON(identity.Scope.Sections) != `["identity"]` {
		t.Fatal("identity read loaded content", err)
	}
	narrative, err := s.EntityProfile(ctx, "owner", EntityProfileQuery{ID: person.ID, Sections: []string{"memories"}})
	if err != nil || narrative.Assertions != nil || len(narrative.RelatedEntities) != 0 || len(narrative.Memories.Items) != 1 || Hash(narrative.Memories.Items[0]) != Hash(m) {
		t.Fatal("narrative changed", err)
	}
	score, err := s.EntityProfile(ctx, "owner", EntityProfileQuery{ID: person.ID, Sections: []string{"assertions"}, GraphType: "SCORE"})
	if err != nil || len(score.Assertions.Items) != 1 || JSON(score.Assertions.Items[0].Value) != "9007199254740993" || score.Assertions.Items[0].Source != adminSource {
		t.Fatal("targeted attribute lost numeric precision or source", err)
	}
	t.Logf("fictional profile bytes: full=%d identity=%d", len(JSON(full)), len(JSON(identity)))
}

func TestTargetedProfileRejectsMisleadingQueries(t *testing.T) {
	ctx := context.Background()
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "memory.sqlite"))
	e := adminEntity(t, s, "owner", "person", "Fictional person")
	for _, q := range []EntityProfileQuery{
		{ID: e.ID, Sections: []string{}},
		{ID: e.ID, Sections: []string{"unknown"}},
		{ID: e.ID, Sections: []string{"assertions", "assertions"}},
		{ID: e.ID, Sections: []string{"identity"}, Cursor: "bad"},
		{ID: e.ID, Sections: []string{"memories"}, GraphCursor: "bad"},
		{ID: e.ID, Sections: []string{"memories"}, GraphType: "SCORE"},
		{ID: e.ID, Sections: []string{"identity"}, At: "2026"},
		{ID: e.ID, Sections: []string{"identity"}, PeriodLabel: "Season"},
		{ID: e.ID, GraphType: "bad type"},
		{ID: e.ID, At: "tomorrow"},
	} {
		if _, err := s.EntityProfile(ctx, "owner", q); err == nil {
			t.Fatalf("invalid scope accepted: %+v", q)
		}
	}
	for _, q := range []EntityProfileQuery{{ID: e.ID, Sections: []string{"identity"}}, {Name: e.Name, Sections: []string{"assertions"}, GraphType: "SCORE"}} {
		if _, err := s.EntityProfile(ctx, "other", q); Code(err) != "NOT_FOUND" {
			t.Fatal("targeted read crossed owners", err)
		}
	}
}

func TestSchemaSearchLiteralUnicodePaginationAndIsolation(t *testing.T) {
	ctx := context.Background()
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "memory.sqlite"))
	for _, d := range []GraphType{
		{Category: "attribute", Name: "A", Description: "ÉTÉ mariage 100%_", SubjectKinds: []string{"person"}, ValueType: "string"},
		{Category: "attribute", Name: "AA", Description: "Unrelated before the next match", SubjectKinds: []string{"person"}, ValueType: "string"},
		{Category: "attribute", Name: "B", Description: "été mariage", SubjectKinds: []string{"person"}, ValueType: "string"},
		{Category: "attribute", Name: "C", Description: "Unrelated", SubjectKinds: []string{"person"}, ValueType: "string"},
	} {
		graphType(t, s, "owner", d)
	}
	graphType(t, s, "other", GraphType{Category: "attribute", Name: "PRIVATE", Description: "été mariage", SubjectKinds: []string{"person"}, ValueType: "string"})
	q := SchemaQuery{Query: "Été", Category: "attribute", Limit: 1}
	first, err := s.GraphSchema(ctx, "owner", q)
	if err != nil || len(first.Items) != 1 || first.Items[0].Name != "A" || first.NextCursor == "" {
		t.Fatal("Unicode first page failed", err)
	}
	q.Cursor = first.NextCursor
	second, err := s.GraphSchema(ctx, "owner", q)
	if err != nil || len(second.Items) != 1 || second.Items[0].Name != "B" || second.NextCursor != "" {
		t.Fatal("filtered next page failed", err)
	}
	for _, changed := range []SchemaQuery{
		{Query: "Unrelated", Category: q.Category, Limit: 1, Cursor: q.Cursor},
		{Query: q.Query, Category: q.Category, Name: "A", Limit: 1, Cursor: q.Cursor},
	} {
		if _, err := s.GraphSchema(ctx, "owner", changed); Code(err) != "INVALID_CURSOR" {
			t.Fatal("search cursor accepted changed filter", err)
		}
	}
	if _, err := s.GraphSchema(ctx, "other", q); Code(err) != "INVALID_CURSOR" {
		t.Fatal("cross-owner search cursor", err)
	}
	for _, test := range []struct {
		q    SchemaQuery
		want string
	}{
		{SchemaQuery{Name: "A"}, "A"},
		{SchemaQuery{Name: "a"}, ""},
		{SchemaQuery{Name: "person", Query: "BUILT-IN"}, "person"},
		{SchemaQuery{Query: "%_"}, "A"},
		{SchemaQuery{Query: "ete"}, ""},
		{SchemaQuery{Query: "' OR 1=1 --"}, ""},
		{SchemaQuery{Query: adminSource.OriginalText}, ""},
		{SchemaQuery{Name: "PRIVATE"}, ""},
		{SchemaQuery{Name: "C", Query: "mariage"}, ""},
	} {
		p, err := s.GraphSchema(ctx, "owner", test.q)
		if err != nil {
			t.Fatal(err)
		}
		if test.want == "" {
			if len(p.Items) != 0 {
				t.Fatalf("nonliteral match: %s", JSON(p))
			}
		} else if len(p.Items) != 1 || p.Items[0].Name != test.want {
			t.Fatalf("missing match: %s", JSON(p))
		}
	}
	for _, bad := range []SchemaQuery{{Name: "bad name"}, {Query: strings.Repeat("x", 129)}, {Query: "bad\x00text"}} {
		if _, err := s.GraphSchema(ctx, "owner", bad); Code(err) != "INVALID_QUERY" {
			t.Fatal("invalid search accepted", err)
		}
	}
	adminApply(t, s, "owner", GraphChange{Action: "retire_type", Category: "attribute", Name: "B", ExpectedVersion: 1})
	for _, include := range []bool{false, true} {
		p, err := s.GraphSchema(ctx, "owner", SchemaQuery{Query: "été", IncludeRetired: include})
		want := 1
		if include {
			want = 2
		}
		if err != nil || len(p.Items) != want {
			t.Fatal("retired search visibility failed", err)
		}
	}
}
