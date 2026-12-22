package memory

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func testGivenNames(v string) *GivenNames { n := legacyGivenNames(v); return &n }

func testNamePart(v string) *string { return &v }

func TestPersonComputedNameIdentitySearchAliasesAndHistory(t *testing.T) {
	ctx := context.Background()
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "names.sqlite"))
	cases := []struct {
		given, family string
		aliases       []string
		want          string
	}{
		{"Jean-Paul Pierre Marie", "Le Petit", []string{"JYP"}, "Jean-Paul Pierre Marie Le Petit"},
		{"Anne Marie", "", nil, "Anne Marie"},
		{"", "Du Pont", nil, "Du Pont"},
		{"", "", []string{"Pixel", "PixelTV"}, "Pixel"},
	}
	for _, c := range cases {
		e, err := s.CreateEntity(ctx, "owner", EntityCreate{RequestKey: UUID(), Kind: "person", GivenNames: legacyGivenNames(c.given), FamilyName: c.family, Aliases: c.aliases, Source: adminSource})
		if err != nil {
			t.Fatal(err)
		}
		if e.Name != c.want || strings.Join(e.GivenNames, " ") != c.given || e.FamilyName != c.family {
			t.Fatal(e)
		}
		var label string
		if err = s.reader.QueryRowContext(ctx, "SELECT label FROM entities WHERE owner=? AND id=?", "owner", e.ID).Scan(&label); err != nil || label != "" {
			t.Fatal("stored duplicate", label, err)
		}
		if _, err = s.writer.ExecContext(ctx, "UPDATE entities SET name='Independent name' WHERE owner=? AND id=?", "owner", e.ID); err == nil {
			t.Fatal("generated name was writable")
		}
		if _, err = s.writer.ExecContext(ctx, "UPDATE entities SET label='Independent name' WHERE owner=? AND id=?", "owner", e.ID); err == nil {
			t.Fatal("independent person label was writable")
		}
		for _, query := range append([]string{c.want}, c.aliases...) {
			profile, err := s.EntityProfile(ctx, "owner", EntityProfileQuery{Name: strings.ToUpper(query)})
			if err != nil || profile.Entity.ID != e.ID {
				t.Fatal("exact resolution", query, err)
			}
			page, err := s.DomainEntities(ctx, "owner", DomainEntityQuery{Query: query})
			if err != nil || len(page.Items) != 1 || page.Items[0].ID != e.ID {
				t.Fatal("search", query, err)
			}
		}
	}
	p, err := s.CreateEntity(ctx, "owner", EntityCreate{RequestKey: UUID(), Kind: "person", GivenNames: GivenNames{"Élodie"}, FamilyName: "Exemple", Aliases: []string{"Lodie"}, Source: adminSource})
	if err != nil {
		t.Fatal(err)
	}
	m, err := s.DomainRecord(ctx, "owner", DomainRecord{RequestKey: UUID(), Source: adminSource, Memories: []DomainNewMemory{{Ref: "m", Kind: "fact", MemoryContent: MemoryContent{Text: "A narrative with its original evidence.", Entities: []EntityReference{{ID: p.ID}}}}}})
	if err != nil {
		t.Fatal(err)
	}
	_, err = s.DomainUpdateEntity(ctx, "owner", DomainEntityUpdate{RequestKey: UUID(), ID: p.ID, ExpectedVersion: 1, Name: "A separate person name", Source: adminSource})
	requireCode(t, err, "READ_ONLY_NAME")
	update := DomainEntityUpdate{RequestKey: UUID(), ID: p.ID, ExpectedVersion: 1, GivenNames: testGivenNames("Élodie Camille"), FamilyName: testNamePart("Le Grand"), AddAliases: []string{"Élodie Exemple"}, Source: Source{OriginalText: "Documented civil name correction."}}
	result, err := s.DomainUpdateEntity(ctx, "owner", update)
	if err != nil {
		t.Fatal(err)
	}
	retry, err := s.DomainUpdateEntity(ctx, "owner", update)
	if err != nil || Hash(retry) != Hash(result) {
		t.Fatal("idempotency", err)
	}
	d, err := s.EntityProfile(ctx, "owner", EntityProfileQuery{Name: "ÉLODIE EXEMPLE"})
	if err != nil || d.Entity.Name != "Élodie Camille Le Grand" || d.Entity.ID != p.ID {
		t.Fatal("old alias", err)
	}
	if len(d.Memories.Items) != 1 || d.Memories.Items[0].Entities[0].Name != d.Entity.Name || d.Memories.Items[0].Version != 1 || d.Memories.Items[0].Source != adminSource {
		t.Fatal("memory changed or stale label")
	}
	history, err := s.GraphHistory(ctx, "owner", HistoryQuery{Category: "entity", ID: p.ID})
	if err != nil || len(history.Items) != 1 {
		t.Fatal(err)
	}
	old, err := decodeTransfer[Entity](history.Items[0].Payload)
	if err != nil || old.Name != p.Name || old.FamilyName != "Exemple" || history.Items[0].CorrectionSource == nil {
		t.Fatal("history lost", err)
	}
	if _, err = s.DomainUpdateEntity(ctx, "other", DomainEntityUpdate{RequestKey: UUID(), ID: p.ID, ExpectedVersion: 2, FamilyName: testNamePart("Private"), Source: adminSource}); Code(err) != "NOT_FOUND" {
		t.Fatal("owner isolation", err)
	}
	if _, err = s.DomainUpdateEntity(ctx, "owner", DomainEntityUpdate{RequestKey: UUID(), ID: p.ID, ExpectedVersion: 1, FamilyName: testNamePart("Stale"), Source: adminSource}); Code(err) != "VERSION_CONFLICT" {
		t.Fatal("version guard", err)
	}
	if _, err = s.DomainRead(ctx, "owner", DomainRead{Objects: []DomainRef{{Category: "memory", ID: domainID(t, m, "m")}}}); err != nil {
		t.Fatal(err)
	}
}

func TestPersonFallbackAndNonPersonNames(t *testing.T) {
	ctx := context.Background()
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "fallback.sqlite"))
	p, err := s.CreateEntity(ctx, "owner", EntityCreate{RequestKey: UUID(), Kind: "person", Name: "Ambiguous Le Nom", Source: adminSource})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(p.GivenNames, " ") != "" || p.FamilyName != "" || !slices.Equal(p.Aliases, []string{"Ambiguous Le Nom"}) {
		t.Fatal("guessed civil components", p)
	}
	aliases := []string{"A pseudonym", "Another alias"}
	p, err = s.UpdateEntity(ctx, "owner", EntityUpdate{RequestKey: UUID(), ID: p.ID, ExpectedVersion: 1, Aliases: &aliases, Source: adminSource})
	if err != nil || p.Name != "A pseudonym" {
		t.Fatal(err, p)
	}
	_, err = s.UpdateEntity(ctx, "owner", EntityUpdate{RequestKey: UUID(), ID: p.ID, ExpectedVersion: 2, Aliases: &[]string{}, Source: adminSource})
	requireCode(t, err, "INVALID_ENTITY")
	p, err = s.UpdateEntity(ctx, "owner", EntityUpdate{RequestKey: UUID(), ID: p.ID, ExpectedVersion: 2, GivenNames: testGivenNames("Camille"), Aliases: &[]string{}, Source: adminSource})
	if err != nil || p.Name != "Camille" {
		t.Fatal(err, p)
	}
	_, err = s.UpdateEntity(ctx, "owner", EntityUpdate{RequestKey: UUID(), ID: p.ID, ExpectedVersion: 3, GivenNames: testGivenNames(""), Source: adminSource})
	requireCode(t, err, "INVALID_ENTITY")
	for _, kind := range []string{"place", "organization", "device", "project"} {
		e, err := s.CreateEntity(ctx, "owner", EntityCreate{RequestKey: UUID(), Kind: kind, Name: "Original " + kind, Source: adminSource})
		if err != nil {
			t.Fatal(err)
		}
		e, err = s.UpdateEntity(ctx, "owner", EntityUpdate{RequestKey: UUID(), ID: e.ID, ExpectedVersion: 1, Name: "Changed " + kind, Source: adminSource})
		if err != nil || e.Name != "Changed "+kind {
			t.Fatal("non-person rename", err)
		}
		_, err = s.UpdateEntity(ctx, "owner", EntityUpdate{RequestKey: UUID(), ID: e.ID, ExpectedVersion: 2, GivenNames: testGivenNames("Forbidden"), Source: adminSource})
		requireCode(t, err, "INVALID_ENTITY")
	}
	for _, name := range []string{"given_names", "family_name", "birth_family_name", "former_name", "full_name"} {
		_, err = s.DefineGraphType(ctx, "owner", TypeWrite{RequestKey: UUID(), Definition: GraphType{Category: "attribute", Name: name, Description: "Duplicate nominal field", SubjectKinds: []string{"person"}, ValueType: "string"}, Source: adminSource})
		requireCode(t, err, "IDENTITY_FIELD")
	}
	_, err = s.CreateEntity(ctx, "owner", EntityCreate{RequestKey: UUID(), Kind: "person", Name: "Unrelated", GivenNames: GivenNames{"Camille"}, Source: adminSource})
	requireCode(t, err, "READ_ONLY_NAME")
}

// Build a genuine pre-upgrade database. Never use v5 APIs to seed old formats.
func personNamesV4Store(t *testing.T) *SQLite {
	t.Helper()
	s := legacyArchiveStore(t)
	ctx := context.Background()
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback()
	if err = migrateRemoveArchive(ctx, tx); err != nil {
		t.Fatal(err)
	}
	if err = tx.Commit(); err != nil {
		t.Fatal(err)
	}
	return s
}
func legacyNameAttribute(t *testing.T, s *SQLite, owner, id, name, value string) Assertion {
	t.Helper()
	ctx := context.Background()
	d := GraphType{Category: "attribute", Name: name, Description: "Historical name evidence", SubjectKinds: []string{"person"}, ValueType: "string", Status: "active", Version: 1, Source: &adminSource}
	if _, err := s.writer.ExecContext(ctx, `INSERT OR IGNORE INTO graph_types(owner,category,name,payload) VALUES(?,'attribute',?,?)`, owner, name, JSON(d)); err != nil {
		t.Fatal(err)
	}
	a, err := prepareAssertion(AssertionWrite{RequestKey: UUID(), Kind: "attribute", Type: name, SubjectID: id, Value: value, Source: adminSource}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	_, err = sqliteTransaction(s, ctx, true, func(ctx context.Context, tx *sql.Tx) (bool, error) { return true, insertAssertion(ctx, tx, owner, a) })
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestPersonNamesMigration143PreservesIdentitiesEvidenceAndRelations(t *testing.T) {
	ctx := context.Background()
	s := personNamesV4Store(t)
	people := []Entity{}
	for i := range 143 {
		people = append(people, legacyNameEntity(t, s, "owner", "person", fmt.Sprintf("Ambiguous compound label %d", i)))
	}
	a := legacyNameAttribute(t, s, "owner", people[0].ID, "given_names", "Anne Marie")
	legacyNameAttribute(t, s, "owner", people[0].ID, "family_name", "Usage")
	b := legacyNameAttribute(t, s, "owner", people[0].ID, "birth_family_name", "Le Petit")
	former := legacyNameAttribute(t, s, "owner", people[1].ID, "former_name", "Former ambiguous label")
	legacyNameAttribute(t, s, "owner", people[2].ID, "birth_family_name", "Compound label 2")
	// Keep an explicit relation and its original UUID/source byte for byte.
	d := GraphType{Category: "relation", Name: "KNOWS", Description: "Relation", SubjectKinds: []string{"person"}, ObjectKinds: []string{"person"}}
	if _, err := s.DefineGraphType(ctx, "owner", TypeWrite{RequestKey: UUID(), Definition: d, Source: adminSource}); err != nil {
		t.Fatal(err)
	}
	relation, err := prepareAssertion(AssertionWrite{RequestKey: UUID(), Kind: "relation", Type: "KNOWS", SubjectID: people[0].ID, ObjectID: people[1].ID, Source: adminSource}, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	_, err = sqliteTransaction(s, ctx, true, func(ctx context.Context, tx *sql.Tx) (bool, error) {
		return true, insertAssertion(ctx, tx, "owner", relation)
	})
	if err != nil {
		t.Fatal(err)
	}
	if err = s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	count := 0
	for _, old := range people {
		p, err := s.EntityProfile(ctx, "owner", EntityProfileQuery{ID: old.ID, Sections: []string{"identity"}})
		if err != nil {
			t.Fatal(err)
		}
		if p.Entity.Version != 3 || p.Entity.ID != old.ID || Hash(p.Entity.Source) != Hash(old.Source) {
			t.Fatal("identity changed", p.Entity)
		}
		if old.ID == people[0].ID {
			if p.Entity.Name != "Anne Marie Le Petit" || !slices.Contains(p.Entity.Aliases, old.Name) {
				t.Fatal(p.Entity)
			}
		} else if old.ID != people[2].ID && p.Entity.Name != old.Name {
			t.Fatal("unqualified label changed", p.Entity)
		}
		h, err := s.GraphHistory(ctx, "owner", HistoryQuery{Category: "entity", ID: old.ID})
		if err != nil || len(h.Items) != 2 {
			t.Fatal("missing original identity", err)
		}
		count++
	}
	if count != 143 {
		t.Fatal(count)
	}
	for _, old := range []Assertion{a, b, former} {
		_, err := s.GetAssertion(ctx, "owner", old.ID)
		if Code(err) != "NOT_FOUND" {
			t.Fatal("legacy name assertion survived migration", err)
		}
	}
	detail, err := s.GetAssertion(ctx, "owner", relation.ID)
	if err != nil || Hash(detail.Assertion) != Hash(relation) || len(detail.History) != 0 {
		t.Fatal("relation changed", err)
	}
	if _, err = s.EntityProfile(ctx, "owner", EntityProfileQuery{Name: "Former ambiguous label"}); err != nil {
		t.Fatal("former name not indexed", err)
	}
	typeHistory, err := s.GraphHistory(ctx, "owner", HistoryQuery{Category: "type", ID: "attribute:given_names"})
	if err != nil || len(typeHistory.Items) != 1 || typeHistory.Items[0].CorrectionSource == nil {
		t.Fatal("type retirement lost provenance", err)
	}
	assertPersonDatabase(t, s)
	before, _ := s.GraphSchemaVersion(ctx)
	if err = s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	after, _ := s.GraphSchemaVersion(ctx)
	if before != GraphStorageSchemaVersion || after != before {
		t.Fatal("non-idempotent migration")
	}
	backups, _ := filepath.Glob(s.path + ".before-graph-admin-*.sqlite")
	if len(backups) != 1 {
		t.Fatal("backup repeated or missing", backups)
	}
}

func TestPersonNamesMigrationConflictRollsBack(t *testing.T) {
	s := personNamesV4Store(t)
	ctx := context.Background()
	e := legacyNameEntity(t, s, "owner", "person", "Anne Marie")
	legacyNameAttribute(t, s, "owner", e.ID, "given_names", "Anne Marie")
	legacyNameAttribute(t, s, "owner", e.ID, "given_names", "Anne-Marie")
	requireCode(t, s.Migrate(ctx), "MIGRATION_NAME_CONFLICT")
	v, _ := s.GraphSchemaVersion(ctx)
	if v != 4 {
		t.Fatal("partial version", v)
	}
	var name string
	if err := s.reader.QueryRowContext(ctx, "SELECT name FROM entities WHERE id=?", e.ID).Scan(&name); err != nil || name != e.Name {
		t.Fatal("partial data", err)
	}
	var cols int
	if err := s.reader.QueryRowContext(ctx, "SELECT count(*) FROM pragma_table_info('entities') WHERE name='given_names'").Scan(&cols); err != nil || cols != 0 {
		t.Fatal("partial DDL", err)
	}
}

func assertPersonDatabase(t *testing.T, s *SQLite) {
	t.Helper()
	ctx := context.Background()
	var integrity string
	if err := s.reader.QueryRowContext(ctx, "PRAGMA integrity_check").Scan(&integrity); err != nil || integrity != "ok" {
		t.Fatal("integrity", integrity, err)
	}
	rows, err := s.reader.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	if rows.Next() {
		t.Fatal("foreign keys")
	}
	var n int
	if err = s.reader.QueryRowContext(ctx, "SELECT count(*) FROM entities WHERE kind='person' AND (label!='' OR name='')").Scan(&n); err != nil || n != 0 {
		t.Fatal("stored or empty person name", n, err)
	}
}

// Opt-in replay against a private snapshot. The original is opened read-only;
// all writes happen on an explicit backup in the test's private directory.
func TestPersonComponentsAreNotCopiedIntoMemoryLinks(t *testing.T) {
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "links.sqlite"))
	ctx := context.Background()
	w := Write{RequestKey: UUID(), Text: "Fictional narrative", Source: adminSource, Entities: []Entity{{Name: "Anne Marie Le Petit", Kind: "person", Role: "subject", GivenNames: GivenNames{"Anne Marie"}, FamilyName: "Le Petit"}}}
	r, err := s.Remember(ctx, "owner", "fact", w)
	if err != nil {
		t.Fatal(err)
	}
	p, err := s.EntityProfile(ctx, "owner", EntityProfileQuery{ID: r.Entities[0].ID})
	if err != nil || strings.Join(p.Entity.GivenNames, " ") != "Anne Marie" || p.Entity.FamilyName != "Le Petit" {
		t.Fatal("identity components missing", err)
	}
	d, err := s.Get(ctx, "owner", r.ID)
	if err != nil || strings.Join(d.Memory.Entities[0].GivenNames, " ") != "" || d.Memory.Entities[0].FamilyName != "" {
		t.Fatal("duplicated components in narrative links", err)
	}
}
