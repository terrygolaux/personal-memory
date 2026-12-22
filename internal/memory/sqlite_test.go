package memory

import (
	"bytes"
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

func sqliteTestStore(t *testing.T, path string) *SQLite {
	t.Helper()
	s, err := OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close(context.Background()) })
	if err = s.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	return s
}
func TestSQLiteRecoveryAndConsistentBackup(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	path := filepath.Join(dir, "live.sqlite")
	s := sqliteTestStore(t, path)
	var mode string
	var synchronous, foreignKeys int
	if err := s.writer.QueryRowContext(ctx, "PRAGMA journal_mode").Scan(&mode); err != nil {
		t.Fatal(err)
	}
	_ = s.writer.QueryRowContext(ctx, "PRAGMA synchronous").Scan(&synchronous)
	_ = s.writer.QueryRowContext(ctx, "PRAGMA foreign_keys").Scan(&foreignKeys)
	if mode != "wal" || synchronous != 2 || foreignKeys != 1 {
		t.Fatalf("durability: %s %d %d", mode, synchronous, foreignKeys)
	}
	w := Write{RequestKey: UUID(), Text: "Souvenir durable à Lyon", OccurredAt: "2026-10", Source: Source{OriginalText: "Souvenir durable à Lyon"}, Entities: []Entity{{Kind: "place", Name: "Lyon", Role: "place"}}}
	r, err := s.Remember(ctx, "owner", "event", w)
	if err != nil {
		t.Fatal(err)
	}
	snapshot := filepath.Join(dir, "snapshot.sqlite")
	if err = s.Backup(ctx, snapshot); err != nil {
		t.Fatal(err)
	}
	if err = s.Backup(ctx, snapshot); err == nil {
		t.Fatal("backup overwrote an existing file")
	}
	if err = s.Backup(ctx, path); err == nil {
		t.Fatal("backup overwrote the live database")
	}
	restored := sqliteTestStore(t, snapshot)
	d, err := restored.Get(ctx, "owner", r.ID)
	if err != nil || d.Memory.Text != w.Text {
		t.Fatalf("restore: %#v %v", d, err)
	}
	p, err := restored.Search(ctx, "owner", Query{Text: "durable", EntityID: r.Entities[0].ID}, false)
	if err != nil || len(p.Items) != 1 {
		t.Fatalf("restored FTS/relations: %#v %v", p, err)
	}
	var integrity string
	if err = restored.reader.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&integrity); err != nil || integrity != "ok" {
		t.Fatalf("integrity: %s %v", integrity, err)
	}
	rows, err := restored.reader.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		t.Fatal(err)
	}
	if rows.Next() {
		t.Fatal("broken references in snapshot")
	}
	if err = rows.Close(); err != nil {
		t.Fatal(err)
	}
	if err = s.Close(ctx); err != nil {
		t.Fatal(err)
	}
	reopened := sqliteTestStore(t, path)
	if _, err = reopened.Get(ctx, "owner", r.ID); err != nil {
		t.Fatal(err)
	}
	if stat, err := os.Stat(path); err != nil || stat.Mode().Perm() != 0600 {
		t.Fatal("database permissions")
	}
}

func TestSQLiteFrenchSearchFiltersAndLiteralInput(t *testing.T) {
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "memory.sqlite"))
	ctx := context.Background()
	write := func(owner, text string, entities []Entity) Record {
		r, err := s.Remember(ctx, owner, "event", Write{RequestKey: UUID(), Text: text, OccurredAt: "2026-10-08", Source: Source{OriginalText: text}, Entities: entities})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	r := write("owner", "Déjeuner à l’école avec Élodie", []Entity{{Kind: "person", Name: "Élodie", Role: "participant"}})
	write("other", "Déjeuner à l’école avec Élodie", nil)
	write("owner", "Déjeuner à l’école avec Élodie", nil)
	for _, text := range []string{"ecole", "Élodie", "l’école", "ecole Elodie"} {
		p, err := s.Search(ctx, "owner", Query{Text: text, EntityID: r.Entities[0].ID, Limit: 1}, false)
		if err != nil || len(p.Items) != 1 || p.Items[0].ID != r.ID {
			t.Fatalf("%q: %#v %v", text, p, err)
		}
	}
	for _, text := range []string{`" OR "`, `text:secret`, `*`, `NEAR(foo bar)`, `"`, "💡"} {
		if _, err := s.Search(ctx, "owner", Query{Text: text}, false); err != nil {
			t.Fatalf("literal query %q: %v", text, err)
		}
	}
	deletion := Delete{RequestKey: UUID(), ID: r.ID, ExpectedVersion: 1}
	if _, err := s.Delete(ctx, "owner", deletion); err != nil {
		t.Fatal(err)
	}
	p, err := s.Search(ctx, "owner", Query{Text: "ecole", EntityID: r.Entities[0].ID}, false)
	if err != nil || len(p.Items) != 0 {
		t.Fatal("deleted memory remains searchable")
	}
	p, err = s.Search(ctx, "owner", Query{From: "2026-11", To: "2026-12"}, true)
	if err != nil || len(p.Items) != 0 {
		t.Fatal("timeline date filters failed")
	}
}

func TestSQLiteIndependentConnectionsSerializeReplay(t *testing.T) {
	path := filepath.Join(t.TempDir(), "memory.sqlite")
	a, b := sqliteTestStore(t, path), sqliteTestStore(t, path)
	ctx := context.Background()
	w := Write{RequestKey: UUID(), Text: "One logical operation", Source: Source{OriginalText: "One logical operation"}}
	ids := make(chan string, 8)
	errs := make(chan error, 8)
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			s := a
			if i%2 == 1 {
				s = b
			}
			r, err := s.Remember(ctx, "owner", "fact", w)
			ids <- r.ID
			errs <- err
		}(i)
	}
	wg.Wait()
	close(ids)
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	first := ""
	for id := range ids {
		if first == "" {
			first = id
		}
		if id != first {
			t.Fatal("replay created multiple records")
		}
	}
	p, err := b.Search(ctx, "owner", Query{}, false)
	if err != nil || len(p.Items) != 1 {
		t.Fatalf("cross-connection persistence %#v %v", p, err)
	}
	if _, err = a.reader.ExecContext(ctx, "DELETE FROM memories"); err == nil {
		t.Fatal("reader pool accepted writes")
	}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	if _, err = a.Remember(canceled, "owner", "fact", Write{RequestKey: UUID(), Text: "Canceled", Source: Source{OriginalText: "Canceled"}}); err == nil {
		t.Fatal("canceled write accepted")
	}
}

func TestSQLitePurgeRemovesActiveContentAndFTS(t *testing.T) {
	dir := t.TempDir()
	s := sqliteTestStore(t, filepath.Join(dir, "memory.sqlite"))
	ctx := context.Background()
	secret := "PURGE_SENTINEL_5d6a13ce" // gitleaks:allow (synthetic memory text)
	w := Write{RequestKey: UUID(), Text: secret, Source: Source{OriginalText: secret}}
	r, err := s.Remember(ctx, "owner", "fact", w)
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.Revise(ctx, "owner", Revision{RequestKey: UUID(), ID: r.ID, ExpectedVersion: 1, Text: secret + " revised", Source: Source{OriginalText: secret + " correction"}}); err != nil {
		t.Fatal(err)
	}
	if _, err = s.Delete(ctx, "owner", Delete{UUID(), r.ID, 2}); err != nil {
		t.Fatal(err)
	}
	p, err := s.Search(ctx, "owner", Query{Text: secret}, false)
	if err != nil || len(p.Items) != 0 {
		t.Fatal("purged FTS entry retained")
	}
	var count int
	if err = s.reader.QueryRowContext(ctx, "SELECT count(*) FROM operations WHERE target_id=? AND (receipt LIKE ? OR hash<>'') AND purged=1", r.ID, "%"+secret+"%").Scan(&count); err != nil || count != 0 {
		t.Fatal("purged operations retained content")
	}
	if _, err = s.Remember(ctx, "owner", "fact", w); Code(err) != "MEMORY_PURGED" {
		t.Fatalf("replay after purge: %v", err)
	}
	if _, err = s.writer.ExecContext(ctx, "INSERT INTO memory_fts(memory_fts,rank) VALUES('integrity-check',1)"); err != nil {
		t.Fatal(err)
	}
	snapshot := filepath.Join(dir, "purged.sqlite")
	if err = s.Backup(ctx, snapshot); err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(snapshot)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(content, []byte(secret)) {
		t.Fatal("snapshot retained purged plaintext")
	}
}

func TestSQLiteRejectsInvalidPathAndNewerSchema(t *testing.T) {
	if _, err := OpenSQLite(":memory:"); err == nil {
		t.Fatal("ephemeral database accepted")
	}
	dir := t.TempDir()
	if _, err := OpenSQLite(dir); err == nil {
		t.Fatal("directory database accepted")
	}
	s := sqliteTestStore(t, filepath.Join(dir, "memory.sqlite"))
	ctx, done := context.WithTimeout(context.Background(), time.Second)
	defer done()
	if _, err := s.writer.ExecContext(ctx, "PRAGMA user_version=99"); err != nil {
		t.Fatal(err)
	}
	if err := s.Migrate(ctx); err == nil {
		t.Fatal("newer schema accepted")
	}
	if err := s.Ping(ctx); err == nil {
		t.Fatal("newer schema reported ready")
	}
	var notFound string
	if err := s.reader.QueryRowContext(ctx, "SELECT id FROM memories WHERE id='missing'").Scan(&notFound); err != sql.ErrNoRows {
		t.Fatal(err)
	}
}

func TestSQLiteEntityPrefixIncludesAllUnicodeSuffixes(t *testing.T) {
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "memory.sqlite"))
	ctx := context.Background()
	names := []string{"Alpha", "Alpha\U0010ffffsuite", "Beta", "%littéral", "_littéral", "\U0010ffffsuffixe", "\ud7ffsuffixe"}
	for _, name := range names {
		if _, err := s.Remember(ctx, "owner", "fact", Write{RequestKey: UUID(), Text: "Fait fictif", Source: Source{OriginalText: "Fait fictif"}, Entities: []Entity{{Name: name, Kind: "person", Role: "subject"}}}); err != nil {
			t.Fatal(err)
		}
	}
	for prefix, want := range map[string]int{"alpha": 2, "%": 1, "_": 1, "\U0010ffff": 1, "\ud7ff": 1} {
		page, err := s.Entities(ctx, "owner", EntityQuery{Name: prefix})
		if err != nil || len(page.Items) != want {
			t.Fatalf("prefix %q: want %d, got %#v / %v", prefix, want, page, err)
		}
	}
}

func TestSQLiteAdditiveIndexPreservesExistingDatabase(t *testing.T) {
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "memory.sqlite")
	s := sqliteTestStore(t, path)
	original, err := s.Remember(ctx, "owner", "event", Write{RequestKey: UUID(), Text: "Souvenir existant", OccurredAt: "2026-10-08", Source: Source{OriginalText: "Souvenir existant"}, Entities: []Entity{{Kind: "place", Name: "Lyon", Role: "place"}}})
	if err != nil {
		t.Fatal(err)
	}
	// Simulate the initial v1 image, which did not create this auxiliary index.
	if _, err = s.writer.ExecContext(ctx, "DROP INDEX memory_metadata"); err != nil {
		t.Fatal(err)
	}
	if err = s.Close(ctx); err != nil {
		t.Fatal(err)
	}
	reopened := sqliteTestStore(t, path)
	detail, err := reopened.Get(ctx, "owner", original.ID)
	if err != nil || JSON(detail.Memory) != JSON(original) {
		t.Fatalf("index migration changed memory: %#v %v", detail, err)
	}
	entity, err := reopened.Entity(ctx, "owner", original.Entities[0].ID, 10, "")
	if err != nil || len(entity.Memories.Items) != 1 || entity.Memories.Items[0].ID != original.ID {
		t.Fatalf("existing entity lookup: %#v %v", entity, err)
	}
	var version int
	if err = reopened.reader.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil || version != 1 {
		t.Fatalf("data format changed: %d %v", version, err)
	}
}
