package memory

import (
	"context"
	"path/filepath"
	"slices"
	"testing"
)

func TestMemoryTagsMigrationAndJournal(t *testing.T) {
	ctx := context.Background()
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "tags.sqlite"))
	source := Source{OriginalText: "Souvenir fictif"}
	person := adminEntity(t, s, "owner", "person", "Alex fictif")
	add := func(owner, date string, linked bool, tags ...string) Record {
		t.Helper()
		w := Write{RequestKey: UUID(), Text: "Une promenade fictive", OccurredAt: date, Tags: tags, Source: source}
		if linked {
			w.Entities = []Entity{{ID: person.ID, Name: person.Name, Kind: person.Kind, Role: "participant"}}
		}
		r, err := s.Remember(ctx, owner, "fact", w)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	legacy := add("owner", "2026-11-09", true)
	restoreLegacyFactColumns(t, s, 7)
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	if err := s.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	backups, _ := filepath.Glob(s.path + ".before-graph-admin-*.sqlite")
	if len(backups) != 1 {
		t.Fatal("expected one pre-migration backup", backups)
	}
	backup, err := OpenSQLite(backups[0])
	if err != nil {
		t.Fatal(err)
	}
	defer backup.Close(ctx)
	version, err := backup.GraphSchemaVersion(ctx)
	if err != nil || version != 7 {
		t.Fatal("expected v7 backup", version, err)
	}
	old, err := s.Get(ctx, "owner", legacy.ID)
	if err != nil || JSON(old.Memory) != JSON(legacy) {
		t.Fatal("migration rewrote an old memory", err)
	}
	record := add("owner", "2026-11-12", true, " Éte\u0301 ", "ÉTÉ", "Humour")
	if !slices.Equal(record.Tags, []string{"Été", "Humour"}) {
		t.Fatal("unexpected normalized tags", record.Tags)
	}
	add("owner", "2026-11-11", true, "Été")
	add("owner", "2026-12-04", true, "Été")
	add("owner", "2026-11-13", false, "Été")
	undated := add("owner", "", true, "Été")
	add("owner", "2026-11-15", true, "Ete")
	add("other", "2026-11-15", false, "Été", "Privé")
	retracted := add("owner", "2026-11-14", true, "Masqué")
	if _, err = s.Delete(ctx, "owner", Delete{RequestKey: UUID(), ID: retracted.ID, ExpectedVersion: 1}); err != nil {
		t.Fatal(err)
	}
	tags, err := s.JournalTags(ctx, "owner", "É")
	if err != nil || !slices.Equal(tags, []string{"Été"}) {
		t.Fatal("incorrect prefix suggestions", tags, err)
	}
	tags, err = s.JournalTags(ctx, "owner", "")
	if err != nil || !slices.Equal(tags, []string{"Ete", "Humour", "Été"}) {
		t.Fatal("suggestions included foreign or deleted tags", tags, err)
	}
	q := JournalQuery{Tag: "éTé", EntityID: person.ID, From: "2026-11", To: "2026-11", CalendarMonth: "2026-11", Limit: 1}
	page, err := s.Journal(ctx, "owner", q)
	if err != nil || page.Total != 2 || len(page.Items) != 1 || page.Items[0].ID != record.ID || page.NextCursor == "" || len(page.Days) != 2 || page.UndatedCount != 0 || page.PersonName != person.Name {
		t.Fatal("incorrect filtered journal", JSON(page), err)
	}
	q.Tag, q.Cursor = "Humour", page.NextCursor
	_, err = s.Journal(ctx, "owner", q)
	requireCode(t, err, "INVALID_CURSOR")
	page, err = s.Journal(ctx, "owner", JournalQuery{Tag: "ÉTÉ", EntityID: person.ID, Period: "undated"})
	if err != nil || page.UndatedCount != 1 || len(page.Items) != 1 || page.Items[0].ID != undated.ID {
		t.Fatal("tagged undated memory missing", JSON(page), err)
	}
	clear := []string{}
	edit := Revision{RequestKey: UUID(), ID: record.ID, ExpectedVersion: 1, Tags: &clear, Source: source}
	for range 2 {
		r, err := s.Revise(ctx, "owner", edit)
		if err != nil || r.Version != 2 || len(r.Tags) != 0 || r.Text != record.Text || r.Source != record.Source {
			t.Fatal("tags-only correction or replay failed", JSON(r), err)
		}
	}
	edit.RequestKey = UUID()
	_, err = s.Revise(ctx, "owner", edit)
	requireCode(t, err, "VERSION_CONFLICT")
	detail, err := s.Get(ctx, "owner", record.ID)
	if err != nil || len(detail.History) != 0 {
		t.Fatal("corrected tags remain in history", JSON(detail), err)
	}
}
