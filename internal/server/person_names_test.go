package server

import (
	"context"
	"encoding/json"
	"personal-memory/internal/memory"
	"strings"
	"testing"
)

func testGivenNames(v string) *memory.GivenNames {
	n := memory.GivenNames{}
	if v != "" {
		n = append(n, v)
	}
	return &n
}

func testNamePart(v string) *string { return &v }

func TestRecordKnowledgeExplicitHomonymFiliation(t *testing.T) {
	c, h, key, store, _ := domainHandler(t, "domain-v1")
	admin := signed(t, key, c, "memory:admin", nil)
	read := signed(t, key, c, "memory:read", nil)
	person := memory.DomainNewEntity{Kind: "person", GivenNames: memory.GivenNames{"Camille"}, FamilyName: "Démo"}
	source := memory.Source{OriginalText: "Fictional record: Camille Démo is the father of Camille Démo."}
	var created memory.DomainReceipt
	first := memory.DomainRecord{
		RequestKey: memory.UUID(), Source: source,
		Entities:    []memory.DomainBinding{{Ref: "parent", Create: &person}},
		Definitions: []memory.GraphType{{Category: "relation", Name: "EST_PARENT_DE", Description: "Parent of", SubjectKinds: []string{"person"}, ObjectKinds: []string{"person"}}},
	}
	if fail := domainCall(t, h, admin, "record_knowledge", first, &created); fail != "" {
		t.Fatal(fail)
	}
	var parentID string
	for _, object := range created.Objects {
		if object.Ref == "parent" {
			parentID = object.ID
		}
	}
	child := person
	write := memory.DomainRecord{
		RequestKey: memory.UUID(), Source: source,
		Entities:   []memory.DomainBinding{{Ref: "parent", ID: parentID}, {Ref: "child", Create: &child}},
		Assertions: []memory.DomainNewAssertion{{Ref: "filiation", AssertionContent: memory.AssertionContent{Kind: "relation", Type: "EST_PARENT_DE", SubjectID: "$parent", ObjectID: "$child"}}},
	}
	if fail := domainCall(t, h, admin, "record_knowledge", write, nil); !strings.Contains(fail, "already matches") || !strings.Contains(fail, "ENTITY_CONFLICT") ||
		!strings.Contains(fail, "search_entities") || !strings.Contains(fail, "allow_homonym") {
		t.Fatal("expected an actionable collision", fail)
	}
	child.AllowHomonym = true
	var saved, replay memory.DomainReceipt
	if fail := domainCall(t, h, admin, "record_knowledge", write, &saved); fail != "" || len(saved.Objects) != 2 {
		t.Fatal("expected the new person and one assertion", fail, saved)
	}
	if fail := domainCall(t, h, admin, "record_knowledge", write, &replay); fail != "" || memory.JSON(saved) != memory.JSON(replay) {
		t.Fatal("retry must return the original receipt", fail, replay)
	}
	var people memory.DomainPage
	if fail := domainCall(t, h, read, "search_entities", memory.DomainEntityQuery{Query: "Camille Démo"}, &people); fail != "" || len(people.Items) != 2 {
		t.Fatal("expected two searchable identities", fail, people.Items)
	}
	lookup := memory.DomainSearch{Entity: &memory.DomainSelector{Name: "Camille Démo", Kind: "person"}}
	if fail := domainCall(t, h, read, "search_knowledge", lookup, nil); !strings.Contains(fail, "AMBIGUOUS_ENTITY") {
		t.Fatal("name-only lookup must remain ambiguous", fail)
	}
	page, err := store.FamilyPage(context.Background(), c.Subject, parentID, "")
	if err != nil || len(page.RelatedEntities) != 1 || len(page.Assertions) != 1 {
		t.Fatal("expected one relative and one family link", err, page)
	}
	relative, link := page.RelatedEntities[0], page.Assertions[0]
	if relative.ID == parentID || relative.Name != page.Entity.Name || link.Type != "EST_PARENT_DE" ||
		link.SubjectID != parentID || link.ObjectID != relative.ID || link.Source.OriginalText != source.OriginalText {
		t.Fatal("expected a sourced parent-child link between distinct homonyms", page)
	}
}

func TestPersonNamesDomainMCPContract(t *testing.T) {
	c, h, key, _, _ := domainHandler(t, "domain-v1")
	admin := signed(t, key, c, "memory:admin", nil)
	read := signed(t, key, c, "memory:read", nil)
	var receipt memory.DomainReceipt
	// Components and alias-only people no longer require a writable name field.
	w := memory.DomainRecord{RequestKey: memory.UUID(), Source: memory.Source{OriginalText: "Fictional civil names and pseudonym evidence."}, Entities: []memory.DomainBinding{
		{Ref: "person", Create: &memory.DomainNewEntity{Kind: "person", GivenNames: memory.GivenNames{"Anne Marie", "Élodie", "Jean-Paul"}, FamilyName: "Le Petit", Aliases: []string{"Annie"}}},
		{Ref: "pseudo", Create: &memory.DomainNewEntity{Kind: "person", Aliases: []string{"Pixel", "PixelTV"}}},
		{Ref: "place", Create: &memory.DomainNewEntity{Kind: "place", Name: "A place"}},
	}}
	if fail := domainCall(t, h, admin, "record_knowledge", w, &receipt); fail != "" {
		t.Fatal(fail)
	}
	ids := map[string]string{}
	for _, o := range receipt.Objects {
		ids[o.Ref] = o.ID
	}
	var page memory.DomainReadPage
	if fail := domainCall(t, h, read, "read_objects", memory.DomainRead{Objects: []memory.DomainRef{{Category: "entity", ID: ids["person"]}, {Category: "entity", ID: ids["pseudo"]}}}, &page); fail != "" {
		t.Fatal(fail)
	}
	raw := memory.JSON(page)
	if !strings.Contains(raw, `"name":"Anne Marie Le Petit"`) || !strings.Contains(raw, `"family_name":"Le Petit"`) || !strings.Contains(raw, `"name":"Pixel"`) {
		t.Fatal("computed output", raw)
	}
	if !strings.Contains(raw, `"given_names":["Anne Marie","Élodie","Jean-Paul"]`) {
		t.Fatal("ordered names missing", raw)
	}
	var found memory.DomainPage
	if fail := domainCall(t, h, read, "search_entities", memory.DomainEntityQuery{Query: "Élodie"}, &found); fail != "" || len(found.Items) != 1 || found.Items[0].ID != ids["person"] {
		t.Fatal("secondary name lookup", fail)
	}
	badPatch := map[string]any{"request_key": memory.UUID(), "id": ids["person"], "expected_version": 1, "given_names": "Anne Marie Élodie Jean-Paul", "source": w.Source}
	if fail := domainCall(t, h, admin, "update_entity", badPatch, nil); fail == "" {
		t.Fatal("old client flattened names")
	}
	if fail := domainCall(t, h, read, "search_entities", memory.DomainEntityQuery{Query: "Annie"}, &found); fail != "" || len(found.Items) != 1 || found.Items[0].ID != ids["person"] {
		t.Fatal("alias lookup", fail)
	}
	wrong := memory.DomainEntityUpdate{RequestKey: memory.UUID(), ID: ids["person"], ExpectedVersion: 1, Name: "Independent", Source: w.Source}
	if fail := domainCall(t, h, admin, "update_entity", wrong, nil); !strings.Contains(fail, "READ_ONLY_NAME") {
		t.Fatal("person name writable", fail)
	}
	patch := memory.DomainEntityUpdate{RequestKey: memory.UUID(), ID: ids["person"], ExpectedVersion: 1, GivenNames: testGivenNames("Anne Marie Camille"), FamilyName: testNamePart(""), Source: w.Source}
	if fail := domainCall(t, h, admin, "update_entity", patch, &receipt); fail != "" {
		t.Fatal(fail)
	}
	if fail := domainCall(t, h, admin, "update_entity", memory.DomainEntityUpdate{RequestKey: memory.UUID(), ID: ids["place"], ExpectedVersion: 1, Name: "Renamed place", Source: w.Source}, &receipt); fail != "" {
		t.Fatal("non-person rename", fail)
	}
	// Administration schema must accept name components and show them in preview.
	var preview memory.GraphPreview
	changes := memory.ChangeSet{Source: w.Source, Changes: []memory.GraphChange{{Action: "create_entity", Kind: "person", GivenNames: testGivenNames("Jean-Paul Pierre"), FamilyName: testNamePart("Du Pont")}}}
	if fail := domainCall(t, h, admin, "plan_graph_changes", changes, &preview); fail != "" || len(preview.Actions) != 1 || preview.Actions[0].GivenNames == nil {
		t.Fatal("admin schema", fail)
	}
	for _, old := range []string{"birth_family_name", "former_name", "given_names", "family_name"} {
		bad := memory.DomainRecord{RequestKey: memory.UUID(), Source: w.Source, Definitions: []memory.GraphType{{Category: "attribute", Name: old, Description: "Duplicate nominal value", SubjectKinds: []string{"person"}, ValueType: "string"}}}
		if fail := domainCall(t, h, admin, "record_knowledge", bad, nil); !strings.Contains(fail, "IDENTITY_FIELD") {
			t.Fatal("duplicate field accepted", old, fail)
		}
	}
	// Both catalogues still expose their unchanged tool names, and creation fields.
	listing := rpc(t, h, read, "tools/list", map[string]any{})
	var output map[string]any
	if err := json.Unmarshal(listing.Body.Bytes(), &output); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(listing.Body.String(), "given_names") || !strings.Contains(listing.Body.String(), "family_name") {
		t.Fatal("MCP catalogue missing fields")
	}
}
