package memory

import (
	"context"
	"testing"
)

func TestExplorationPropertiesBeforePaginationAndIsolation(t *testing.T) {
	s, _, r := propertySeed(t)
	ctx := context.Background()
	person := domainID(t, r, "person")
	f := &ExplorationFilters{Relations: []string{"EMPLOYED_BY"}, Direction: "out", Properties: []ExplorationProperty{{Type: "EMPLOYED_BY", Name: "is_current", Op: "eq", Value: "false"}, {Type: "EMPLOYED_BY", Name: "workload_pct", Op: "eq", Value: "0"}}}
	q := EntityProfileQuery{ID: person, Sections: []string{"assertions"}, GraphLimit: 1, Exploration: f}
	page, err := s.EntityProfile(ctx, "owner", q)
	if err != nil || len(page.Assertions.Items) != 1 || page.Assertions.Items[0].ID != domainID(t, r, "ended") || page.Assertions.NextCursor != "" {
		t.Fatal("filters before pagination", JSON(page), err)
	}
	full, err := s.EntityProfile(ctx, "owner", EntityProfileQuery{ID: person})
	if err != nil || len(full.Assertions.Items) != 3 {
		t.Fatal("complete profile changed", JSON(full), err)
	}
	if _, err = s.EntityProfile(ctx, "foreign", q); Code(err) != "NOT_FOUND" {
		t.Fatal("owner isolation", err)
	}
	f.Direction = "in"
	page, err = s.EntityProfile(ctx, "owner", q)
	if err != nil || len(page.Assertions.Items) != 0 {
		t.Fatal("direction", JSON(page), err)
	}
	f.Direction = "out"
	f.Properties = []ExplorationProperty{{Type: "EMPLOYED_BY", Name: "opaque_number", Op: "eq", Value: "9007199254740993"}}
	if _, err = s.EntityProfile(ctx, "owner", q); Code(err) != "INVALID_VALUE" {
		t.Fatal("unsafe numeric comparison must fail without rounding", err)
	}
	for _, p := range []ExplorationProperty{{Type: "EMPLOYED_BY", Name: "absent", Op: "eq", Value: "x"}, {Type: "EMPLOYED_BY", Name: "is_current", Op: "eq", Value: "0"}, {Type: "EMPLOYED_BY", Name: "workload_pct", Op: "eq", Value: "true"}, {Type: "EMPLOYED_BY", Name: "workload_pct", Op: "eq", Value: "1 2"}, {Type: "EMPLOYED_BY", Name: "is_current", Op: "gte", Value: "true"}} {
		f.Properties = []ExplorationProperty{p}
		if _, err = s.EntityProfile(ctx, "owner", q); err == nil {
			t.Fatal("invalid filter accepted", p)
		}
	}
	f.Properties = nil
	page, err = s.EntityProfile(ctx, "owner", q)
	if err != nil || page.Assertions.NextCursor == "" {
		t.Fatal("missing cursor", JSON(page), err)
	}
	q.GraphCursor = page.Assertions.NextCursor
	f.Direction = "in"
	if _, err = s.EntityProfile(ctx, "owner", q); err == nil {
		t.Fatal("cursor not bound to exploration")
	}
}

func TestExplorationScopesPropertyGroupsToTheirRelationType(t *testing.T) {
	s, w, r := propertySeed(t)
	ctx := context.Background()
	w.RequestKey = UUID()
	w.Entities = nil
	w.Definitions = []GraphType{{Category: "relation", Name: "OTHER_LINK", Description: "Fictional other relation", SubjectKinds: []string{"person"}, ObjectKinds: []string{"organization"}}}
	w.Assertions = []DomainNewAssertion{{Ref: "other", AssertionContent: AssertionContent{Kind: "relation", Type: "OTHER_LINK", SubjectID: domainID(t, r, "person"), ObjectID: domainID(t, r, "company")}}}
	other, err := s.DomainRecord(ctx, "owner", w)
	if err != nil {
		t.Fatal(err)
	}
	f := &ExplorationFilters{Properties: []ExplorationProperty{{Type: "EMPLOYED_BY", Name: "is_current", Op: "eq", Value: "true"}}}
	q := EntityProfileQuery{ID: domainID(t, r, "person"), Sections: []string{"assertions"}, GraphLimit: 50, Exploration: f}
	page, err := s.EntityProfile(ctx, "owner", q)
	if err != nil || len(page.Assertions.Items) != 2 {
		t.Fatal("unrelated type was constrained by another type's property", JSON(page), err)
	}
	f.HiddenRelations = []string{"EMPLOYED_BY"}
	page, err = s.EntityProfile(ctx, "owner", q)
	if err != nil || len(page.Assertions.Items) != 1 || page.Assertions.Items[0].ID != domainID(t, other, "other") {
		t.Fatal("exclusions", JSON(page), err)
	}
	f.HiddenRelations = nil
	f.Relations = []string{"EMPLOYED_BY"}
	page, err = s.EntityProfile(ctx, "owner", q)
	if err != nil || len(page.Assertions.Items) != 1 || page.Assertions.Items[0].ID != domainID(t, r, "current") {
		t.Fatal("inclusions", JSON(page), err)
	}
}
