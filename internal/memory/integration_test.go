package memory

import (
	"context"
	"sync"
	"testing"
	"time"
)

func integration(t *testing.T) (*SQLite, context.Context) {
	t.Helper()
	s, e := OpenSQLite(t.TempDir() + "/memory.sqlite")
	if e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 180*time.Second)
	t.Cleanup(func() {
		cancel()
		closeCtx, end := context.WithTimeout(context.Background(), 3*time.Second)
		defer end()
		_ = s.Close(closeCtx)
	})
	if e = s.Migrate(ctx); e != nil {
		t.Fatal(e)
	}
	return s, ctx
}
func TestStorageAtomicReplayCorrectionAndPurge(t *testing.T) {
	s, ctx := integration(t)
	owner := "test-" + UUID()
	w := Write{RequestKey: UUID(), Text: "Restaurant with Camille", OccurredAt: "2026-10-08", Source: Source{OriginalText: "Restaurant with Camille"}, Entities: []Entity{{Kind: "person", Name: "Camille", Role: "participant"}, {Kind: "place", Name: "Restaurant", Role: "place"}}}
	results := make(chan Record, 8)
	errs := make(chan error, 8)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			r, e := s.Remember(ctx, owner, "event", w)
			if e != nil {
				errs <- e
			} else {
				results <- r
			}
		}()
	}
	wg.Wait()
	close(results)
	close(errs)
	for e := range errs {
		t.Fatal(e)
	}
	var original Record
	for r := range results {
		if original.ID == "" {
			original = r
		}
		if r.ID != original.ID {
			t.Fatal("concurrent replay created duplicates")
		}
	}
	page, e := s.Search(ctx, owner, Query{Text: "Camille"}, false)
	if e != nil || len(page.Items) != 1 {
		t.Fatalf("search: %v %#v", e, page)
	}
	w.Text = "Different text"
	if _, e = s.Remember(ctx, owner, "event", w); Code(e) != "IDEMPOTENCY_CONFLICT" {
		t.Fatalf("key reuse: %v", e)
	}
	w.Text = original.Text
	if _, e = s.Get(ctx, "other", original.ID); Code(e) != "NOT_FOUND" {
		t.Fatalf("cross-owner read: %v", e)
	}
	w2 := w
	w2.Entities = append([]Entity{}, w.Entities...)
	w2.RequestKey = UUID()
	w2.Entities[0].ID = original.Entities[0].ID
	w2.Entities[1].ID = original.Entities[1].ID
	second, e := s.Remember(ctx, owner, "event", w2)
	if e != nil {
		t.Fatal(e)
	}
	date := "2026-10-07"
	entities := []Entity{{ID: original.Entities[0].ID, Kind: "person", Name: "Camille", Role: "participant"}, {Kind: "place", Name: "Corrected place", Role: "place"}}
	revision := Revision{OccurredAt: &date, Entities: &entities, RequestKey: UUID(), ID: original.ID, ExpectedVersion: 1, Text: "Corrected restaurant", Source: Source{OriginalText: "Correction of restaurant"}}
	updated, e := s.Revise(ctx, owner, revision)
	if e != nil || updated.Version != 2 {
		t.Fatalf("revision: %v %#v", e, updated)
	}
	if replay, e := s.Revise(ctx, owner, revision); e != nil || replay.Version != 2 {
		t.Fatalf("revision replay: %v", e)
	}
	revision.RequestKey = UUID()
	if _, e = s.Revise(ctx, owner, revision); Code(e) != "VERSION_CONFLICT" {
		t.Fatalf("stale version accepted: %v", e)
	}
	detail, e := s.Get(ctx, owner, original.ID)
	if e != nil || len(detail.History) != 0 || detail.Memory.OccurredAt != date || detail.Memory.Entities[1].Name != "Corrected place" {
		t.Fatalf("history: %v %#v", e, detail)
	}
	found, e := s.Entities(ctx, owner, EntityQuery{Name: "cami", Kind: "person"})
	if e != nil || len(found.Items) != 1 || found.Items[0].ID != original.Entities[0].ID {
		t.Fatalf("entity lookup: %v %#v", e, found)
	}
	del := Delete{RequestKey: UUID(), ID: original.ID, ExpectedVersion: 2}
	if _, e = s.Delete(ctx, owner, del); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Delete(ctx, owner, del); e != nil {
		t.Fatalf("purge replay: %v", e)
	}
	if _, e = s.Remember(ctx, owner, "event", w); Code(e) != "MEMORY_PURGED" {
		t.Fatalf("purged write resurrected: %v", e)
	}
	if _, e = s.Get(ctx, owner, original.ID); Code(e) != "NOT_FOUND" {
		t.Fatal("purge retained memory")
	}
	if _, e = s.Entity(ctx, owner, second.Entities[0].ID, 20, ""); e != nil {
		t.Fatalf("purge removed shared entity: %v", e)
	}
	// domain-v1 purges never cascade: the now unreferenced identity remains.
	if _, e = s.Delete(ctx, owner, Delete{UUID(), second.ID, 1}); e != nil {
		t.Fatal(e)
	}
	if _, e = s.Entity(ctx, owner, second.Entities[0].ID, 20, ""); e != nil {
		t.Fatalf("purge cascaded to an identity: %v", e)
	}
}
func TestStorageConcurrentVersionsAndHomonyms(t *testing.T) {
	s, ctx := integration(t)
	owner := "test-" + UUID()
	write := func(name string) Record {
		r, e := s.Remember(ctx, owner, "fact", Write{RequestKey: UUID(), Text: "Personal fact", Source: Source{OriginalText: "Personal fact"}, Entities: []Entity{{Kind: "person", Name: name, Role: "subject"}}})
		if e != nil {
			t.Fatal(e)
		}
		return r
	}
	a, b := write("Same name"), write("Same name")
	if a.Entities[0].ID == b.Entities[0].ID {
		t.Fatal("homonyms merged")
	}
	page, e := s.Entities(ctx, owner, EntityQuery{Name: "same"})
	if e != nil || len(page.Items) != 2 {
		t.Fatalf("homonym lookup: %v %#v", e, page)
	}
	errs := make(chan error, 2)
	var wg sync.WaitGroup
	for _, text := range []string{"Correction A", "Correction B"} {
		wg.Add(1)
		go func(text string) {
			defer wg.Done()
			_, e := s.Revise(ctx, owner, Revision{RequestKey: UUID(), ID: a.ID, ExpectedVersion: 1, Text: text, Source: Source{OriginalText: text}})
			errs <- e
		}(text)
	}
	wg.Wait()
	close(errs)
	winners, conflicts := 0, 0
	for e := range errs {
		if e == nil {
			winners++
		} else if Code(e) == "VERSION_CONFLICT" {
			conflicts++
		} else {
			t.Fatal(e)
		}
	}
	if winners != 1 || conflicts != 1 {
		t.Fatal("concurrent edits did not serialize")
	}
	for _, r := range []Record{a, b} {
		d, e := s.Get(ctx, owner, r.ID)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = s.Delete(ctx, owner, Delete{UUID(), r.ID, d.Memory.Version}); e != nil {
			t.Fatal(e)
		}
	}
}
func TestStoragePaginationScopingAndFailedWriteRollback(t *testing.T) {
	s, ctx := integration(t)
	owner := "test-" + UUID()
	ids := []string{}
	for i := 0; i < 3; i++ {
		r, e := s.Remember(ctx, owner, "event", Write{RequestKey: UUID(), Text: "Pagination test", OccurredAt: "2026-10", Source: Source{OriginalText: "In October"}})
		if e != nil {
			t.Fatal(e)
		}
		ids = append(ids, r.ID)
	}
	q := Query{Limit: 1}
	seen := map[string]bool{}
	for i := 0; i < 3; i++ {
		p, e := s.Search(ctx, owner, q, false)
		if e != nil || len(p.Items) != 1 {
			t.Fatalf("page: %v %#v", e, p)
		}
		if seen[p.Items[0].ID] {
			t.Fatal("duplicate pagination record")
		}
		seen[p.Items[0].ID] = true
		if i == 0 {
			if _, e = s.Search(ctx, "other", Query{Limit: 1, Cursor: p.NextCursor}, false); Code(e) != "INVALID_CURSOR" {
				t.Fatal("cross-owner cursor accepted")
			}
		}
		q.Cursor = p.NextCursor
	}
	if q.Cursor != "" {
		t.Fatal("final page should have no cursor")
	}
	invalid := Write{RequestKey: UUID(), Text: "Rollback", OccurredAt: "2026-10-08", Source: Source{OriginalText: "Rollback"}, Entities: []Entity{{Kind: "person", Name: "New", Role: "participant"}, {ID: UUID(), Kind: "person", Name: "Missing", Role: "participant"}}}
	if _, e := s.Remember(ctx, owner, "event", invalid); Code(e) != "NOT_FOUND" {
		t.Fatal(e)
	}
	p, e := s.Search(ctx, owner, Query{}, false)
	if e != nil || len(p.Items) != 3 {
		t.Fatal("partial failed write committed")
	}
	for _, id := range ids {
		if _, e := s.Delete(ctx, owner, Delete{UUID(), id, 1}); e != nil {
			t.Fatal(e)
		}
	}
}
