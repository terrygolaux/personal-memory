package memory

import (
	"context"
	"path/filepath"
	"testing"
)

func TestGraphQualitySignalsOwnerPaginationAndReadOnly(t *testing.T) {
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "quality.sqlite"))
	ctx := context.Background()
	create := func(owner, name, kind string) Entity {
		t.Helper()
		e, err := s.CreateEntity(ctx, owner, EntityCreate{RequestKey: UUID(), Name: name, Kind: kind, Source: Source{OriginalText: "Fictional source"}})
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	isolated := create("owner", "Isolated", "person")
	subject := create("owner", "Subject", "person")
	object := create("owner", "Object", "person")
	contextual := create("owner", "Context", "place")
	linked := create("owner", "Memory linked", "person")
	retracted := create("owner", "Only removed", "person")
	create("foreign", "Foreign", "person")
	// Exact homonyms can be legitimate; the review reports candidates only.
	duplicate := create("owner", "Isolated", "person")
	create("owner", "Isolated", "place")
	graphType(t, s, "owner", GraphType{Category: "relation", Name: "TEST_LINK", Description: "Fictional relation", SubjectKinds: []string{"person"}, ObjectKinds: []string{"person"}})
	a, err := s.RememberAssertion(ctx, "owner", AssertionWrite{RequestKey: UUID(), Kind: "relation", Type: "TEST_LINK", SubjectID: subject.ID, ObjectID: object.ID, ContextID: contextual.ID, ValidFrom: "2000", ValidTo: "2001", Source: Source{OriginalText: "Fictional historical relation"}})
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range []Entity{linked, retracted} {
		_, err = s.Remember(ctx, "owner", "fact", Write{RequestKey: UUID(), Text: "Fictional linked memory", Entities: []Entity{{ID: e.ID, Name: e.Name, Kind: e.Kind, Role: "subject"}}, Source: Source{OriginalText: "Fictional source"}})
		if err != nil {
			t.Fatal(err)
		}
	}
	// Simulate legacy records without structured source, and a removed memory.
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{"UPDATE entities SET source='{}' WHERE owner=? AND id=?", []any{"owner", isolated.ID}},
		{"UPDATE graph_assertions SET payload=json_remove(payload,'$.source') WHERE owner=? AND id=?", []any{"owner", a.ID}},
		{"UPDATE memories SET payload=json_remove(payload,'$.source') WHERE owner=? AND id IN (SELECT memory_id FROM memory_entities WHERE entity_id=?)", []any{"owner", linked.ID}},
		{"DELETE FROM memories WHERE owner=? AND id IN (SELECT memory_id FROM memory_entities WHERE entity_id=?)", []any{"owner", retracted.ID}},
	} {
		if _, err = s.writer.ExecContext(ctx, q.sql, q.args...); err != nil {
			t.Fatal(err)
		}
	}
	page, err := s.GraphQuality(ctx, "owner", QualityQuery{Limit: 1})
	if err != nil {
		t.Fatal(err)
	}
	if page.Counts["isolated"] != 4 || page.Counts["source"] != 3 || page.Counts["duplicates"] != 2 {
		t.Fatalf("wrong counts: %#v", page)
	}
	revision := page.Revision
	seen := map[string]bool{}
	firstCursor := page.NextCursor
	for {
		for _, item := range page.Items {
			if seen[item.ID] {
				t.Fatal("duplicate page item")
			}
			seen[item.ID] = true
		}
		if page.NextCursor == "" {
			break
		}
		page, err = s.GraphQuality(ctx, "owner", QualityQuery{Limit: 1, Cursor: page.NextCursor})
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(seen) != 4 || !seen[isolated.ID] || !seen[duplicate.ID] || !seen[retracted.ID] || seen[contextual.ID] || seen[linked.ID] {
		t.Fatal("incorrect isolated identities", seen)
	}
	for _, q := range []QualityQuery{{Category: "source", Cursor: firstCursor}, {Cursor: "!"}, {Category: "invalid"}, {Limit: 51}} {
		if _, err = s.GraphQuality(ctx, "owner", q); err == nil {
			t.Fatal("invalid query accepted", q)
		}
	}
	if _, err = s.GraphQuality(ctx, "foreign", QualityQuery{Cursor: firstCursor}); Code(err) != "INVALID_CURSOR" {
		t.Fatal("cross-owner cursor", err)
	}
	page, err = s.GraphQuality(ctx, "foreign", QualityQuery{})
	if err != nil || page.Counts["isolated"] != 1 || page.Counts["source"] != 0 || page.Counts["duplicates"] != 0 {
		t.Fatal("owner leakage", page, err)
	}
	page, err = s.GraphQuality(ctx, "owner", QualityQuery{Category: "source"})
	if err != nil || len(page.Items) != 3 || page.Revision != revision {
		t.Fatal("source review wrote data", page, err)
	}
	create("owner", "New fictional identity", "person")
	if _, err = s.GraphQuality(ctx, "owner", QualityQuery{Cursor: firstCursor}); Code(err) != "VERSION_CONFLICT" {
		t.Fatal("stale cursor accepted", err)
	}
}

func TestGraphQualityMissingAndConflictingInformation(t *testing.T) {
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "quality-missing.sqlite"))
	ctx := context.Background()
	src := Source{OriginalText: "Fictional source"}
	create := func(owner, name, kind string) Entity {
		t.Helper()
		e, err := s.CreateEntity(ctx, owner, EntityCreate{RequestKey: UUID(), Name: name, Kind: kind, Source: src})
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	write := func(w AssertionWrite) Assertion {
		t.Helper()
		w.RequestKey, w.Source = UUID(), src
		a, err := s.RememberAssertion(ctx, "owner", w)
		if err != nil {
			t.Fatal(err)
		}
		return a
	}
	remember := func(kind string, w Write) Record {
		t.Helper()
		w.RequestKey, w.Source = UUID(), src
		m, err := s.Remember(ctx, "owner", kind, w)
		if err != nil {
			t.Fatal(err)
		}
		return m
	}
	list := func(category string) []QualityItem {
		t.Helper()
		var items []QualityItem
		q := QualityQuery{Category: category, Limit: 1}
		for {
			page, err := s.GraphQuality(ctx, "owner", q)
			if err != nil {
				t.Fatal(err)
			}
			items = append(items, page.Items...)
			if page.NextCursor == "" {
				if page.Counts[category] != len(items) {
					t.Fatal("count differs from the listed items", category, page.Counts, items)
				}
				return items
			}
			q.Cursor = page.NextCursor
		}
	}
	person := []string{"person"}
	for _, name := range []string{"birth_date", "birth_year_estimate"} {
		valueType := "string"
		if name == "birth_date" {
			valueType = "date"
		}
		graphType(t, s, "owner", GraphType{Category: "attribute", Name: name, Description: "Fictional birth", SubjectKinds: person, ValueType: valueType})
	}
	graphType(t, s, "owner", GraphType{Category: "relation", Name: "EST_PARENT_DE", Description: "Fictional parent", SubjectKinds: person, ObjectKinds: person})
	graphType(t, s, "owner", GraphType{Category: "entity", Name: "vehicle", Description: "Fictional vehicle"})
	graphType(t, s, "owner", GraphType{Category: "relation", Name: "POSSEDE", Description: "Fictional possession", SubjectKinds: person, ObjectKinds: []string{"vehicle"}, Properties: map[string]AssertionPropertyDefinition{
		"statut": {Label: "Situation", Description: "Fictional status", ValueType: "string", Enum: []any{"en_cours", "terminee", "inconnue"}},
	}})

	// Several contacts, so that identifier order cannot put relatives first by luck.
	contacts := map[string]bool{}
	for _, name := range []string{"Contact A", "Contact B", "Contact C", "Contact D"} {
		contacts[create("owner", name, "person").ID] = true
	}
	parent, child := create("owner", "Parent", "person"), create("owner", "Child", "person")
	write(AssertionWrite{Kind: "relation", Type: "EST_PARENT_DE", SubjectID: parent.ID, ObjectID: child.ID})
	write(AssertionWrite{Kind: "attribute", Type: "birth_year_estimate", SubjectID: parent.ID, Value: "vers 1813"})
	refined, conflicting := create("owner", "Refined", "person"), create("owner", "Conflicting", "person")
	for _, value := range []string{"1960", "1960-04", "1960-04-12"} {
		write(AssertionWrite{Kind: "attribute", Type: "birth_date", SubjectID: refined.ID, Value: value})
	}
	for _, value := range []string{"1971-02", "1970"} {
		write(AssertionWrite{Kind: "attribute", Type: "birth_date", SubjectID: conflicting.ID, Value: value})
	}
	create("foreign", "Foreign", "person")
	births := list("birth")
	if len(births) != 6 || contacts[births[0].ID] || contacts[births[1].ID] {
		t.Fatal("relatives without birth date are not listed first", births)
	}
	for _, item := range births {
		if want := map[bool]string{true: "vers 1813"}[item.ID == parent.ID]; item.Detail != want {
			t.Fatal("wrong estimate", item)
		}
	}
	if items := list("conflicts"); len(items) != 1 || items[0].ID != conflicting.ID || items[0].Detail != "1970 · 1971-02" {
		t.Fatal("wrong birth conflicts", items)
	}

	undated := remember("fact", Write{Text: "Fictional undated fact"})
	remember("fact", Write{Text: "Fictional dated fact", OccurredAt: "2020"})
	remember("fact", Write{Text: "Fictional fact with a start", ValidFrom: "2020"})
	remember("decision", Write{Text: "Fictional decision with an end", ValidTo: "2020"})
	if items := list("undated"); len(items) != 1 || items[0].ID != undated.ID || items[0].EntityID != "" || items[0].Category != "memory" {
		t.Fatal("wrong undated memories", items)
	}

	want := map[string]string{}
	for name, status := range map[string]string{"Current": "en_cours", "Ended": "terminee", "Unknown": "inconnue", "Unset": ""} {
		w := AssertionWrite{Kind: "relation", Type: "POSSEDE", SubjectID: parent.ID, ObjectID: create("owner", name, "vehicle").ID}
		if status != "" {
			w.Properties = map[string]any{"statut": status}
		}
		if a := write(w); name == "Unknown" || name == "Unset" {
			want[a.ID] = "Parent → " + name + "|" + status
		}
	}
	items := list("possession")
	if len(items) != 2 {
		t.Fatal("wrong possessions", items)
	}
	for _, item := range items {
		if want[item.ID] != item.Label+"|"+item.Detail || item.EntityID != parent.ID {
			t.Fatal("wrong possession", item, want)
		}
	}
}
