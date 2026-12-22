package memory

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func TestOrderedGivenNamesSearchHomonymsAndCanonicalLabels(t *testing.T) {
	ctx := context.Background()
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "ordered.sqlite"))
	names := GivenNames{"Anne Marie", "Élodie", "Jean-Paul", "Élodie"}
	e, err := s.CreateEntity(ctx, "owner", EntityCreate{RequestKey: UUID(), Kind: "person", GivenNames: names, FamilyName: "Le Petit", Aliases: []string{"Annie"}, Source: adminSource})
	if err != nil || e.Name != "Anne Marie Le Petit" || !slices.Equal(e.GivenNames, names) {
		t.Fatalf("identity: %+v %v", e, err)
	}
	for _, q := range []string{"Anne Marie Le Petit", "Anne Marie Élodie Jean-Paul Élodie Le Petit", "Élodie", "Jean-Paul Le Petit", "Annie"} {
		page, err := s.DomainEntities(ctx, "owner", DomainEntityQuery{Query: q})
		if err != nil || len(page.Items) != 1 || page.Items[0].ID != e.ID {
			t.Fatalf("domain search %q: %+v %v", q, page, err)
		}
		page2, err := s.Entities(ctx, "owner", EntityQuery{Name: q})
		if err != nil || len(page2.Items) != 1 || page2.Items[0].ID != e.ID {
			t.Fatalf("prefix search %q: %+v %v", q, page2, err)
		}
		profile, err := s.EntityProfile(ctx, "owner", EntityProfileQuery{Name: q})
		if err != nil || profile.Entity.ID != e.ID {
			t.Fatalf("exact resolution %q: %v", q, err)
		}
	}
	page, err := s.DomainEntities(ctx, "owner", DomainEntityQuery{Query: "elodie"})
	if err != nil || len(page.Items) != 1 {
		t.Fatal("accent folding", err)
	}
	if !slices.Equal(e.Aliases, []string{"Annie"}) {
		t.Fatal("derived forms leaked into aliases")
	}
	m, err := s.Remember(ctx, "owner", "fact", Write{RequestKey: UUID(), Text: "Original fictional evidence.", Entities: []Entity{{ID: e.ID, Name: e.Name, Kind: "person", Role: "subject"}}, Source: adminSource})
	if err != nil {
		t.Fatal(err)
	}
	updated := GivenNames{"Jean-Paul", "Anne Marie", "Élodie"}
	e2, err := s.UpdateEntity(ctx, "owner", EntityUpdate{RequestKey: UUID(), ID: e.ID, ExpectedVersion: 1, GivenNames: &updated, Source: adminSource})
	if err != nil || e2.Name != "Jean-Paul Le Petit" {
		t.Fatal(e2, err)
	}
	d, err := s.Get(ctx, "owner", m.ID)
	if err != nil || d.Memory.Entities[0].Name != e2.Name || d.Memory.Version != m.Version || d.Memory.Text != m.Text || d.Memory.Source != m.Source {
		t.Fatal("memory evidence changed", err)
	}
	// A removed secondary name must no longer match this identity.
	if _, err = s.EntityProfile(ctx, "owner", EntityProfileQuery{Name: "Anne Marie Élodie Jean-Paul Élodie Le Petit"}); Code(err) != "NOT_FOUND" {
		t.Fatal("stale index", err)
	}
	_, err = s.CreateEntity(ctx, "owner", EntityCreate{RequestKey: UUID(), Kind: "person", GivenNames: GivenNames{"Jean-Paul", "Pierre"}, FamilyName: "Le Petit", Source: adminSource})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = s.EntityProfile(ctx, "owner", EntityProfileQuery{Name: "Jean-Paul Le Petit"}); Code(err) != "AMBIGUOUS_ENTITY" {
		t.Fatal("homonym selected automatically", err)
	}
	if _, err = s.EntityProfile(ctx, "owner", EntityProfileQuery{Name: "Jean-Paul Anne Marie Élodie Le Petit"}); err != nil {
		t.Fatal("full form must resolve homonym", err)
	}
	other, err := s.DomainEntities(ctx, "other", DomainEntityQuery{Query: "Élodie"})
	if err != nil || len(other.Items) != 0 {
		t.Fatal("owner isolation", err)
	}
	assertPersonDatabase(t, s)
}

func TestGivenNamesStrictWritesAndLegacyEntityReads(t *testing.T) {
	for _, raw := range []string{`{"given_names":"Anne Marie"}`, `{"given_names":[null]}`, `{"given_names":[1]}`} {
		var patch EntityUpdate
		if err := json.Unmarshal([]byte(raw), &patch); err == nil {
			t.Fatalf("unsafe patch accepted: %s", raw)
		}
	}
	var old Entity
	if err := json.Unmarshal([]byte(`{"kind":"person","name":"Anne Marie Le Petit","given_names":"Anne Marie","family_name":"Le Petit"}`), &old); err != nil || !slices.Equal(old.GivenNames, GivenNames{"Anne Marie"}) {
		t.Fatal("legacy string boundaries changed", err)
	}
	for _, names := range []GivenNames{{""}, {"Anne", " "}, {"Anne\nMarie"}} {
		e := Entity{Kind: "person", GivenNames: names}
		if err := normalizeEntityNames(&e, true); err == nil {
			t.Fatalf("invalid entry accepted: %#v", names)
		}
	}
}

func givenNamesV5Store(t *testing.T) *SQLite {
	t.Helper()
	s := personNamesV4Store(t)
	tx, err := s.writer.BeginTx(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err = migratePersonNames(context.Background(), tx); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	return s
}
func TestGivenNamesV5MigrationPreservesAmbiguityHistoryAndBackups(t *testing.T) {
	ctx := context.Background()
	s := givenNamesV5Store(t)
	ids := []string{UUID(), UUID(), UUID(), UUID()}
	for i, given := range []string{"Paul Louis Henri", "Anne Marie Françoise", "", `["Anne"]`} {
		aliases := "[]"
		family := "Durand"
		if i == 1 {
			family = "Le Petit"
		}
		if i == 2 {
			family = ""
			aliases = `["Pixel"]`
		}
		if _, err := s.writer.ExecContext(ctx, `INSERT INTO entities(owner,id,label,given_names,family_name,name_normalized,kind,version,aliases,source) VALUES('owner',?,'',?,?,?,'person',1,?,?)`, ids[i], given, family, given, aliases, JSON(adminSource)); err != nil {
			t.Fatal(err)
		}
	}
	m, err := prepare("fact", Write{RequestKey: UUID(), Text: "Fictional original narrative.", Source: adminSource, Entities: []Entity{{ID: ids[0], Name: "Paul Louis Henri Durand", Kind: "person", Role: "subject"}}}, time.Now(), validGraphName)
	if err != nil {
		t.Fatal(err)
	}
	_, err = sqliteTransaction(s, ctx, true, func(ctx context.Context, tx *sql.Tx) (bool, error) { return true, insertMemory(ctx, tx, "owner", m) })
	if err != nil {
		t.Fatal(err)
	}
	var before int
	_ = s.reader.QueryRowContext(ctx, "SELECT count(*) FROM admin_revisions").Scan(&before)
	if err := s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	for i, want := range []GivenNames{{"Paul Louis Henri"}, {"Anne Marie Françoise"}, {}, {`["Anne"]`}} {
		d, err := s.EntityProfile(ctx, "owner", EntityProfileQuery{ID: ids[i]})
		if err != nil || !slices.Equal(d.Entity.GivenNames, want) || d.Entity.Version != 2 {
			t.Fatal(d.Entity, err)
		}
		if i == 0 && d.Entity.Name != "Paul Louis Henri Durand" {
			t.Fatal(d.Entity)
		}
		if i == 2 && d.Entity.Name != "Pixel" {
			t.Fatal(d.Entity)
		}
	}
	d, err := s.Get(ctx, "owner", m.ID)
	if err != nil || d.Memory.Text != m.Text || d.Memory.Source != m.Source || d.Memory.Version != m.Version || d.Memory.Entities[0].Name != "Paul Louis Henri Durand" {
		t.Fatal("migration altered narrative or left a stale label", err)
	}
	var after int
	_ = s.reader.QueryRowContext(ctx, "SELECT count(*) FROM admin_revisions").Scan(&after)
	if after != before+4 {
		t.Fatal("missing original versions", before, after)
	}
	backups, err := filepath.Glob(s.path + ".before-graph-admin-*.sqlite")
	if err != nil || len(backups) != 1 {
		t.Fatal("missing pre-migration backup", err, backups)
	}
	if err = s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	var again int
	_ = s.reader.QueryRowContext(ctx, "SELECT count(*) FROM admin_revisions").Scan(&again)
	if again != after {
		t.Fatal("migration not idempotent")
	}
	assertPersonDatabase(t, s)
}
func TestGivenNamesMigrationDDLAndDataRollback(t *testing.T) {
	ctx := context.Background()
	s := givenNamesV5Store(t)
	// Force the final registration to fail after all DDL, exercising atomic rollback.
	_, err := s.writer.ExecContext(ctx, `CREATE TRIGGER fail_v6 BEFORE INSERT ON graph_migrations WHEN new.version=6 BEGIN SELECT RAISE(ABORT,'fixture rollback'); END;`)
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Migrate(ctx); err == nil {
		t.Fatal("expected migration failure")
	}
	var version int
	_ = s.reader.QueryRowContext(ctx, "SELECT max(version) FROM graph_migrations").Scan(&version)
	if version != 5 {
		t.Fatal("schema was partly migrated")
	}
	var columnDefault sql.NullString
	if err = s.reader.QueryRowContext(ctx, "SELECT dflt_value FROM pragma_table_info('entities') WHERE name='given_names'").Scan(&columnDefault); err != nil || columnDefault.String != "''" {
		t.Fatal("DDL did not roll back", err, columnDefault)
	}
}

func TestOrderedGivenNamesExportImportRoundTrip(t *testing.T) {
	ctx := context.Background()
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "source.sqlite"))
	target := sqliteTestStore(t, filepath.Join(t.TempDir(), "target.sqlite"))
	e, err := s.CreateEntity(ctx, "source", EntityCreate{RequestKey: UUID(), Kind: "person", GivenNames: GivenNames{"Anne Marie", "Élodie", "Jean-Paul"}, FamilyName: "Le Petit", Source: adminSource})
	if err != nil {
		t.Fatal(err)
	}
	names := GivenNames{"Jean-Paul", "Anne Marie", "Élodie"}
	if _, err = s.UpdateEntity(ctx, "source", EntityUpdate{RequestKey: UUID(), ID: e.ID, ExpectedVersion: 1, GivenNames: &names, Source: adminSource}); err != nil {
		t.Fatal(err)
	}
	entries := exportAll(t, s, "source")
	for _, entry := range entries {
		adminApply(t, target, "target", GraphChange{Action: "import_object", Import: &entry})
	}
	if Hash(entries) != Hash(exportAll(t, target, "target")) {
		t.Fatal("ordered names or their history changed during transfer")
	}
	d, err := target.EntityProfile(ctx, "target", EntityProfileQuery{Name: "Jean-Paul Anne Marie Élodie Le Petit"})
	if err != nil || !slices.Equal(d.Entity.GivenNames, names) {
		t.Fatal("imported lookup", err)
	}
}
