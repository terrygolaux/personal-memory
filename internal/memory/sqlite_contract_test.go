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

func domainSeed(t *testing.T) (*SQLite, DomainRecord, DomainReceipt) {
	t.Helper()
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "domain.sqlite"))
	w := DomainRecord{RequestKey: UUID(), Source: Source{OriginalText: "PRIVATE_DOMAIN_PROOF: fictional subscription price 30, enabled, narrative."},
		Entities:    []DomainBinding{{Ref: "person", Create: &DomainNewEntity{Name: "Élodie Démo", Kind: "person", Aliases: []string{"Lodie"}}}, {Ref: "sub", Create: &DomainNewEntity{Name: "Abonnement Démo", Kind: "subscription"}}, {Ref: "place", Create: &DomainNewEntity{Name: "Paris Démo", Kind: "place"}}},
		Definitions: []GraphType{{Category: "attribute", Name: "PRICE", Description: "Coût mensuel", SubjectKinds: []string{"subscription"}, ValueType: "number"}, {Category: "attribute", Name: "ENABLED", Description: "Activé", SubjectKinds: []string{"subscription"}, ValueType: "boolean"}, {Category: "entity", Name: "subscription", Description: "Abonnement fictif"}, {Category: "relation", Name: "HOLDS", Description: "Détient", SubjectKinds: []string{"person"}, ObjectKinds: []string{"subscription"}}},
		Memories:    []DomainNewMemory{{Ref: "story", Kind: "fact", MemoryContent: MemoryContent{Text: "Élodie apprécie le service démo.", Entities: []EntityReference{{ID: "$sub"}, {ID: "$person"}}}}},
		Assertions:  []DomainNewAssertion{{Ref: "price", AssertionContent: AssertionContent{Kind: "attribute", Type: "PRICE", SubjectID: "$sub", Value: json.Number("30"), ContextID: "$place", ValidFrom: "2026-01", PeriodLabel: "saison démo"}}, {Ref: "enabled", AssertionContent: AssertionContent{Kind: "attribute", Type: "ENABLED", SubjectID: "$sub", Value: true}}, {Ref: "holds", AssertionContent: AssertionContent{Kind: "relation", Type: "HOLDS", SubjectID: "$person", ObjectID: "$sub"}}}}
	r, err := s.DomainRecord(context.Background(), "owner", w)
	if err != nil {
		t.Fatal(err)
	}
	return s, w, r
}
func domainID(t *testing.T, r DomainReceipt, ref string) string {
	t.Helper()
	for _, o := range r.Objects {
		if o.Ref == ref {
			return o.ID
		}
	}
	t.Fatal("missing ref", ref)
	return ""
}
func rawPatch(s string) map[string]json.RawMessage {
	var p map[string]json.RawMessage
	if err := json.Unmarshal([]byte(s), &p); err != nil {
		panic(err)
	}
	return p
}

func TestDomainAtomicCreationCorrectionReplayAndPurge(t *testing.T) {
	s, w, r := domainSeed(t)
	ctx := context.Background()
	price := domainID(t, r, "price")
	enabled := domainID(t, r, "enabled")
	story := domainID(t, r, "story")
	if len(r.Objects) != 11 {
		t.Fatal("unexpected creation receipt", JSON(r))
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Go(func() {
			again, err := s.DomainRecord(ctx, "owner", w)
			if err != nil || JSON(again) != JSON(r) {
				t.Error("concurrent retry", err, JSON(again))
			}
		})
	}
	wg.Wait()
	changed := w
	changed.Source.OriginalText = "Different fictional evidence using an old key"
	_, err := s.DomainRecord(ctx, "owner", changed)
	requireCode(t, err, "IDEMPOTENCY_CONFLICT")
	correction := DomainCorrection{RequestKey: UUID(), ChangeSource: Source{OriginalText: "Correction: zero price, no start/context, disabled."}, Changes: []DomainPatch{{Category: "assertion", ID: price, ExpectedVersion: 1, Patch: rawPatch(`{"value":0,"valid_from":null,"context_id":null}`)}, {Category: "assertion", ID: enabled, ExpectedVersion: 1, Patch: rawPatch(`{"value":false}`)}}}
	updated, err := s.DomainCorrect(ctx, "owner", correction)
	if err != nil {
		t.Fatal(err)
	}
	again, err := s.DomainCorrect(ctx, "owner", correction)
	if err != nil || JSON(again) != JSON(updated) {
		t.Fatal("patch retry", err)
	}
	d, err := s.GetAssertion(ctx, "owner", price)
	if err != nil || fmt.Sprint(d.Assertion.Value) != "0" || d.Assertion.ValidFrom != "" || d.Assertion.ContextID != "" || d.Assertion.PeriodLabel != "saison démo" || d.Assertion.Source != w.Source || d.Assertion.ChangeSource == nil || d.Assertion.ChangeSource.OriginalText != correction.ChangeSource.OriginalText || len(d.History) != 0 {
		t.Fatal("patch lost fields/proof/history", err, JSON(d))
	}
	b, err := s.GetAssertion(ctx, "owner", enabled)
	if err != nil || b.Assertion.Value != false {
		t.Fatal("false lost", err, JSON(b))
	}
	before := JSON(d)
	bad := DomainCorrection{RequestKey: UUID(), ChangeSource: Source{OriginalText: "Fictional correction"}, Changes: []DomainPatch{{Category: "assertion", ID: price, ExpectedVersion: 2, Patch: rawPatch(`{"value":5}`)}, {Category: "assertion", ID: enabled, ExpectedVersion: 1, Patch: rawPatch(`{"value":true}`)}}}
	_, err = s.DomainCorrect(ctx, "owner", bad)
	requireCode(t, err, "VERSION_CONFLICT")
	d, _ = s.GetAssertion(ctx, "owner", price)
	if JSON(d) != before {
		t.Fatal("partial correction committed")
	}
	for _, patch := range []string{`{"source":{}}`, `{"type":"OTHER"}`, `{"status":"retracted"}`, `{"value":null}`, `{"value":{}}`, `{}`} {
		_, err = s.DomainCorrect(ctx, "owner", DomainCorrection{RequestKey: UUID(), ChangeSource: w.Source, Changes: []DomainPatch{{Category: "assertion", ID: price, ExpectedVersion: 2, Patch: rawPatch(patch)}}})
		if err == nil {
			t.Fatal("invalid patch accepted", patch)
		}
	}
	_, err = s.DomainCorrect(ctx, "other", correction)
	requireCode(t, err, "NOT_FOUND")
	del := DomainDelete{RequestKey: UUID(), Objects: []DomainDeleteTarget{{Category: "memory", ID: story, ExpectedVersion: 1}, {Category: "assertion", ID: price, ExpectedVersion: 2}}}
	badDelete := DomainDelete{RequestKey: UUID(), Objects: []DomainDeleteTarget{{Category: "memory", ID: story, ExpectedVersion: 1}, {Category: "assertion", ID: price, ExpectedVersion: 1}}}
	_, err = s.DomainDelete(ctx, "owner", badDelete)
	requireCode(t, err, "VERSION_CONFLICT")
	if _, err = s.Get(ctx, "owner", story); err != nil {
		t.Fatal("failed purge partially committed", err)
	}
	deleted, err := s.DomainDelete(ctx, "owner", del)
	if err != nil || !deleted.Deleted {
		t.Fatal(err)
	}
	again, err = s.DomainDelete(ctx, "owner", del)
	if err != nil || JSON(again) != JSON(deleted) {
		t.Fatal("deletion retry", err)
	}
	_, err = s.DomainRecord(ctx, "owner", w)
	requireCode(t, err, "MEMORY_PURGED")
	_, err = s.DomainCorrect(ctx, "owner", correction)
	requireCode(t, err, "MEMORY_PURGED")
	_, err = s.Get(ctx, "owner", story)
	requireCode(t, err, "NOT_FOUND")
	_, err = s.GetAssertion(ctx, "owner", price)
	requireCode(t, err, "NOT_FOUND")
	entity, err := s.DomainRead(ctx, "owner", DomainRead{Objects: []DomainRef{{Category: "entity", ID: domainID(t, r, "sub")}}})
	if err != nil || len(entity.Items) != 1 {
		t.Fatal("implicit identity cascade", err)
	}
}

func TestDomainSearchCoverageAliasesFiltersAndPagination(t *testing.T) {
	s, _, seed := domainSeed(t)
	ctx := context.Background()
	q := DomainSearch{Entity: &DomainSelector{Name: "Abonnement Démo"}, Limit: 1}
	seen := map[string]bool{}
	for n := 0; n < 10; n++ {
		p, err := s.DomainSearch(ctx, "owner", q)
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range p.Items {
			if seen[v.ID] {
				t.Fatal("duplicate page item")
			}
			seen[v.ID] = true
			if len(v.Omitted) > 0 || len(v.Entities) == 0 {
				t.Fatal("small item lost proof/labels", JSON(v))
			}
		}
		if p.Complete {
			break
		}
		q.Cursor = p.NextCursor
		if n == 9 {
			t.Fatal("pagination loop")
		}
	}
	if len(seen) != 4 || !seen[domainID(t, seed, "story")] {
		t.Fatal("mixed corpus missed evidence", seen)
	}
	for _, text := range []string{"cout mensuel", "COUT", "saison demo", "paris demo"} {
		p, err := s.DomainSearch(ctx, "owner", DomainSearch{Text: text})
		if err != nil || len(p.Items) != 1 || p.Items[0].ID != domainID(t, seed, "price") {
			t.Fatal("literal accent search", text, err, JSON(p))
		}
	}
	p, err := s.DomainSearch(ctx, "owner", DomainSearch{Text: "PRIVATE_DOMAIN_PROOF"})
	if err != nil || len(p.Items) != 0 {
		t.Fatal("source implicitly searched", err)
	}
	for _, text := range []string{"mensu", "out"} {
		p, err := s.DomainSearch(ctx, "owner", DomainSearch{Text: text})
		if err != nil || len(p.Items) != 0 {
			t.Fatal("partial word treated as complete word", text, err)
		}
	}
	for _, tc := range []struct {
		at    string
		count int
	}{{"2025-12", 0}, {"2026-01", 1}} {
		p, err := s.DomainSearch(ctx, "owner", DomainSearch{Corpus: "assertions", Type: "PRICE", At: tc.at})
		if err != nil || len(p.Items) != tc.count {
			t.Fatal("exclusive temporal bound", tc.at, err, JSON(p))
		}
	}
	p, err = s.DomainSearch(ctx, "other", DomainSearch{})
	if err != nil || len(p.Items) != 0 {
		t.Fatal("owner isolation", err)
	}
	for _, q := range []DomainSearch{{Type: "PRICE"}, {Corpus: "assertions", From: "2026"}, {Corpus: "memories", At: "2026"}, {Corpus: "assertions", Role: "object"}, {Corpus: "assertions", Type: "UNKNOWN"}, {Text: "***"}, {Corpus: "memories", From: "2027", To: "2026"}} {
		if _, err = s.DomainSearch(ctx, "owner", q); err == nil {
			t.Fatal("ignored invalid filter", JSON(q))
		}
	}
	entities, err := s.DomainEntities(ctx, "owner", DomainEntityQuery{Query: "lodie"})
	if err != nil || len(entities.Items) != 1 {
		t.Fatal("partial name", err, JSON(entities))
	}
	id := domainID(t, seed, "person")
	_, err = s.DomainUpdateEntity(ctx, "owner", DomainEntityUpdate{RequestKey: UUID(), ID: id, ExpectedVersion: 1, GivenNames: testGivenNames("Élodie Exemple"), AddAliases: []string{"Élodie Démo", "Nouvel alias"}, RemoveAliases: []string{"Lodie"}, Source: Source{OriginalText: "Rename fictional identity and aliases"}})
	if err != nil {
		t.Fatal(err)
	}
	p, err = s.DomainSearch(ctx, "owner", DomainSearch{Entity: &DomainSelector{Name: "Élodie Démo"}})
	if err != nil || len(p.Items) != 2 {
		t.Fatal("exact old-name alias", err, JSON(p))
	}
	for _, item := range p.Items {
		for _, label := range item.Entities {
			if label.ID == id && label.Name != "Élodie Exemple" {
				t.Fatal("noncanonical label")
			}
		}
	}
	_, err = s.DomainSearch(ctx, "owner", DomainSearch{Entity: &DomainSelector{Name: "Lodie"}})
	requireCode(t, err, "NOT_FOUND")
	first, err := s.DomainSearch(ctx, "owner", DomainSearch{Limit: 1})
	if err != nil || first.NextCursor == "" {
		t.Fatal(err)
	}
	_, err = s.DomainSearch(ctx, "other", DomainSearch{Limit: 1, Cursor: first.NextCursor})
	requireCode(t, err, "INVALID_CURSOR")
	_, err = s.DomainRecord(ctx, "owner", DomainRecord{RequestKey: UUID(), Source: Source{OriginalText: "New standalone fictional identity"}, Entities: []DomainBinding{{Ref: "new", Create: &DomainNewEntity{Name: "Nouvelle Démo", Kind: "person"}}}})
	if err != nil {
		t.Fatal("standalone identity", err)
	}
	_, err = s.DomainSearch(ctx, "owner", DomainSearch{Limit: 1, Cursor: first.NextCursor})
	requireCode(t, err, "STALE_PLAN")
}

func TestDomainHomonymsCreationRollbackAndDates(t *testing.T) {
	s, _, seed := domainSeed(t)
	ctx := context.Background()
	for i := 0; i < 2; i++ {
		_, err := s.CreateEntity(ctx, "owner", EntityCreate{RequestKey: UUID(), Name: "Homonyme Démo", Kind: "person", Source: Source{OriginalText: "Two separate fictional people"}})
		if err != nil {
			t.Fatal(err)
		}
	}
	_, err := s.DomainSearch(ctx, "owner", DomainSearch{Entity: &DomainSelector{Name: "Homonyme Démo"}})
	requireCode(t, err, "AMBIGUOUS_ENTITY")
	_, err = s.DomainRecord(ctx, "owner", DomainRecord{RequestKey: UUID(), Source: Source{OriginalText: "Fictional evidence"}, Entities: []DomainBinding{{Ref: "p", Name: "Homonyme Démo"}}, Memories: []DomainNewMemory{{Kind: "fact", MemoryContent: MemoryContent{Text: "Should not be saved"}}}})
	requireCode(t, err, "AMBIGUOUS_ENTITY")
	before, _ := s.GraphOverview(ctx, "owner")
	w := DomainRecord{RequestKey: UUID(), Source: Source{OriginalText: "Fictional event without date"}, Entities: []DomainBinding{{Ref: "new", Create: &DomainNewEntity{Name: "Rollback Démo", Kind: "person"}}}, Memories: []DomainNewMemory{{Kind: "event", MemoryContent: MemoryContent{Text: "Event with unknown date", Entities: []EntityReference{{ID: "$new"}}}}}}
	_, err = s.DomainRecord(ctx, "owner", w)
	requireCode(t, err, "INVALID_DATE")
	after, _ := s.GraphOverview(ctx, "owner")
	if JSON(before) != JSON(after) {
		t.Fatal("failed event partially committed")
	}
	w.Memories[0].OccurredAt = "2026-10"
	saved, err := s.DomainRecord(ctx, "owner", w)
	if err != nil {
		t.Fatal(err)
	}
	id := ""
	for _, o := range saved.Objects {
		if o.Category == "memory" {
			id = o.ID
		}
	}
	_, err = s.DomainCorrect(ctx, "owner", DomainCorrection{RequestKey: UUID(), ChangeSource: w.Source, Changes: []DomainPatch{{Category: "memory", ID: id, ExpectedVersion: 1, Patch: rawPatch(`{"occurred_at":null}`)}}})
	requireCode(t, err, "INVALID_DATE")
	bad := DomainRecord{RequestKey: UUID(), Source: w.Source, Entities: []DomainBinding{{Ref: "sub", ID: domainID(t, seed, "sub")}}, Assertions: []DomainNewAssertion{{AssertionContent: AssertionContent{Kind: "attribute", Type: "PRICE", SubjectID: "$missing", Value: 3}}}}
	_, err = s.DomainRecord(ctx, "owner", bad)
	requireCode(t, err, "INVALID_REFERENCE")
	// A same-name explicit creation never silently attaches to an existing identity.
	_, err = s.DomainRecord(ctx, "owner", DomainRecord{RequestKey: UUID(), Source: w.Source, Entities: []DomainBinding{{Ref: "x", Create: &DomainNewEntity{Name: "Abonnement Démo", Kind: "subscription"}}}})
	requireCode(t, err, "ENTITY_CONFLICT")
}

func TestDomainHomonymBindingsInSameBatch(t *testing.T) {
	ctx := context.Background()
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "homonyms.sqlite"))
	parent := DomainNewEntity{Kind: "person", Name: "Camille Démo"}
	child := parent
	write := DomainRecord{RequestKey: UUID(), Source: adminSource, Entities: []DomainBinding{
		{Ref: "child", Create: &child},
		{Ref: "parent", Create: &parent},
	}}
	_, err := s.DomainRecord(ctx, "owner", write)
	requireCode(t, err, "ENTITY_CONFLICT")
	child.AllowHomonym = true
	receipt, err := s.DomainRecord(ctx, "owner", write)
	if err != nil || len(receipt.Objects) != 2 || receipt.Objects[0].ID == receipt.Objects[1].ID {
		t.Fatal("expected two new identities with the same name", err, receipt)
	}
	write.RequestKey = UUID()
	write.Entities = []DomainBinding{{Ref: "place", Create: &DomainNewEntity{Kind: "place", Name: "A place", AllowHomonym: true}}}
	_, err = s.DomainRecord(ctx, "owner", write)
	requireCode(t, err, "INVALID_INPUT")
}

func TestDomainLargeObjectsHistoryAndExactNumbers(t *testing.T) {
	s, _, seed := domainSeed(t)
	ctx := context.Background()
	// Valid bounded strings can expand past 48 KB after JSON escaping. Create
	// through the real legacy service, without bypassing storage validation.
	large, err := s.Remember(ctx, "owner", "fact", Write{RequestKey: UUID(), Text: "Volume é " + strings.Repeat(">", 4086), Source: Source{OriginalText: strings.Repeat("<", 4096)}})
	if err != nil {
		t.Fatal(err)
	}
	id := large.ID
	r := Detail{Memory: large}
	if len(JSON(large)) <= 48000 {
		t.Fatal("fixture does not exercise legacy read ceiling")
	}
	p, err := s.DomainSearch(ctx, "owner", DomainSearch{Corpus: "memories", Text: "Volume"})
	if err != nil || len(p.Items) != 1 || len(p.Items[0].Omitted) == 0 {
		t.Fatal("oversized search omission", err, JSON(p))
	}
	q := DomainRead{Objects: []DomainRef{{Category: "memory", ID: id}}, View: "full", Limit: 2}
	fragmentPage, err := s.DomainRead(ctx, "owner", q)
	if err != nil || fragmentPage.NextCursor == "" {
		t.Fatal("missing fragment continuation", err)
	}
	foreign := q
	foreign.Cursor = fragmentPage.NextCursor
	_, err = s.DomainRead(ctx, "other", foreign)
	requireCode(t, err, "INVALID_CURSOR")
	var assembled strings.Builder
	lastOffset := 0
	for n := 0; n < 200; n++ {
		page, err := s.DomainRead(ctx, "owner", q)
		if err != nil {
			t.Fatal(err)
		}
		if len(JSON(page)) > 48000 {
			t.Fatal("read budget exceeded")
		}
		for _, item := range page.Items {
			if item.Fragment == nil || item.Fragment.Offset != lastOffset || item.Version != 1 {
				t.Fatal("fragment order/version", JSON(item))
			}
			assembled.WriteString(item.Fragment.Text)
			lastOffset += len(item.Fragment.Text)
		}
		if page.Complete {
			break
		}
		q.Cursor = page.NextCursor
		if n == 199 {
			t.Fatal("fragment loop")
		}
	}
	var restored Record
	if err = json.Unmarshal([]byte(assembled.String()), &restored); err != nil || JSON(restored) != JSON(r.Memory) {
		t.Fatal("fragment roundtrip lost exact content", err)
	}
	// The oversized original evidence does not need to be resubmitted in a patch.
	correction := DomainCorrection{RequestKey: UUID(), ChangeSource: Source{OriginalText: "Fictional corrected narrative"}, Changes: []DomainPatch{{Category: "memory", ID: id, ExpectedVersion: 1, Patch: rawPatch(`{"text":"Récit corrigé"}`)}}}
	if _, err = s.DomainCorrect(ctx, "owner", correction); err != nil {
		t.Fatal("hydrated large patch", err)
	}
	stale := DomainRead{Objects: []DomainRef{{Category: "memory", ID: id}}, View: "full", Limit: 2, Cursor: fragmentPage.NextCursor}
	_, err = s.DomainRead(ctx, "owner", stale)
	requireCode(t, err, "STALE_PLAN")
	if _, err = s.writer.ExecContext(ctx, "INSERT INTO revisions VALUES(?,?,?,?); UPDATE graph_audit SET source=? WHERE owner=? AND target_id=? AND version=2", "owner", id, 1, JSON(r.Memory), JSON(correction.ChangeSource), "owner", id); err != nil {
		t.Fatal(err)
	}
	q = DomainRead{Objects: []DomainRef{{Category: "memory", ID: id}}, View: "history", Limit: 3}
	assembled.Reset()
	lastOffset = 0
	for n := 0; n < 200; n++ {
		page, err := s.DomainRead(ctx, "owner", q)
		if err != nil {
			t.Fatal(err)
		}
		for _, item := range page.Items {
			if item.Version != 1 || item.Fragment == nil || item.Fragment.Offset != lastOffset {
				t.Fatal("historical fragments", JSON(item))
			}
			assembled.WriteString(item.Fragment.Text)
			lastOffset += len(item.Fragment.Text)
		}
		if page.Complete {
			break
		}
		q.Cursor = page.NextCursor
		if n == 199 {
			t.Fatal("history loop")
		}
	}
	var history struct {
		Payload          Record  `json:"payload"`
		CorrectionSource *Source `json:"correction_source"`
		ChangedAt        string  `json:"changed_at"`
	}
	if err = json.Unmarshal([]byte(assembled.String()), &history); err != nil || history.Payload.Text != r.Memory.Text || history.Payload.Source != r.Memory.Source || history.CorrectionSource == nil || *history.CorrectionSource != correction.ChangeSource || history.ChangedAt == "" {
		t.Fatal("historical proof lost", err)
	}
	price := domainID(t, seed, "price")
	_, err = s.DomainCorrect(ctx, "owner", DomainCorrection{RequestKey: UUID(), ChangeSource: correction.ChangeSource, Changes: []DomainPatch{{Category: "assertion", ID: price, ExpectedVersion: 1, Patch: rawPatch(`{"value":9007199254740993}`)}}})
	if err != nil {
		t.Fatal(err)
	}
	p, err = s.DomainSearch(ctx, "owner", DomainSearch{Corpus: "assertions", Type: "PRICE"})
	if err != nil || !strings.Contains(JSON(p), "9007199254740993") {
		t.Fatal("opaque number rounded", err, JSON(p))
	}
}

func TestDomainHistoryRecoversLegacyAuditProvenance(t *testing.T) {
	s, _, seed := domainSeed(t)
	ctx := context.Background()
	id := domainID(t, seed, "story")
	source := Source{OriginalText: "Fictional correction retained only in legacy audit"}
	_, err := s.DomainCorrect(ctx, "owner", DomainCorrection{RequestKey: UUID(), ChangeSource: source, Changes: []DomainPatch{{Category: "memory", ID: id, ExpectedVersion: 1, Patch: rawPatch(`{"text":"Corrected narrative"}`)}}})
	if err != nil {
		t.Fatal(err)
	}
	// Reproduce a legacy snapshot with provenance available only in the audit.
	seedMemoryHistory(t, s, "owner", mustGetMemory(t, s, "owner", id), 1)
	if _, err = s.writer.ExecContext(ctx, "UPDATE memories SET payload=json_remove(payload,'$.change_source') WHERE owner=? AND id=?; UPDATE graph_audit SET source=?,version=3 WHERE owner=? AND target_id=?", "owner", id, JSON(source), "owner", id); err != nil {
		t.Fatal(err)
	}
	p, err := s.DomainRead(ctx, "owner", DomainRead{Objects: []DomainRef{{Category: "memory", ID: id}}, View: "history"})
	if err != nil || len(p.Items) != 1 {
		t.Fatal(err, JSON(p))
	}
	var entry HistoryEntry
	if err = decodeGraphJSON([]byte(JSON(p.Items[0].Data)), &entry); err != nil || entry.CorrectionSource == nil || *entry.CorrectionSource != source || entry.ChangedAt == "" {
		t.Fatal("legacy audit evidence missing", err, JSON(p))
	}
}

func TestDomainSearchContinuesPastScanBudget(t *testing.T) {
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "scan.sqlite"))
	ctx := context.Background()
	needle, err := s.DomainRecord(ctx, "owner", DomainRecord{RequestKey: UUID(), Source: Source{OriginalText: "Fictional scan target"}, Memories: []DomainNewMemory{{Ref: "needle", Kind: "fact", MemoryContent: MemoryContent{Text: "needle"}}}})
	if err != nil {
		t.Fatal(err)
	}
	for batch := 0; batch < 10; batch++ {
		w := DomainRecord{RequestKey: UUID(), Source: Source{OriginalText: "Fictional scan fillers"}}
		for i := 0; i < 50; i++ {
			w.Memories = append(w.Memories, DomainNewMemory{Kind: "fact", MemoryContent: MemoryContent{Text: "filler"}})
		}
		if _, err = s.DomainRecord(ctx, "owner", w); err != nil {
			t.Fatal(err)
		}
	}
	q := DomainSearch{Corpus: "memories", Text: "needle"}
	page, err := s.DomainSearch(ctx, "owner", q)
	if err != nil || len(page.Items) != 0 || page.Complete || page.NextCursor == "" {
		t.Fatal("scan budget claimed absence", err, JSON(page))
	}
	q.Cursor = page.NextCursor
	page, err = s.DomainSearch(ctx, "owner", q)
	if err != nil || len(page.Items) != 1 || !page.Complete || page.Items[0].ID != domainID(t, needle, "needle") {
		t.Fatal("scan cursor skipped match", err, JSON(page))
	}
}

func TestDomainEntityDeletionIsAtomicAndPreservesReferencedIdentities(t *testing.T) {
	s, _, seed := domainSeed(t)
	ctx := context.Background()
	standalone := DomainRecord{RequestKey: UUID(), Source: Source{OriginalText: "Standalone fictional identity"}, Entities: []DomainBinding{{Ref: "spare", Create: &DomainNewEntity{Name: "Spare Fiction", Kind: "person"}}}}
	created, err := s.DomainRecord(ctx, "owner", standalone)
	if err != nil {
		t.Fatal(err)
	}
	id := domainID(t, created, "spare")
	person := domainID(t, seed, "person")
	// The first deletion must roll back when the second has live dependencies.
	batch := DomainDelete{RequestKey: UUID(), Objects: []DomainDeleteTarget{{Category: "entity", ID: id, ExpectedVersion: 1}, {Category: "entity", ID: person, ExpectedVersion: 1}}}
	_, err = s.DomainDelete(ctx, "owner", batch)
	requireCode(t, err, "ENTITY_REFERENCED")
	if _, err = s.DomainRead(ctx, "owner", DomainRead{Objects: []DomainRef{{Category: "entity", ID: id}}}); err != nil {
		t.Fatal("partial identity deletion", err)
	}
	// A link removed by structural maintenance remains a historical dependency.
	story := domainID(t, seed, "story")
	adminApply(t, s, "owner", GraphChange{Action: "retarget_memory", ID: story, ExpectedVersion: 1, EntityID: person})
	holds := domainID(t, seed, "holds")
	_, err = s.DomainDelete(ctx, "owner", DomainDelete{RequestKey: UUID(), Objects: []DomainDeleteTarget{{Category: "assertion", ID: holds, ExpectedVersion: 1}}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.DomainDelete(ctx, "owner", DomainDelete{RequestKey: UUID(), Objects: []DomainDeleteTarget{{Category: "entity", ID: person, ExpectedVersion: 1}}})
	requireCode(t, err, "ENTITY_REFERENCED")
	// Renaming creates identity history, which may be purged with that identity.
	_, err = s.DomainUpdateEntity(ctx, "owner", DomainEntityUpdate{RequestKey: UUID(), ID: id, ExpectedVersion: 1, GivenNames: testGivenNames("Renamed Spare"), Source: standalone.Source})
	if err != nil {
		t.Fatal(err)
	}
	deletion := DomainDelete{RequestKey: UUID(), Objects: []DomainDeleteTarget{{Category: "entity", ID: id, ExpectedVersion: 2}}}
	_, err = s.DomainDelete(ctx, "other", deletion)
	requireCode(t, err, "NOT_FOUND")
	stale := deletion
	stale.Objects = []DomainDeleteTarget{{Category: "entity", ID: id, ExpectedVersion: 1}}
	_, err = s.DomainDelete(ctx, "owner", stale)
	requireCode(t, err, "VERSION_CONFLICT")
	result, err := s.DomainDelete(ctx, "owner", deletion)
	if err != nil || !result.Deleted {
		t.Fatal(err, result)
	}
	again, err := s.DomainDelete(ctx, "owner", deletion)
	if err != nil || JSON(again) != JSON(result) {
		t.Fatal("replay", err)
	}
	_, err = s.DomainRead(ctx, "owner", DomainRead{Objects: []DomainRef{{Category: "entity", ID: id}}})
	requireCode(t, err, "NOT_FOUND")
	_, err = s.DomainRecord(ctx, "owner", standalone)
	requireCode(t, err, "MEMORY_PURGED")
	var count int
	if err = s.reader.QueryRowContext(ctx, "SELECT count(*) FROM admin_revisions WHERE owner=? AND category='entity' AND id=?", "owner", id).Scan(&count); err != nil || count != 0 {
		t.Fatal("identity history retained", count, err)
	}
}
