package memory

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
)

func propertySeed(t *testing.T) (*SQLite, DomainRecord, DomainReceipt) {
	t.Helper()
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "properties.sqlite"))
	w := DomainRecord{RequestKey: UUID(), Source: Source{OriginalText: "Fictional employment evidence, explicit current/ended states and workloads."},
		Entities: []DomainBinding{{Ref: "person", Create: &DomainNewEntity{Name: "Fictional Person", Kind: "person"}}, {Ref: "company", Create: &DomainNewEntity{Name: "Fictional Company", Kind: "organization"}}},
		Definitions: []GraphType{{Category: "relation", Name: "EMPLOYED_BY", Description: "Fictional employment", SubjectKinds: []string{"person"}, ObjectKinds: []string{"organization"}, Properties: map[string]AssertionPropertyDefinition{
			"validity_status": {Label: "Situation initiale", Description: "Explicitly reported temporal status", ValueType: "string", Enum: []any{"ongoing", "ended", "unknown"}},
			"is_current":      {Description: "Explicitly reported current status", ValueType: "boolean"},
			"workload_pct":    {Description: "Workload percentage", ValueType: "number"},
			"checked_on":      {Description: "Date of supporting observation", ValueType: "date"},
			"note":            {Description: "Complementary factual detail", ValueType: "string"},
			"opaque_number":   {Description: "Exact opaque numeric identifier", ValueType: "number", Enum: []any{json.Number("9007199254740992"), json.Number("9007199254740993")}},
		}}},
		Assertions: []DomainNewAssertion{
			{Ref: "current", AssertionContent: AssertionContent{Kind: "relation", Type: "EMPLOYED_BY", SubjectID: "$person", ObjectID: "$company", ValidFrom: "2026-01", Properties: map[string]any{"validity_status": "ongoing", "is_current": true, "workload_pct": 100, "checked_on": "2026-11", "note": "Fictional detail", "opaque_number": json.Number("9007199254740993")}}},
			{Ref: "ended", AssertionContent: AssertionContent{Kind: "relation", Type: "EMPLOYED_BY", SubjectID: "$person", ObjectID: "$company", Properties: map[string]any{"validity_status": "ended", "is_current": false, "workload_pct": 0}}},
			{Ref: "unknown", AssertionContent: AssertionContent{Kind: "relation", Type: "EMPLOYED_BY", SubjectID: "$person", ObjectID: "$company"}},
		}}
	r, err := s.DomainRecord(context.Background(), "owner", w)
	if err != nil {
		t.Fatal(err)
	}
	return s, w, r
}

func TestRelationPropertySchemaLabelsAndAdditions(t *testing.T) {
	s, _, receipt := propertySeed(t)
	ctx, owner := context.Background(), "owner"
	assertionID := domainID(t, receipt, "current")
	before, err := s.GetAssertion(ctx, owner, assertionID)
	if err != nil {
		t.Fatal(err)
	}
	page, err := s.GraphSchema(ctx, owner, SchemaQuery{Name: "EMPLOYED_BY", Category: "relation"})
	if err != nil || len(page.Items) != 1 {
		t.Fatal("relation schema", err)
	}
	typeBefore := page.Items[0]
	noOp := RelationPropertySchemaUpdate{RequestKey: UUID(), Type: "EMPLOYED_BY", ExpectedVersion: typeBefore.Version, LabelChanges: map[string]string{"validity_status": typeBefore.Properties["validity_status"].Label}, Source: Source{OriginalText: "Fictional no-op attempt"}}
	if _, err = s.UpdateRelationPropertySchema(ctx, owner, noOp); Code(err) != "INVALID_INPUT" {
		t.Fatal("accepted no-op schema update", err)
	}
	unchangedHistory, err := s.GraphHistory(ctx, owner, HistoryQuery{Category: "type", ID: "relation:EMPLOYED_BY"})
	unchangedSchema, schemaErr := s.GraphSchema(ctx, owner, SchemaQuery{Name: "EMPLOYED_BY", Category: "relation"})
	if err != nil || schemaErr != nil || len(unchangedHistory.Items) != 0 || len(unchangedSchema.Items) != 1 || unchangedSchema.Items[0].Version != typeBefore.Version {
		t.Fatal("no-op changed type version or audit history", err, schemaErr)
	}
	key := UUID()
	update := RelationPropertySchemaUpdate{RequestKey: key, Type: "EMPLOYED_BY", ExpectedVersion: typeBefore.Version, LabelChanges: map[string]string{"validity_status": "Situation actuelle"}, Additions: []RelationPropertyAddition{{Label: "Échéance", ValueType: "date"}, {Label: "Temps de travail", ValueType: "number"}, {Label: "Temps de travail", Description: "Second workload measure", ValueType: "number"}, {Label: "Code opaque", Description: "Exact opaque enumeration", ValueType: "number", Enum: []any{json.Number("9007199254740993")}}}, Source: Source{OriginalText: "Fictional schema correction"}}
	updated, err := s.UpdateRelationPropertySchema(ctx, owner, update)
	if err != nil {
		t.Fatal("schema update", err)
	}
	if updated.Version != typeBefore.Version+1 || updated.Properties["validity_status"].Label != "Situation actuelle" || updated.Properties["echeance"].ValueType != "date" || updated.Properties["temps_de_travail"].ValueType != "number" || updated.Properties["temps_de_travail_2"].ValueType != "number" || JSON(updated.Properties["code_opaque"].Enum) != `[9007199254740993]` || updated.Source == nil || updated.Source.OriginalText != update.Source.OriginalText {
		t.Fatal("labels, collision-safe identifiers, exact enum or provenance", JSON(updated))
	}
	page, err = s.GraphSchema(ctx, owner, SchemaQuery{Name: "EMPLOYED_BY", Category: "relation"})
	if err != nil || page.Items[0].Version != updated.Version {
		t.Fatal("schema publication", err)
	}
	detail, err := s.GetAssertion(ctx, owner, assertionID)
	if err != nil || detail.Assertion.Version != before.Assertion.Version || JSON(detail.Assertion.Properties) != JSON(before.Assertion.Properties) || len(detail.History) != len(before.History) {
		t.Fatal("schema edit rewrote assertion facts", err, JSON(detail))
	}
	typeHistory, historyErr := s.GraphHistory(ctx, owner, HistoryQuery{Category: "type", ID: "relation:EMPLOYED_BY"})
	if historyErr != nil || len(typeHistory.Items) != 1 {
		t.Fatal("schema history missing", historyErr)
	}
	var prior GraphType
	if err := decodeGraphJSON([]byte(JSON(typeHistory.Items[0].Payload)), &prior); err != nil || prior.Properties["opaque_number"].Enum == nil {
		t.Fatal("schema history lost prior typed definition", JSON(typeHistory))
	}
	// Make a real later revision, then verify retry returns the original receipt.
	later, err := s.UpdateRelationPropertySchema(ctx, owner, RelationPropertySchemaUpdate{RequestKey: UUID(), Type: "EMPLOYED_BY", ExpectedVersion: updated.Version, LabelChanges: map[string]string{"note": "Contexte"}, Source: update.Source})
	if err != nil || later.Version != updated.Version+1 {
		t.Fatal("later schema revision", err, JSON(later))
	}
	again, err := s.UpdateRelationPropertySchema(ctx, owner, update)
	if err != nil || JSON(again) != JSON(updated) {
		t.Fatal("idempotent replay", err, JSON(again))
	}
	changedRetry := update
	changedRetry.Source = Source{OriginalText: "Different request content"}
	if _, err = s.UpdateRelationPropertySchema(ctx, owner, changedRetry); Code(err) != "IDEMPOTENCY_CONFLICT" {
		t.Fatal("same request key accepted different content", err)
	}
	if _, err = s.UpdateRelationPropertySchema(ctx, "other-owner", update); Code(err) != "UNKNOWN_TYPE" {
		t.Fatal("schema receipt or relation crossed owner boundary", err)
	}
	if _, err = s.UpdateRelationPropertySchema(ctx, owner, RelationPropertySchemaUpdate{RequestKey: UUID(), Type: "EMPLOYED_BY", ExpectedVersion: typeBefore.Version, LabelChanges: map[string]string{"note": "Context"}, Source: update.Source}); Code(err) != "VERSION_CONFLICT" {
		t.Fatal("stale schema version accepted", err)
	}
	invalid := []RelationPropertySchemaUpdate{
		{RequestKey: UUID(), Type: "EMPLOYED_BY", ExpectedVersion: updated.Version, LabelChanges: map[string]string{"absent": "Label"}, Source: update.Source},
		{RequestKey: UUID(), Type: "EMPLOYED_BY", ExpectedVersion: updated.Version, Additions: []RelationPropertyAddition{{Label: "Bad", ValueType: "integer"}}, Source: update.Source},
		{RequestKey: UUID(), Type: "EMPLOYED_BY", ExpectedVersion: later.Version, LabelChanges: map[string]string{"note": "  "}, Source: update.Source},
		{RequestKey: UUID(), Type: "EMPLOYED_BY", ExpectedVersion: later.Version, Additions: []RelationPropertyAddition{{Label: "Empty enum", ValueType: "string", Enum: []any{}}}, Source: update.Source},
		{RequestKey: UUID(), Type: "EMPLOYED_BY", ExpectedVersion: later.Version, Additions: []RelationPropertyAddition{{Label: "Too big", ValueType: "string", Description: strings.Repeat("x", 8200)}}, Source: update.Source},
	}
	for _, bad := range invalid {
		if _, err = s.UpdateRelationPropertySchema(ctx, owner, bad); err == nil {
			t.Fatal("invalid property schema update accepted", JSON(bad))
		}
	}
	final, err := s.GraphSchema(ctx, owner, SchemaQuery{Name: "EMPLOYED_BY", Category: "relation"})
	if err != nil || final.Items[0].Version != later.Version {
		t.Fatal("invalid update was not atomic", err)
	}
}

func TestRelationPropertySchemaLimitsAndRetractedValues(t *testing.T) {
	s, _, receipt := propertySeed(t)
	ctx, owner := context.Background(), "owner"
	schema, err := s.GraphSchema(ctx, owner, SchemaQuery{Name: "EMPLOYED_BY", Category: "relation"})
	if err != nil {
		t.Fatal(err)
	}
	base := RelationPropertySchemaUpdate{RequestKey: UUID(), Type: "EMPLOYED_BY", ExpectedVersion: schema.Items[0].Version, Source: Source{OriginalText: "Fictional schema update"}}
	tooMany := base
	tooMany.Additions = make([]RelationPropertyAddition, 33)
	for i := range tooMany.Additions {
		tooMany.Additions[i] = RelationPropertyAddition{Label: "Field", ValueType: "string"}
	}
	if _, err = s.UpdateRelationPropertySchema(ctx, owner, tooMany); err == nil {
		t.Fatal("accepted more than 32 property changes")
	}
	tooLarge := base
	tooLarge.LabelChanges = map[string]string{"note": strings.Repeat("x", 129)}
	if _, err = s.UpdateRelationPropertySchema(ctx, owner, tooLarge); err == nil {
		t.Fatal("accepted label over 128 bytes")
	}
	unicodeLimit := base
	unicodeLimit.LabelChanges = map[string]string{"note": strings.Repeat("é", 65)}
	if _, err = s.UpdateRelationPropertySchema(ctx, owner, unicodeLimit); err == nil {
		t.Fatal("label limit was not enforced in UTF-8 bytes")
	}
	oversized := base
	oversized.Additions = make([]RelationPropertyAddition, 16)
	for i := range oversized.Additions {
		oversized.Additions[i] = RelationPropertyAddition{Label: "Field", ValueType: "string", Description: strings.Repeat("x", 512)}
	}
	if _, err = s.UpdateRelationPropertySchema(ctx, owner, oversized); err == nil {
		t.Fatal("accepted request over 8192 bytes")
	}
	// A failed schema validation inside the transaction must leave no receipt and allow correction with the same key.
	rollbackKey := UUID()
	invalidSchema := RelationPropertySchemaUpdate{RequestKey: rollbackKey, Type: "EMPLOYED_BY", ExpectedVersion: schema.Items[0].Version, LabelChanges: map[string]string{"missing": "No property"}, Source: base.Source}
	if _, err = s.UpdateRelationPropertySchema(ctx, owner, invalidSchema); Code(err) != "UNKNOWN_PROPERTY" {
		t.Fatal("accepted unknown property", err)
	}
	correctedSchema := RelationPropertySchemaUpdate{RequestKey: rollbackKey, Type: "EMPLOYED_BY", ExpectedVersion: schema.Items[0].Version, LabelChanges: map[string]string{"note": "Context"}, Source: base.Source}
	if _, err = s.UpdateRelationPropertySchema(ctx, owner, correctedSchema); err != nil {
		t.Fatal("failed schema update left a receipt or partial write", err)
	}
	schema, err = s.GraphSchema(ctx, owner, SchemaQuery{Name: "EMPLOYED_BY", Category: "relation"})
	if err != nil {
		t.Fatal(err)
	}
	// An explicitly purged assertion cannot block a new enum.
	endedID := domainID(t, receipt, "ended")
	adminApply(t, s, owner, GraphChange{Action: "purge_assertion", ID: endedID, ExpectedVersion: 1})
	change := RelationPropertySchemaUpdate{RequestKey: UUID(), Type: "EMPLOYED_BY", ExpectedVersion: schema.Items[0].Version, LabelChanges: map[string]string{"validity_status": "Temporal status"}, Source: base.Source}
	if _, err = s.UpdateRelationPropertySchema(ctx, owner, change); err != nil {
		t.Fatalf("purged value blocked schema change: %v", err)
	}
	_, err = s.GetAssertion(ctx, owner, endedID)
	if Code(err) != "NOT_FOUND" {
		t.Fatal("purged assertion retained", err)
	}
}

func TestAssertionPropertiesCRUDHistoryTransfersAndIsolation(t *testing.T) {
	s, w, receipt := propertySeed(t)
	ctx := context.Background()
	id := domainID(t, receipt, "current")
	again, err := s.DomainRecord(ctx, "owner", w)
	if err != nil || JSON(again) != JSON(receipt) {
		t.Fatal("creation replay", err)
	}
	schema, err := s.GraphSchema(ctx, "owner", SchemaQuery{Name: "EMPLOYED_BY"})
	if err != nil || len(schema.Items) != 1 || JSON(schema.Items[0].Properties["opaque_number"].Enum) != `[9007199254740992,9007199254740993]` {
		t.Fatal("schema lost exact enum", err, JSON(schema))
	}
	unknown, err := s.GetAssertion(ctx, "owner", domainID(t, receipt, "unknown"))
	if err != nil || len(unknown.Assertion.Properties) != 0 {
		t.Fatal("open period inferred current status", err)
	}
	correction := DomainCorrection{RequestKey: UUID(), ChangeSource: Source{OriginalText: "Fictional correction: not current, zero workload, remove the note."}, Changes: []DomainPatch{{Category: "assertion", ID: id, ExpectedVersion: 1, Patch: rawPatch(`{"properties":{"is_current":false,"validity_status":"ended","workload_pct":0,"note":null}}`)}}}
	r, err := s.DomainCorrect(ctx, "owner", correction)
	if err != nil {
		t.Fatal(err)
	}
	retry, err := s.DomainCorrect(ctx, "owner", correction)
	if err != nil || JSON(retry) != JSON(r) {
		t.Fatal("correction replay", err)
	}
	d, err := s.GetAssertion(ctx, "owner", id)
	if err != nil || d.Assertion.Properties["is_current"] != false || JSON(d.Assertion.Properties["workload_pct"]) != "0" || d.Assertion.Properties["note"] != nil || d.Assertion.Properties["checked_on"] != "2026-11" || JSON(d.Assertion.Properties["opaque_number"]) != "9007199254740993" || d.Assertion.Source != w.Source || d.Assertion.ChangeSource == nil || *d.Assertion.ChangeSource != correction.ChangeSource || d.Assertion.ValidFrom != "2026-01" {
		t.Fatal("property patch lost data/provenance", err, JSON(d))
	}
	if len(d.History) != 0 {
		t.Fatal("correction kept original property values", JSON(d))
	}
	for _, view := range []string{"full", "content"} {
		page, err := s.DomainRead(ctx, "owner", DomainRead{Objects: []DomainRef{{Category: "assertion", ID: id}}, View: view})
		if err != nil || !strings.Contains(JSON(page), "9007199254740993") {
			t.Fatal("read view lost properties", view, err, JSON(page))
		}
	}
	_, err = s.DomainCorrect(ctx, "other", DomainCorrection{RequestKey: UUID(), ChangeSource: w.Source, Changes: []DomainPatch{{Category: "assertion", ID: id, ExpectedVersion: 2, Patch: rawPatch(`{"properties":null}`)}}})
	requireCode(t, err, "NOT_FOUND")
	_, err = s.DomainCorrect(ctx, "owner", DomainCorrection{RequestKey: UUID(), ChangeSource: w.Source, Changes: []DomainPatch{{Category: "assertion", ID: id, ExpectedVersion: 1, Patch: rawPatch(`{"properties":null}`)}}})
	requireCode(t, err, "VERSION_CONFLICT")
	// Unrelated date corrections retain properties, including opaque numbers.
	_, err = s.DomainCorrect(ctx, "owner", DomainCorrection{RequestKey: UUID(), ChangeSource: w.Source, Changes: []DomainPatch{{Category: "assertion", ID: id, ExpectedVersion: 2, Patch: rawPatch(`{"valid_from":null}`)}}})
	if err != nil {
		t.Fatal(err)
	}
	entries := exportAll(t, s, "owner")
	target := sqliteTestStore(t, filepath.Join(t.TempDir(), "target.sqlite"))
	for _, entry := range entries {
		plan := adminPlan(t, target, "target", GraphChange{Action: "import_object", Import: &entry})
		if _, err = target.ApplyGraphChanges(ctx, "target", ApplyGraphPlan{RequestKey: UUID(), PlanID: plan.PlanID}); err != nil {
			t.Fatal("import", entry.Category, err)
		}
	}
	if JSON(exportAll(t, target, "target")) != JSON(entries) {
		t.Fatal("transfer changed properties/definitions/history")
	}
	transferredSchema, err := target.GraphSchema(ctx, "target", SchemaQuery{Name: "EMPLOYED_BY", Category: "relation"})
	if err != nil || len(transferredSchema.Items) != 1 || transferredSchema.Items[0].Properties["validity_status"].Label != "Situation initiale" {
		t.Fatal("transfer lost display label", err, JSON(transferredSchema))
	}
	_, err = s.DomainCorrect(ctx, "owner", DomainCorrection{RequestKey: UUID(), ChangeSource: w.Source, Changes: []DomainPatch{{Category: "assertion", ID: id, ExpectedVersion: 3, Patch: rawPatch(`{"properties":null}`)}}})
	if err != nil {
		t.Fatal(err)
	}
	d, _ = s.GetAssertion(ctx, "owner", id)
	if len(d.Assertion.Properties) != 0 || len(d.History) != 0 {
		t.Fatal("clear all retained previous properties", JSON(d))
	}
	del := DomainDelete{RequestKey: UUID(), Objects: []DomainDeleteTarget{{Category: "assertion", ID: id, ExpectedVersion: 4}}}
	if _, err = s.DomainDelete(ctx, "owner", del); err != nil {
		t.Fatal(err)
	}
	_, err = s.DomainCorrect(ctx, "owner", correction)
	requireCode(t, err, "MEMORY_PURGED")
}

func TestAssertionPropertiesValidationAtomicityAndDefinitions(t *testing.T) {
	s, w, r := propertySeed(t)
	ctx := context.Background()
	id := domainID(t, r, "current")
	for _, patch := range []string{
		`{"properties":{"typo":true}}`, `{"properties":{"is_current":1}}`,
		`{"properties":{"validity_status":"maybe"}}`, `{"properties":{"checked_on":"2026-02-30"}}`,
		`{"properties":{"workload_pct":true}}`, `{"properties":{"note":{"bad":1}}}`,
		`{"properties":{"note":[1]}}`, `{"properties":[]}`, `{"properties":true}`,
		`{"properties":{"BadName":true}}`, `{"properties":{"status":"retracted"}}`,
	} {
		before := adminClock(t, s, "owner")
		_, err := s.DomainCorrect(ctx, "owner", DomainCorrection{RequestKey: UUID(), ChangeSource: w.Source, Changes: []DomainPatch{
			{Category: "assertion", ID: domainID(t, r, "ended"), ExpectedVersion: 1, Patch: rawPatch(`{"properties":{"is_current":true}}`)},
			{Category: "assertion", ID: id, ExpectedVersion: 1, Patch: rawPatch(patch)},
		}})
		if err == nil || adminClock(t, s, "owner") != before {
			t.Fatal("invalid properties partially committed", patch, err)
		}
	}
	for _, d := range []AssertionPropertyDefinition{
		{Description: "Invalid", ValueType: "object"}, {Description: "Invalid", ValueType: "boolean", Enum: []any{1}},
		{Description: "Invalid", ValueType: "number", Enum: []any{1, json.Number("1.0")}},
		{Description: "Invalid", ValueType: "string", Enum: []any{}},
	} {
		_, err := s.DefineGraphType(ctx, "owner", TypeWrite{RequestKey: UUID(), Source: w.Source, Definition: GraphType{Category: "relation", Name: "INVALID", Description: "Invalid fictional type", SubjectKinds: []string{"person"}, ObjectKinds: []string{"organization"}, Properties: map[string]AssertionPropertyDefinition{"example": d}}})
		requireCode(t, err, "INVALID_TYPE")
	}
	// Schema CRUD uses the existing versioned type administration. A definition
	// cannot be removed while an active assertion still carries its value.
	d := w.Definitions[0]
	d.Properties = map[string]AssertionPropertyDefinition{}
	_, err := s.PlanGraphChanges(ctx, "owner", ChangeSet{Source: w.Source, Changes: []GraphChange{{Action: "revise_type", Category: "relation", Name: d.Name, ExpectedVersion: 1, Definition: &d}}})
	requireCode(t, err, "INVALID_GRAPH")
	changes := []GraphChange{{Action: "revise_type", Category: "relation", Name: d.Name, ExpectedVersion: 1, Definition: &d}}
	for _, ref := range []string{"current", "ended"} {
		changes = append(changes, GraphChange{Action: "update_assertion", ID: domainID(t, r, ref), ExpectedVersion: 1, Assertion: &AssertionContent{Kind: "relation", Type: d.Name, SubjectID: domainID(t, r, "person"), ObjectID: domainID(t, r, "company")}})
	}
	p := adminPlan(t, s, "owner", changes...)
	if !strings.Contains(JSON(PreviewPlan(p, PlanQuery{})), "property_definitions") || !strings.Contains(JSON(PreviewPlan(p, PlanQuery{})), "opaque_number") {
		t.Fatal("preview hid property changes")
	}
	if _, err = s.ApplyGraphChanges(ctx, "owner", ApplyGraphPlan{RequestKey: UUID(), PlanID: p.PlanID}); err != nil {
		t.Fatal("atomic schema/value removal", err)
	}
	h, err := s.GraphHistory(ctx, "owner", HistoryQuery{Category: "type", ID: "relation:EMPLOYED_BY"})
	if err != nil || len(h.Items) != 1 || !strings.Contains(JSON(h), "9007199254740993") {
		t.Fatal("schema history lost exact enum", err, JSON(h))
	}
	// Historical properties remain transferable after their definition is removed.
	entries := exportAll(t, s, "owner")
	target := sqliteTestStore(t, filepath.Join(t.TempDir(), "historic.sqlite"))
	for _, entry := range entries {
		adminApply(t, target, "target", GraphChange{Action: "import_object", Import: &entry})
	}
	if JSON(entries) != JSON(exportAll(t, target, "target")) {
		t.Fatal("historical property transfer changed")
	}
}

func TestAssertionPropertiesTypedQueriesAndPagination(t *testing.T) {
	s, _, receipt := propertySeed(t)
	ctx := context.Background()
	for _, tc := range []struct {
		name, op string
		value    any
		count    int
	}{
		{"is_current", "eq", true, 1}, {"is_current", "eq", false, 1},
		{"is_current", "ne", true, 1}, {"workload_pct", "eq", 0, 1},
		{"workload_pct", "gt", 0, 1}, {"workload_pct", "lte", 100, 2},
		{"validity_status", "ne", "ongoing", 1}, {"checked_on", "eq", "2026-11", 1},
	} {
		filters := []AssertionPropertyFilter{{Name: tc.name, Op: tc.op, Value: tc.value}}
		q := DomainSearch{Corpus: "assertions", Type: "EMPLOYED_BY", Properties: filters, Limit: 1}
		seen := map[string]bool{}
		for {
			page, err := s.DomainSearch(ctx, "owner", q)
			if err != nil {
				t.Fatal(tc, err)
			}
			for _, item := range page.Items {
				if seen[item.ID] {
					t.Fatal("duplicate property page")
				}
				seen[item.ID] = true
			}
			if page.Complete {
				break
			}
			q.Cursor = page.NextCursor
		}
		if len(seen) != tc.count || seen[domainID(t, receipt, "unknown")] {
			t.Fatal("missing/false/zero property query", tc, seen)
		}
		graph, err := s.SearchGraph(ctx, "owner", GraphQuery{Type: q.Type, EntityID: domainID(t, receipt, "person"), Properties: filters})
		if err != nil || len(graph.Items) != tc.count {
			t.Fatal("graph filter", tc, err)
		}
		out, err := s.QueryKnowledge(ctx, "owner", KnowledgeRequest{Queries: []KnowledgeQuery{{Key: "count", Aggregate: "count", Match: []KnowledgeMatch{{Types: []string{q.Type}, Properties: filters}}}}})
		if err != nil || out.Results[0].Error != "" || out.Results[0].Groups[0].Count != int64(tc.count) {
			t.Fatal("aggregate property query", tc, err, JSON(out))
		}
	}
	for _, filter := range []AssertionPropertyFilter{{Name: "is_current", Op: "eq", Value: 0}, {Name: "is_current", Op: "gt", Value: true}, {Name: "unknown", Op: "eq", Value: true}, {Name: "note' OR 1=1 --", Op: "eq", Value: "x"}, {Name: "workload_pct", Op: "eq", Value: json.Number("9007199254740993")}} {
		_, err := s.DomainSearch(ctx, "owner", DomainSearch{Corpus: "assertions", Type: "EMPLOYED_BY", Properties: []AssertionPropertyFilter{filter}})
		if err == nil {
			t.Fatal("invalid property filter", JSON(filter))
		}
		out, err := s.QueryKnowledge(ctx, "owner", KnowledgeRequest{Queries: []KnowledgeQuery{{Key: "bad", Match: []KnowledgeMatch{{Types: []string{"EMPLOYED_BY"}, Properties: []AssertionPropertyFilter{filter}}}}}})
		if err != nil || out.Results[0].Error == "" {
			t.Fatal("query hid invalid property", err, JSON(out))
		}
	}
	filter := []AssertionPropertyFilter{{Name: "is_current", Op: "eq", Value: true}}
	for _, q := range []DomainSearch{{Properties: filter}, {Corpus: "assertions", Properties: filter}, {Corpus: "memories", Type: "EMPLOYED_BY", Properties: filter}} {
		if _, err := s.DomainSearch(ctx, "owner", q); err == nil {
			t.Fatal("ignored property filter", JSON(q))
		}
	}
	page, err := s.DomainSearch(ctx, "owner", DomainSearch{Corpus: "assertions", Type: "EMPLOYED_BY", Properties: []AssertionPropertyFilter{{Name: "workload_pct", Op: "gte", Value: 0}}, Limit: 1})
	if err != nil || page.NextCursor == "" {
		t.Fatal("missing pagination", err)
	}
	_, err = s.DomainSearch(ctx, "owner", DomainSearch{Corpus: "assertions", Type: "EMPLOYED_BY", Properties: filter, Limit: 1, Cursor: page.NextCursor})
	requireCode(t, err, "INVALID_CURSOR")
	other, err := s.DomainSearch(ctx, "other", DomainSearch{Corpus: "assertions", Type: "EMPLOYED_BY", Properties: filter})
	if err == nil || len(other.Items) != 0 {
		t.Fatal("property query leaked another owner's schema")
	}
}

func TestAssertionPropertiesMigrationPreservesFactsAndBacksUp(t *testing.T) {
	s, _, r := domainSeed(t)
	ctx := context.Background()
	before, err := s.GetAssertion(ctx, "owner", domainID(t, r, "price"))
	if err != nil {
		t.Fatal(err)
	}
	restoreLegacyFactColumns(t, s, 6)
	if err = s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err = s.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	after, err := s.GetAssertion(ctx, "owner", before.Assertion.ID)
	if err != nil || JSON(before) != JSON(after) {
		t.Fatal("migration rewrote a fact", err)
	}
	backups, err := filepath.Glob(s.path + ".before-graph-admin-*.sqlite")
	if err != nil || len(backups) != 1 {
		t.Fatal("missing backup", backups, err)
	}
	backup, err := OpenSQLite(backups[0])
	if err != nil {
		t.Fatal(err)
	}
	defer backup.Close(ctx)
	version, err := backup.GraphSchemaVersion(ctx)
	if err != nil || version != 6 {
		t.Fatal("backup is not schema 6", version, err)
	}
	if err = s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	again, _ := filepath.Glob(s.path + ".before-graph-admin-*.sqlite")
	if len(again) != 1 {
		t.Fatal("migration repeated backup")
	}
}

func TestAssertionPropertiesOnAttributesLegacyWritesAndJoins(t *testing.T) {
	s, w, receipt := propertySeed(t)
	ctx := context.Background()
	d := GraphType{Category: "attribute", Name: "JOB_TITLE", Description: "Fictional job title", SubjectKinds: []string{"person"}, ValueType: "string", Properties: w.Definitions[0].Properties}
	definition := TypeWrite{RequestKey: UUID(), Definition: d, Source: w.Source}
	for range 2 {
		result, err := s.DefineGraphType(ctx, "owner", definition)
		if err != nil || JSON(result.Properties["opaque_number"].Enum) != `[9007199254740992,9007199254740993]` {
			t.Fatal("type write/replay rounded enum", err, JSON(result))
		}
	}
	writing := AssertionWrite{RequestKey: UUID(), Kind: "attribute", Type: "JOB_TITLE", SubjectID: domainID(t, receipt, "person"), Value: "Engineer", Source: w.Source, Properties: map[string]any{"is_current": true, "opaque_number": json.Number("9007199254740993"), "note": "Fictional R&D role"}}
	a, err := s.RememberAssertion(ctx, "owner", writing)
	if err != nil {
		t.Fatal(err)
	}
	again, err := s.RememberAssertion(ctx, "owner", writing)
	if err != nil || JSON(again) != JSON(a) {
		t.Fatal("assertion replay changed properties", err)
	}
	literal, err := s.DomainSearch(ctx, "owner", DomainSearch{Corpus: "assertions", Type: "JOB_TITLE", Text: "r d"})
	if err != nil || len(literal.Items) != 1 {
		t.Fatal("property text was JSON-escaped before literal search", err, JSON(literal))
	}
	writing.Properties = map[string]any{"is_current": false, "opaque_number": json.Number("9007199254740993")}
	writing.RequestKey = UUID()
	if _, err = s.ReviseAssertion(ctx, "owner", AssertionRevision{RequestKey: writing.RequestKey, ID: a.ID, ExpectedVersion: 1, Replacement: writing}); err != nil {
		t.Fatal(err)
	}
	out, err := s.QueryKnowledge(ctx, "owner", KnowledgeRequest{Queries: []KnowledgeQuery{{Key: "titles", Match: []KnowledgeMatch{
		{Types: []string{"JOB_TITLE"}, Subject: "?person", Properties: []AssertionPropertyFilter{{Name: "is_current", Op: "eq", Value: false}}},
		{Types: []string{"EMPLOYED_BY"}, Subject: "?person", Properties: []AssertionPropertyFilter{{Name: "workload_pct", Op: "eq", Value: 0}}},
	}}}})
	if err != nil || out.Results[0].Error != "" || len(out.Results[0].Facts) != 1 || len(out.Results[0].Facts[0].Evidence) != 1 || out.Results[0].Facts[0].Evidence[0].ID != domainID(t, receipt, "ended") {
		t.Fatal("property joins lost witness", err, JSON(out))
	}
	// A type-name collision must not silently combine incompatible definitions.
	graphType(t, s, "owner", GraphType{Category: "relation", Name: "JOB_TITLE", Description: "Fictional colliding relation", SubjectKinds: []string{"person"}, ObjectKinds: []string{"organization"}})
	_, err = s.DomainSearch(ctx, "owner", DomainSearch{Corpus: "assertions", Type: "JOB_TITLE", Properties: []AssertionPropertyFilter{{Name: "is_current", Op: "eq", Value: false}}})
	requireCode(t, err, "INVALID_TYPE")
	page, err := s.DomainSearch(ctx, "owner", DomainSearch{Corpus: "assertions", Kind: "attribute", Type: "JOB_TITLE", Properties: []AssertionPropertyFilter{{Name: "is_current", Op: "eq", Value: false}}})
	if err != nil || len(page.Items) != 1 {
		t.Fatal("explicit property type disambiguation", err)
	}
}

func TestAssertionPropertiesMigrationRollbackAndBounds(t *testing.T) {
	s, _, _ := domainSeed(t)
	ctx := context.Background()
	if _, err := s.writer.ExecContext(ctx, `DELETE FROM graph_migrations WHERE version>=7; CREATE TRIGGER fail_v7 BEFORE INSERT ON graph_migrations WHEN new.version=7 BEGIN SELECT RAISE(ABORT,'fixture rollback'); END;`); err != nil {
		t.Fatal(err)
	}
	if err := s.Migrate(ctx); err == nil {
		t.Fatal("migration ignored failed registration")
	}
	version, err := s.GraphSchemaVersion(ctx)
	if err != nil || version != 6 {
		t.Fatal("migration failed to roll back", version, err)
	}
	properties := map[string]any{}
	for i := range 33 {
		properties["p"+strings.Repeat("x", i)] = true
	}
	if err := validatePropertyShape(properties); err == nil {
		t.Fatal("unbounded property count")
	}
	if err := validatePropertyShape(map[string]any{"note": strings.Repeat("x", 1025)}); err == nil {
		t.Fatal("unbounded property string")
	}
	for _, value := range []any{nil, []any{1}, map[string]any{"nested": true}} {
		if err := validatePropertyShape(map[string]any{"value": value}); err == nil {
			t.Fatal("non-scalar property", value)
		}
	}
}
