package memory

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func restoreLegacyFactColumns(t *testing.T, s *SQLite, version int) {
	t.Helper()
	_, err := s.writer.ExecContext(context.Background(), `
ALTER TABLE memories ADD COLUMN status TEXT NOT NULL DEFAULT 'active' CHECK(status IN ('active','retracted'));
ALTER TABLE graph_assertions ADD COLUMN status TEXT NOT NULL DEFAULT 'active' CHECK(status IN ('active','retracted'));
DROP TABLE graph_shares;
DELETE FROM graph_migrations WHERE version>?;`, version)
	if err != nil {
		t.Fatal(err)
	}
}

func seedMemoryHistory(t *testing.T, s *SQLite, owner string, previous Record, count int) {
	t.Helper()
	ctx := context.Background()
	for range count {
		if _, err := s.writer.ExecContext(ctx, "INSERT INTO revisions VALUES(?,?,?,?)", owner, previous.ID, previous.Version, JSON(previous)); err != nil {
			t.Fatal(err)
		}
		previous.Version++
	}
	if _, err := s.writer.ExecContext(ctx, "UPDATE memories SET version=?,payload=? WHERE owner=? AND id=?", previous.Version, JSON(previous), owner, previous.ID); err != nil {
		t.Fatal(err)
	}
}

func mustGetMemory(t *testing.T, s *SQLite, owner, id string) Record {
	t.Helper()
	d, err := s.Get(context.Background(), owner, id)
	if err != nil {
		t.Fatal(err)
	}
	return d.Memory
}

func TestFactLifecycleMigrationAndLegacyImportPreserveFormerPossession(t *testing.T) {
	ctx, owner := context.Background(), "owner"
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "legacy.sqlite"))
	graphType(t, s, owner, GraphType{Category: "entity", Name: "vehicle", Description: "Fictional vehicle"})
	graphType(t, s, owner, GraphType{Category: "relation", Name: "POSSEDE", Description: "Possession attestée (validity_status).", SubjectKinds: []string{"person"}, ObjectKinds: []string{"vehicle"}, Properties: map[string]AssertionPropertyDefinition{
		"validity_status": {Description: "Situation attestée", ValueType: "string", Enum: []any{"ongoing", "former", "unknown"}},
	}})
	person := adminEntity(t, s, owner, "person", "Alex Exemple")
	car := adminEntity(t, s, owner, "vehicle", "Ancienne voiture")
	write := AssertionWrite{RequestKey: UUID(), Kind: "relation", Type: "POSSEDE", SubjectID: person.ID, ObjectID: car.ID, ValidFrom: "2013-02", Source: Source{OriginalText: "J’ai eu cette voiture à partir de février 2013. Je ne l’ai plus et j’ignore sa date de vente."}, Properties: map[string]any{"validity_status": "former"}}
	past, err := s.RememberAssertion(ctx, owner, write)
	if err != nil {
		t.Fatal(err)
	}
	badWrite := write
	badWrite.RequestKey = UUID()
	badWrite.Properties = map[string]any{"validity_status": "ongoing"}
	bad, err := s.RememberAssertion(ctx, owner, badWrite)
	if err != nil {
		t.Fatal(err)
	}
	badMemoryWrite := Write{RequestKey: UUID(), Text: "Fictional erroneous narrative", Source: adminSource, Entities: []Entity{{ID: car.ID, Name: car.Name, Kind: car.Kind, Role: "subject"}}}
	badMemory, err := s.Remember(ctx, owner, "fact", badMemoryWrite)
	if err != nil {
		t.Fatal(err)
	}
	seedMemoryHistory(t, s, owner, badMemory, 1)
	restoreLegacyFactColumns(t, s, 8)
	_, err = s.writer.ExecContext(ctx, `
UPDATE graph_assertions SET status='retracted',version=2,payload=json_set(payload,'$.status','retracted','$.version',2) WHERE id=?;
INSERT INTO graph_revisions VALUES(?,?,1,json_set(?,'$.status','active'));
UPDATE graph_assertions SET version=3,payload=json_set(payload,'$.status','active','$.version',3) WHERE id=?;
INSERT INTO graph_revisions VALUES(?,?,1,json_set(?,'$.status','active'));
INSERT INTO graph_revisions VALUES(?,?,2,json_set(?,'$.status','retracted','$.version',2));
UPDATE memories SET status='retracted',payload=json_set(payload,'$.status','retracted') WHERE id=?;
`, bad.ID, owner, bad.ID, JSON(bad), past.ID, owner, past.ID, JSON(past), owner, past.ID, JSON(past), badMemory.ID)
	if err != nil {
		t.Fatal(err)
	}
	entries := exportAll(t, s, owner)
	if err = s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	version, err := s.GraphSchemaVersion(ctx)
	if err != nil || version != GraphStorageSchemaVersion {
		t.Fatal(version, err)
	}
	for _, table := range []string{"memories", "graph_assertions"} {
		var columns int
		if err = s.reader.QueryRowContext(ctx, "SELECT count(*) FROM pragma_table_info(?) WHERE name='status'", table).Scan(&columns); err != nil || columns != 0 {
			t.Fatal("legacy fact column remains", table, err)
		}
	}
	_, err = s.RememberAssertion(ctx, owner, badWrite)
	requireCode(t, err, "MEMORY_PURGED")
	_, err = s.Remember(ctx, owner, "fact", badMemoryWrite)
	requireCode(t, err, "MEMORY_PURGED")
	var fkCheck int
	if err = s.reader.QueryRowContext(ctx, "SELECT count(*) FROM pragma_foreign_key_check").Scan(&fkCheck); err != nil || fkCheck != 0 {
		t.Fatal("broken foreign keys", err)
	}
	copy := sqliteTestStore(t, filepath.Join(t.TempDir(), "imported.sqlite"))
	session, err := copy.BeginGraphImport(ctx, owner, ImportStart{RequestKey: UUID(), Source: adminSource})
	if err != nil {
		t.Fatal(err)
	}
	// Stage in reverse order to exercise the normal dependency ordering path.
	for i := len(entries) - 1; i >= 0; i-- {
		if _, err = copy.StageGraphImport(ctx, owner, ImportChunk{SessionID: session.SessionID, Entries: []GraphTransferEntry{entries[i]}}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err = copy.CommitGraphImport(ctx, owner, ImportCommit{SessionID: session.SessionID, RequestKey: UUID()}); err != nil {
		t.Fatal(err)
	}
	for _, db := range []*SQLite{s, copy} {
		schema, err := db.GraphSchema(ctx, owner, SchemaQuery{Category: "relation", Name: "POSSEDE"})
		if err != nil || len(schema.Items) != 1 || len(schema.Items[0].Properties) != 1 || JSON(schema.Items[0].Properties["statut"].Enum) != `["en_cours","terminee","inconnue"]` {
			t.Fatal("ownership schema not migrated", JSON(schema), err)
		}
		read, err := db.DomainSearch(ctx, owner, DomainSearch{Corpus: "assertions", Kind: "relation", Type: "POSSEDE", Properties: []AssertionPropertyFilter{{Name: "statut", Op: "eq", Value: "terminee"}}})
		if err != nil || len(read.Items) != 1 || read.Items[0].ID != past.ID {
			t.Fatal("former possession cannot be found", JSON(read), err)
		}
		d, err := db.GetAssertion(ctx, owner, past.ID)
		if err != nil || d.Assertion.Source != write.Source || d.Assertion.ValidFrom != "2013-02" || d.Assertion.ValidTo != "" || d.Assertion.Properties["statut"] != "terminee" || len(d.History) != 1 || d.History[0].Version != 1 || d.History[0].Properties["statut"] != "terminee" {
			t.Fatal("past possession or its retained evidence changed", JSON(d), err)
		}
		_, err = db.GetAssertion(ctx, owner, bad.ID)
		requireCode(t, err, "NOT_FOUND")
		_, err = db.Get(ctx, owner, badMemory.ID)
		requireCode(t, err, "NOT_FOUND")
		if exported := JSON(exportAll(t, db, owner)); strings.Contains(exported, "validity_status") || strings.Contains(exported, "retracted") || strings.Contains(exported, badMemoryWrite.Text) || strings.Contains(exported, fmt.Sprintf(`"category":"assertion_history","id":"%s","version":2`, past.ID)) {
			t.Fatal("legacy content remains in export")
		}
	}
}
