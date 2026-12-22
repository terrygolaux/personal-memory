package memory

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

func knowledgeSeed(t *testing.T) (*SQLite, DomainReceipt) {
	t.Helper()
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "knowledge.sqlite"))
	w := DomainRecord{RequestKey: UUID(), Source: Source{OriginalText: "Fictional exact evidence: Alice's comparable race times, two clubs, monthly fibre price and outage."}, Definitions: []GraphType{
		{Category: "entity", Name: "subscription", Description: "Fictional subscription"},
		{Category: "attribute", Name: "SECONDS", Description: "Fictional dated time in seconds; context separates comparable formats", SubjectKinds: []string{"person"}, ValueType: "number"},
		{Category: "attribute", Name: "PRICE", Description: "Fictional subscription price EUR", SubjectKinds: []string{"subscription"}, ValueType: "number"},
		{Category: "attribute", Name: "DOWNLOAD", Description: "Fictional offered Mbps", SubjectKinds: []string{"subscription"}, ValueType: "number"},
		{Category: "attribute", Name: "BILLING", Description: "Fictional billing period", SubjectKinds: []string{"subscription"}, ValueType: "string"},
		{Category: "relation", Name: "MEMBER_OF", Description: "Fictional club membership", SubjectKinds: []string{"person"}, ObjectKinds: []string{"organization"}},
	}}
	for _, v := range []struct {
		ref     string
		value   float64
		context string
	}{{"race1", 30.1, "pool25"}, {"race2", 29.5, "pool25"}, {"race3", 29.5, "pool25"}, {"race4", 34.6, "pool50"}} {
		w.Assertions = append(w.Assertions, DomainNewAssertion{Ref: v.ref, AssertionContent: AssertionContent{Kind: "attribute", Type: "SECONDS", SubjectID: "$me", ContextID: "$" + v.context, Value: v.value, ValidFrom: "2023-06-01", ValidTo: "2023-06-01"}})
	}
	for _, club := range []string{"clubA", "clubB"} {
		for _, person := range []string{"me", "peer"} {
			w.Assertions = append(w.Assertions, DomainNewAssertion{AssertionContent: AssertionContent{Kind: "relation", Type: "MEMBER_OF", SubjectID: "$" + person, ObjectID: "$" + club, PeriodLabel: "2023"}})
		}
	}
	w.Assertions = append(w.Assertions,
		DomainNewAssertion{Ref: "price", AssertionContent: AssertionContent{Kind: "attribute", Type: "PRICE", SubjectID: "$sub", Value: 24.99}},
		DomainNewAssertion{Ref: "billing", AssertionContent: AssertionContent{Kind: "attribute", Type: "BILLING", SubjectID: "$sub", Value: "monthly"}},
	)
	w.Memories = []DomainNewMemory{{Ref: "outage", Kind: "event", MemoryContent: MemoryContent{Text: "Fictional Internet outage, night of 20–21 October; fixed by restarting the router.", OccurredAt: "2026-10-20", Entities: []EntityReference{{ID: "$me", Role: "subject"}}}}}
	for _, v := range []struct{ ref, name, kind string }{{"me", "Fictional Alice", "person"}, {"peer", "Fictional Bob", "person"}, {"clubA", "Fictional Club A", "organization"}, {"clubB", "Fictional Club B", "organization"}, {"pool25", "50 backstroke (25 m)", "project"}, {"pool50", "50 backstroke (50 m)", "project"}, {"sub", "Fictional fibre", "subscription"}} {
		w.Entities = append(w.Entities, DomainBinding{Ref: v.ref, Create: &DomainNewEntity{Name: v.name, Kind: v.kind}})
	}
	out, err := s.DomainRecord(context.Background(), "owner", w)
	if err != nil {
		t.Fatal(err)
	}
	return s, out
}

// knowledgeObjectID returns the ID of an object or created identity by its ref.
func knowledgeObjectID(t *testing.T, r DomainReceipt, ref string) string {
	t.Helper()
	for _, o := range r.Objects {
		if o.Ref == ref {
			return o.ID
		}
	}
	t.Fatal("missing ref", ref)
	return ""
}

func TestKnowledgeGroupedQueriesAndJoinedEvidence(t *testing.T) {
	s, seed := knowledgeSeed(t)
	ctx := context.Background()
	alias := "Fictional alias"
	_, err := s.UpdateEntity(ctx, "owner", EntityUpdate{RequestKey: UUID(), ID: knowledgeObjectID(t, seed, "me"), ExpectedVersion: 1, Aliases: &[]string{alias}, Source: Source{OriginalText: "Fictional Alice uses this alias"}})
	if err != nil {
		t.Fatal(err)
	}
	request := KnowledgeRequest{Entities: []KnowledgeEntity{{Ref: "me", Name: alias}, {Ref: "sub", Name: "Fictional fibre"}}, Queries: []KnowledgeQuery{
		{Key: "records", Match: []KnowledgeMatch{{Types: []string{"SECONDS"}, Subject: "$me"}}, Aggregate: "min", GroupBy: []string{"context"}},
		{Key: "count", Match: []KnowledgeMatch{{Types: []string{"SECONDS"}, Subject: "?person"}, {Types: []string{"MEMBER_OF"}, Subject: "?person", Object: "?club"}}, Aggregate: "count"},
		{Key: "subscription", Match: []KnowledgeMatch{{Types: []string{"PRICE", "BILLING"}, Subject: "$sub"}}},
		{Key: "cheap", Match: []KnowledgeMatch{{Types: []string{"PRICE"}, Values: []KnowledgeComparison{{Op: "lt", Value: 25}}}}},
		{Key: "outage", Memory: &KnowledgeMemoryQuery{Entity: "$me", Text: "outage"}},
	}}
	before, _ := s.GraphOverview(ctx, "owner")
	out, err := s.QueryKnowledge(ctx, "owner", request)
	if err != nil {
		t.Fatal(err)
	}
	for _, r := range out.Results {
		if r.Error != "" || !r.Complete {
			t.Fatalf("incomplete read %#v", r)
		}
	}
	if len(out.Results[0].Groups) != 2 {
		t.Fatal("formats were not separated", JSON(out))
	}
	for _, g := range out.Results[0].Groups {
		if g.By["context"] == knowledgeObjectID(t, seed, "pool25") && (g.Value != float64(29.5) || g.Ties != 2 || g.Count != 3) {
			t.Fatal("incorrect tied best known performance", JSON(g))
		}
		if g.Witness == nil || g.Witness.Assertion.Source.OriginalText == "" || g.Witness.Assertion.ValidFrom != "2023-06-01" {
			t.Fatal("lost witness/source/date")
		}
	}
	if len(out.Results[1].Groups) != 1 || out.Results[1].Groups[0].Count != 4 {
		t.Fatal("join fan-out inflated the count", JSON(out.Results[1]))
	}
	if len(out.Results[2].Facts) != 2 || len(out.Results[3].Facts) != 1 || len(out.Results[4].Memories) != 1 {
		t.Fatal("lost complementary evidence", JSON(out))
	}
	joined, err := s.QueryKnowledge(ctx, "owner", KnowledgeRequest{Queries: []KnowledgeQuery{{Key: "peers", Match: []KnowledgeMatch{{Types: []string{"MEMBER_OF"}, Subject: "?person", Object: "?club"}, {Types: []string{"MEMBER_OF"}, Subject: knowledgeObjectID(t, seed, "me"), Object: "?club"}}}}})
	if err != nil || len(joined.Results[0].Facts) != 4 {
		t.Fatal("joined read", err, JSON(joined))
	}
	for _, f := range joined.Results[0].Facts {
		if len(f.Evidence) != 1 || f.Evidence[0].ObjectID != f.Assertion.ObjectID {
			t.Fatal("missing joined proof")
		}
	}
	after, _ := s.GraphOverview(ctx, "owner")
	if Hash(before) != Hash(after) {
		t.Fatal("read changed the graph")
	}
}

func TestKnowledgeCorrectionEnrichmentAndNineJournalEntries(t *testing.T) {
	s, seed := knowledgeSeed(t)
	ctx := context.Background()
	source := Source{OriginalText: "Fictional fibre is monthly and offers 2000 Mbps, no known start date."}
	price := knowledgeObjectID(t, seed, "price")
	if _, err := s.DomainCorrect(ctx, "owner", DomainCorrection{RequestKey: UUID(), ChangeSource: source, Changes: []DomainPatch{{Category: "assertion", ID: price, ExpectedVersion: 1, Patch: rawPatch(`{"period_label":"monthly; start unknown"}`)}}}); err != nil {
		t.Fatal(err)
	}
	r, err := s.DomainRecord(ctx, "owner", DomainRecord{RequestKey: UUID(), Entities: []DomainBinding{{Ref: "sub", Name: "Fictional fibre"}}, Source: source, Assertions: []DomainNewAssertion{{AssertionContent: AssertionContent{Kind: "attribute", Type: "DOWNLOAD", SubjectID: "$sub", Value: 2000}}}})
	if err != nil {
		t.Fatal(err)
	}
	if len(r.Objects) != 1 || r.Objects[0].Category != "assertion" {
		t.Fatal("enrichment duplicated identity", JSON(r))
	}
	d, err := s.GetAssertion(ctx, "owner", price)
	if err != nil || d.Assertion.Version != 2 || d.Assertion.Source == source || d.Assertion.ChangeSource == nil || *d.Assertion.ChangeSource != source || len(d.History) != 0 || d.Assertion.ValidFrom != "" {
		t.Fatal("lost correction evidence/history", err, JSON(d))
	}
	me := []DomainBinding{{Ref: "me", ID: knowledgeObjectID(t, seed, "me")}}
	unit := DomainRecord{RequestKey: UUID(), Entities: me, Source: Source{OriginalText: "Fictional clean & jerk touch-and-go, 2 consecutive repetitions at 90 kg, 1 June 2023."}, Memories: []DomainNewMemory{{Kind: "event", MemoryContent: MemoryContent{Text: "Fictional clean & jerk touch-and-go, 2 consecutive repetitions at 90 kg.", OccurredAt: "2023-06-01", Entities: []EntityReference{{ID: "$me", Role: "participant"}}}}}}
	u, err := s.DomainRecord(ctx, "owner", unit)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := s.Get(ctx, "owner", u.Objects[0].ID)
	if err != nil || stored.Memory.Source != unit.Source || !strings.Contains(stored.Memory.Text, "2 consecutive") || stored.Memory.OccurredAt != "2023-06-01" {
		t.Fatal("unit performance lost precision")
	}
	journal := DomainRecord{RequestKey: UUID(), Entities: me, Source: Source{OriginalText: "Fictional exact journal excerpts for nine explicitly selected events."}}
	for i := 1; i <= 9; i++ {
		journal.Memories = append(journal.Memories, DomainNewMemory{Kind: "event", MemoryContent: MemoryContent{Text: fmt.Sprintf("Fictional journal event %d", i), OccurredAt: fmt.Sprintf("2023-01-%02d", i), Entities: []EntityReference{{ID: "$me"}}}})
	}
	j, err := s.DomainRecord(ctx, "owner", journal)
	if err != nil || len(j.Objects) != 9 {
		t.Fatal("journal batch", err, JSON(j))
	}
	for _, o := range j.Objects {
		if o.Category != "memory" {
			t.Fatal("journal batch created an identity", JSON(j))
		}
	}
}

func TestKnowledgeRollbackReplayAndPurgedReceipt(t *testing.T) {
	s, _ := knowledgeSeed(t)
	ctx := context.Background()
	base := DomainRecord{RequestKey: UUID(), Entities: []DomainBinding{{Ref: "new", Create: &DomainNewEntity{Name: "New fictional identity", Kind: "person"}}}, Source: Source{OriginalText: "Fictional event on 10 October 2026."}, Memories: []DomainNewMemory{{Ref: "memory", Kind: "event", MemoryContent: MemoryContent{Text: "Fictional event", OccurredAt: "2026-10-10", Entities: []EntityReference{{ID: "$new"}}}}}}
	before, _ := s.GraphOverview(ctx, "owner")
	bad := base
	bad.Assertions = []DomainNewAssertion{{AssertionContent: AssertionContent{Kind: "attribute", Type: "UNKNOWN", SubjectID: "$new", Value: 1}}}
	if _, err := s.DomainRecord(ctx, "owner", bad); Code(err) != "UNKNOWN_TYPE" {
		t.Fatal("invalid batch accepted", err)
	}
	after, _ := s.GraphOverview(ctx, "owner")
	if Hash(before) != Hash(after) {
		t.Fatal("partial identity/memory survived rollback")
	}
	var audit, receipt int
	s.reader.QueryRowContext(ctx, "SELECT count(*) FROM graph_audit WHERE request_key=?", base.RequestKey).Scan(&audit)
	s.reader.QueryRowContext(ctx, "SELECT count(*) FROM operations WHERE key=?", base.RequestKey).Scan(&receipt)
	if audit != 0 || receipt != 0 {
		t.Fatal("rollback left audit/receipt")
	}
	outputs := make(chan DomainReceipt, 8)
	errs := make(chan error, 8)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() { defer wg.Done(); r, e := s.DomainRecord(ctx, "owner", base); outputs <- r; errs <- e }()
	}
	wg.Wait()
	close(outputs)
	close(errs)
	for e := range errs {
		if e != nil {
			t.Fatal(e)
		}
	}
	var first DomainReceipt
	for r := range outputs {
		if first.Revision == 0 {
			first = r
		}
		if canonicalHash(r) != canonicalHash(first) {
			t.Fatal("retry changed receipt")
		}
	}
	conflict := base
	conflict.Source.OriginalText = "Different fictional input"
	if _, e := s.DomainRecord(ctx, "owner", conflict); Code(e) != "IDEMPOTENCY_CONFLICT" {
		t.Fatal("changed retry accepted", e)
	}
	if _, err := s.Delete(ctx, "owner", Delete{RequestKey: UUID(), ID: knowledgeObjectID(t, first, "memory"), ExpectedVersion: 1}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.DomainRecord(ctx, "owner", base); Code(err) != "MEMORY_PURGED" {
		t.Fatal("purged receipt replay", err)
	}
}

func TestKnowledgeIdentityErrorsAreScopedAndNeverChooseHomonyms(t *testing.T) {
	s, seed := knowledgeSeed(t)
	ctx := context.Background()
	for i := 0; i < 2; i++ {
		adminEntity(t, s, "owner", "person", "Fictional homonym")
	}
	out, err := s.QueryKnowledge(ctx, "owner", KnowledgeRequest{Entities: []KnowledgeEntity{{Ref: "ambiguous", Name: "Fictional homonym"}, {Ref: "missing", Name: "Unknown fictional name"}}, Queries: []KnowledgeQuery{
		{Key: "ambiguous", Match: []KnowledgeMatch{{Types: []string{"SECONDS"}, Subject: "$ambiguous"}}},
		{Key: "missing", Memory: &KnowledgeMemoryQuery{Entity: "$missing"}},
		{Key: "other", Match: []KnowledgeMatch{{Types: []string{"SECONDS"}, Subject: knowledgeObjectID(t, seed, "me")}}, Aggregate: "count"},
	}})
	if err != nil || out.Results[0].Error != "AMBIGUOUS_ENTITY" || len(out.Resolutions[0].Candidates) != 2 || out.Results[1].Error != "NOT_FOUND" || !out.Results[2].Complete || out.Results[2].Groups[0].Count != 4 {
		t.Fatal("scoped identity errors", err, JSON(out))
	}
	before, _ := s.GraphOverview(ctx, "owner")
	w := DomainRecord{RequestKey: UUID(), Entities: []DomainBinding{{Ref: "a", Name: "Fictional homonym"}}, Source: adminSource, Memories: []DomainNewMemory{{Kind: "fact", MemoryContent: MemoryContent{Text: "Fictional", Entities: []EntityReference{{ID: "$a"}}}}}}
	if _, e := s.DomainRecord(ctx, "owner", w); Code(e) != "AMBIGUOUS_ENTITY" {
		t.Fatal("homonym picked", e)
	}
	w.Entities = []DomainBinding{{Ref: "a", Create: &DomainNewEntity{Name: "Same new name", Kind: "person"}}, {Ref: "b", Create: &DomainNewEntity{Name: "same new name", Kind: "person"}}}
	if _, e := s.DomainRecord(ctx, "owner", w); Code(e) != "ENTITY_CONFLICT" {
		t.Fatal("duplicate new identity", e)
	}
	w.Entities = []DomainBinding{{Ref: "a", Create: &DomainNewEntity{Name: "Fictional Alice", Kind: "person"}}}
	if _, e := s.DomainRecord(ctx, "owner", w); Code(e) != "ENTITY_CONFLICT" {
		t.Fatal("existing identity created again", e)
	}
	after, _ := s.GraphOverview(ctx, "owner")
	if Hash(before) != Hash(after) {
		t.Fatal("identity refusal changed graph")
	}
	foreignID := adminEntity(t, s, "other", "person", "Other owner's fictional identity").ID
	_, err = s.DomainRecord(ctx, "owner", DomainRecord{RequestKey: UUID(), Source: adminSource, Assertions: []DomainNewAssertion{{AssertionContent: AssertionContent{Kind: "attribute", Type: "SECONDS", SubjectID: foreignID, Value: 1}}}})
	if Code(err) != "NOT_FOUND" {
		t.Fatal("foreign raw endpoint should be an actionable identity error", err)
	}
	foreign, e := s.QueryKnowledge(ctx, "other", KnowledgeRequest{Entities: []KnowledgeEntity{{Ref: "me", ID: knowledgeObjectID(t, seed, "me")}}, Queries: []KnowledgeQuery{{Key: "identity", Memory: &KnowledgeMemoryQuery{Entity: "$me"}}}})
	if e != nil || foreign.Resolutions[0].Error != "NOT_FOUND" || foreign.Results[0].Error != "NOT_FOUND" {
		t.Fatal("owner isolation", e, JSON(foreign))
	}
}

func TestKnowledgePaginationRevisionAndByteBudget(t *testing.T) {
	s, seed := knowledgeSeed(t)
	ctx := context.Background()
	request := KnowledgeRequest{Entities: []KnowledgeEntity{{Ref: "me", ID: knowledgeObjectID(t, seed, "me")}}, Queries: []KnowledgeQuery{{Key: "page", Match: []KnowledgeMatch{{Types: []string{"SECONDS"}, Subject: "$me"}}, OrderBy: "value", Descending: true, Limit: 1}}}
	seen := map[string]bool{}
	last := 100.0
	for {
		r, e := s.QueryKnowledge(ctx, "owner", request)
		if e != nil || r.Results[0].Error != "" {
			t.Fatal(e, JSON(r))
		}
		page := r.Results[0]
		if len(page.Facts) != 1 {
			t.Fatal("missing page")
		}
		f := page.Facts[0]
		if seen[f.Assertion.ID] || f.Assertion.Value.(json.Number).String() == "" {
			t.Fatal("duplicate/rounded value")
		}
		seen[f.Assertion.ID] = true
		n, _ := strconvNumber(f.Assertion.Value)
		if n > last {
			t.Fatal("sort lost")
		}
		last = n
		if page.Complete {
			break
		}
		request.Queries[0].Cursor = page.NextCursor
	}
	if len(seen) != 4 {
		t.Fatal("pagination lost facts")
	}
	request.Queries[0].Cursor = ""
	r, _ := s.QueryKnowledge(ctx, "owner", request)
	cursor := r.Results[0].NextCursor
	request.Queries[0].Cursor = cursor
	request.Queries[0].Descending = false
	r, _ = s.QueryKnowledge(ctx, "owner", request)
	if r.Results[0].Error != "INVALID_CURSOR" {
		t.Fatal("changed filters accepted")
	}
	request.Queries[0].Descending = true
	if _, e := s.DomainRecord(ctx, "owner", DomainRecord{RequestKey: UUID(), Source: adminSource, Memories: []DomainNewMemory{{Kind: "fact", MemoryContent: MemoryContent{Text: "Unrelated fictional fact"}}}}); e != nil {
		t.Fatal(e)
	}
	r, _ = s.QueryKnowledge(ctx, "owner", request)
	if r.Results[0].Error != "STALE_PLAN" {
		t.Fatal("mixed revisions accepted")
	}
	longSource := Source{OriginalText: "Fictional evidence " + strings.Repeat("x", 1800)}
	w := DomainRecord{RequestKey: UUID(), Entities: []DomainBinding{{Ref: "me", ID: knowledgeObjectID(t, seed, "me")}}, Source: adminSource}
	for i := 0; i < 4; i++ {
		w.Assertions = append(w.Assertions, DomainNewAssertion{AssertionContent: AssertionContent{Kind: "attribute", Type: "SECONDS", SubjectID: "$me", ContextID: knowledgeObjectID(t, seed, "pool25"), Value: 100 + i, Source: &longSource}})
	}
	if _, e := s.DomainRecord(ctx, "owner", w); e != nil {
		t.Fatal(e)
	}
	grouped := KnowledgeRequest{Entities: request.Entities}
	for i := 0; i < 10; i++ {
		grouped.Queries = append(grouped.Queries, KnowledgeQuery{Key: fmt.Sprintf("q%d", i), Match: []KnowledgeMatch{{Types: []string{"SECONDS"}, Subject: "$me", Values: []KnowledgeComparison{{Op: "gte", Value: 100}}}}, Limit: 50})
	}
	r, e := s.QueryKnowledge(ctx, "owner", grouped)
	if e != nil || len(JSON(r)) > 64000 {
		t.Fatal("response budget", e)
	}
	for _, page := range r.Results {
		if page.Error != "" || page.Complete || len(page.Facts) < 1 || page.NextCursor == "" {
			t.Fatal("byte budget lost continuation", JSON(page))
		}
		if page.Facts[0].Assertion.Source != longSource {
			t.Fatal("proof truncated")
		}
	}
}

func strconvNumber(v any) (float64, error) {
	var n float64
	err := json.Unmarshal([]byte(JSON(v)), &n)
	return n, err
}

func TestKnowledgeRejectsUnsafeQueries(t *testing.T) {
	s, seed := knowledgeSeed(t)
	ctx := context.Background()
	for _, q := range []KnowledgeQuery{
		{Key: "cartesian", Match: []KnowledgeMatch{{Types: []string{"SECONDS"}}, {Types: []string{"PRICE"}}}},
		{Key: "mixedunits", Match: []KnowledgeMatch{{Types: []string{"SECONDS", "PRICE"}}}, Aggregate: "min"},
		{Key: "badvalue", Match: []KnowledgeMatch{{Types: []string{"SECONDS"}, Values: []KnowledgeComparison{{Op: "eq", Value: "30"}}}}},
		{Key: "sql", Match: []KnowledgeMatch{{Types: []string{"SECONDS); DROP TABLE entities;--"}}}},
	} {
		r, e := s.QueryKnowledge(ctx, "owner", KnowledgeRequest{Queries: []KnowledgeQuery{q}})
		if e != nil || r.Results[0].Error == "" || r.Results[0].Complete {
			t.Fatal("unsafe query accepted", e, JSON(r))
		}
	}
	_, e := s.DomainRecord(ctx, "owner", DomainRecord{RequestKey: UUID(), Source: adminSource, Assertions: []DomainNewAssertion{{AssertionContent: AssertionContent{Kind: "attribute", Type: "SECONDS", SubjectID: knowledgeObjectID(t, seed, "me"), Value: json.Number("9007199254740993")}}}})
	if e != nil {
		t.Fatal("opaque write rounded/rejected", e)
	}
	r, e := s.QueryKnowledge(ctx, "owner", KnowledgeRequest{Queries: []KnowledgeQuery{{Key: "big", Match: []KnowledgeMatch{{Types: []string{"SECONDS"}}}, Aggregate: "max"}}})
	if e != nil || r.Results[0].Error != "INVALID_VALUE" {
		t.Fatal("unsafe numeric aggregate", e, JSON(r))
	}
}

func TestKnowledgeSnapshotsPaginationAndTypedValues(t *testing.T) {
	s, seed := knowledgeSeed(t)
	ctx := context.Background()
	me := knowledgeObjectID(t, seed, "me")
	q := KnowledgeRequest{Queries: []KnowledgeQuery{{Key: "groups", Match: []KnowledgeMatch{{Types: []string{"SECONDS"}}}, Aggregate: "min", GroupBy: []string{"context"}, Limit: 1}}}
	seen := map[string]bool{}
	for {
		r, err := s.QueryKnowledge(ctx, "owner", q)
		if err != nil || r.Results[0].Error != "" {
			t.Fatal(err, JSON(r))
		}
		page := r.Results[0]
		if len(page.Groups) != 1 || seen[page.Groups[0].By["context"]] {
			t.Fatal("lost aggregate group", JSON(page))
		}
		seen[page.Groups[0].By["context"]] = true
		if page.Complete {
			break
		}
		q.Queries[0].Cursor = page.NextCursor
	}
	if len(seen) != 2 {
		t.Fatal("aggregate groups missing")
	}
	w := DomainRecord{RequestKey: UUID(), Source: Source{OriginalText: "Fictional false flag, exact zero, and two narrative episodes"},
		Definitions: []GraphType{{Category: "attribute", Name: "FLAG", Description: "Fictional flag", SubjectKinds: []string{"person"}, ValueType: "boolean"}},
		Assertions: []DomainNewAssertion{
			{AssertionContent: AssertionContent{Kind: "attribute", Type: "FLAG", SubjectID: me, Value: false}},
			{AssertionContent: AssertionContent{Kind: "attribute", Type: "SECONDS", SubjectID: me, Value: 0, PeriodLabel: "zero-example", ValidFrom: "2024", ValidTo: "2024"}},
		},
		Memories: []DomainNewMemory{
			{Kind: "fact", MemoryContent: MemoryContent{Text: "Fictional episode one"}},
			{Kind: "fact", MemoryContent: MemoryContent{Text: "Fictional episode two"}},
		}}
	writeCtx, writeMetrics := WithStorageMetrics(ctx)
	if _, err := s.DomainRecord(writeCtx, "owner", w); err != nil {
		t.Fatal(err)
	}
	if m := writeMetrics.Snapshot(); m.Calls != 1 || m.Writes != 1 {
		t.Fatal("recording split transactions", m)
	}
	request := KnowledgeRequest{Queries: []KnowledgeQuery{
		{Key: "flag", Match: []KnowledgeMatch{{Types: []string{"FLAG"}, Values: []KnowledgeComparison{{Op: "eq", Value: false}}}}},
		{Key: "zero", Match: []KnowledgeMatch{{Types: []string{"SECONDS"}, At: "2024-06", PeriodLabel: "zero-example", Values: []KnowledgeComparison{{Op: "eq", Value: 0}}}}},
		{Key: "past", Match: []KnowledgeMatch{{Types: []string{"SECONDS"}, At: "2025", PeriodLabel: "zero-example"}}},
		{Key: "episodes", Memory: &KnowledgeMemoryQuery{Text: "episode"}, Limit: 1},
	}}
	readCtx, readMetrics := WithStorageMetrics(ctx)
	r, err := s.QueryKnowledge(readCtx, "owner", request)
	if err != nil {
		t.Fatal(err)
	}
	if m := readMetrics.Snapshot(); m.Calls != 1 || m.Writes != 0 {
		t.Fatal("grouped read split snapshots", m)
	}
	if len(r.Results[0].Facts) != 1 || r.Results[0].Facts[0].Assertion.Value != false || len(r.Results[1].Facts) != 1 || len(r.Results[2].Facts) != 0 {
		t.Fatal("false/zero/date semantics", JSON(r))
	}
	page := r.Results[3]
	if page.Complete || page.NextCursor == "" || len(page.Memories) != 1 {
		t.Fatal("narrative pagination lost", JSON(page))
	}
	request.Queries = []KnowledgeQuery{request.Queries[3]}
	request.Queries[0].Cursor = page.NextCursor
	next, e := s.QueryKnowledge(ctx, "owner", request)
	if e != nil || !next.Results[0].Complete || len(next.Results[0].Memories) != 1 || next.Results[0].Memories[0].ID == page.Memories[0].ID {
		t.Fatal("narrative continuation", e, JSON(next))
	}
	// The same filter cursor cannot disclose another owner's data.
	other, e := s.QueryKnowledge(ctx, "other", request)
	if e != nil || other.Results[0].Error != "INVALID_CURSOR" {
		t.Fatal("cross-owner cursor", e, JSON(other))
	}
	// Do not use ABS on minimum int64: SQLite would overflow before the range
	// guard can return the intentional, actionable application error.
	_, e = s.DomainRecord(ctx, "owner", DomainRecord{RequestKey: UUID(), Source: adminSource, Assertions: []DomainNewAssertion{{AssertionContent: AssertionContent{Kind: "attribute", Type: "SECONDS", SubjectID: me, Value: json.Number("-9223372036854775808")}}}})
	if e != nil {
		t.Fatal(e)
	}
	unsafe, e := s.QueryKnowledge(ctx, "owner", KnowledgeRequest{Queries: []KnowledgeQuery{{Key: "unsafe", Match: []KnowledgeMatch{{Types: []string{"SECONDS"}}}, OrderBy: "value"}}})
	if e != nil || unsafe.Results[0].Error != "INVALID_VALUE" {
		t.Fatal("range guard overflowed", e, JSON(unsafe))
	}
}
