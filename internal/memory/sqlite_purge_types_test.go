package memory

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
)

func planCode(t *testing.T, s *SQLite, owner, code string, change GraphChange) {
	t.Helper()
	_, err := s.PlanGraphChanges(context.Background(), owner, ChangeSet{Source: adminSource, Changes: []GraphChange{change}})
	requireCode(t, err, code)
}

func TestAdminPurgeKindCascadesThroughDefinitionsAndInstances(t *testing.T) {
	ctx, owner := context.Background(), "owner"
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "memory.sqlite"))
	graphType(t, s, owner, GraphType{Category: "entity", Name: "boat", Description: "Fictional boat"})
	graphType(t, s, owner, GraphType{Category: "relation", Name: "SAILS", Description: "Fictional sailing", SubjectKinds: []string{"person"}, ObjectKinds: []string{"boat"}})
	graphType(t, s, owner, GraphType{Category: "attribute", Name: "NICKNAME", Description: "Fictional nickname", SubjectKinds: []string{"person"}, ValueType: "string"})
	person, boat := adminEntity(t, s, owner, "person", "Fictional sailor"), adminEntity(t, s, owner, "boat", "Fictional boat")
	sails, err := s.RememberAssertion(ctx, owner, AssertionWrite{RequestKey: UUID(), Kind: "relation", Type: "SAILS", SubjectID: person.ID, ObjectID: boat.ID, Source: adminSource})
	if err != nil {
		t.Fatal(err)
	}
	nickname, err := s.RememberAssertion(ctx, owner, AssertionWrite{RequestKey: UUID(), Kind: "attribute", Type: "NICKNAME", SubjectID: person.ID, Value: "Fictional", Source: adminSource})
	if err != nil {
		t.Fatal(err)
	}
	// Each dependency blocks an ordinary purge.
	planCode(t, s, owner, "TYPE_REFERENCED", GraphChange{Action: "purge_type", Category: "relation", Name: "SAILS", ExpectedVersion: 1})
	purge := GraphChange{Action: "purge_type", Category: "entity", Name: "boat", ExpectedVersion: 1}
	planCode(t, s, owner, "TYPE_REFERENCED", purge)
	purge.Cascade = true
	result := adminApply(t, s, owner, purge)
	if !result.Impact.Permanent || result.Impact.Types != 2 || result.Impact.Assertions != 1 {
		t.Fatalf("cascade impact: %+v", result.Impact)
	}
	if _, err = s.GetAssertion(ctx, owner, sails.ID); Code(err) != "NOT_FOUND" {
		t.Fatal("dependent relation kept", err)
	}
	if _, err = s.EntityProfile(ctx, owner, EntityProfileQuery{ID: boat.ID}); Code(err) != "NOT_FOUND" {
		t.Fatal("instance kept", err)
	}
	for _, name := range []string{"boat", "SAILS"} {
		if page, err := s.GraphSchema(ctx, owner, SchemaQuery{Name: name}); err != nil || len(page.Items) != 0 {
			t.Fatal("definition kept", name, err)
		}
	}
	if _, err = s.EntityProfile(ctx, owner, EntityProfileQuery{ID: person.ID}); err != nil {
		t.Fatal("unrelated identity purged", err)
	}
	if _, err = s.GetAssertion(ctx, owner, nickname.ID); err != nil {
		t.Fatal("unrelated attribute purged", err)
	}
}

func TestAdminPurgeHistoryOfIdentitiesTypesAndAssertions(t *testing.T) {
	ctx, owner := context.Background(), "owner"
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "memory.sqlite"))
	definition := graphType(t, s, owner, GraphType{Category: "relation", Name: "KNOWS", Description: "Fictional link", SubjectKinds: []string{"person"}, ObjectKinds: []string{"person"}})
	a, b, c := adminEntity(t, s, owner, "person", "Fictional A"), adminEntity(t, s, owner, "person", "Fictional B"), adminEntity(t, s, owner, "person", "Fictional C")
	link, err := s.RememberAssertion(ctx, owner, AssertionWrite{RequestKey: UUID(), Kind: "relation", Type: "KNOWS", SubjectID: a.ID, ObjectID: b.ID, Source: adminSource})
	if err != nil {
		t.Fatal(err)
	}
	// Two successive changes leave versions 1 and 2 in every history.
	revised := GraphType{Category: "relation", Name: "KNOWS", Description: "Fictional acquaintance", SubjectKinds: []string{"person"}, ObjectKinds: []string{"person"}}
	for version, target := range []string{c.ID, b.ID} {
		revised.Description += "."
		adminApply(t, s, owner,
			GraphChange{Action: "update_entity", ID: a.ID, ExpectedVersion: int64(version + 1), GivenNames: testGivenNames("Fictional A" + strings.Repeat("a", version+1))},
			GraphChange{Action: "revise_type", Category: "relation", Name: definition.Name, ExpectedVersion: int64(version + 1), Definition: &revised},
			GraphChange{Action: "retarget_assertion", ID: link.ID, ExpectedVersion: int64(version + 1), Endpoint: "object", TargetID: target},
		)
	}
	exported := exportAll(t, s, owner)
	for category, id := range map[string]string{"entity": a.ID, "type": "relation:KNOWS", "assertion": link.ID} {
		versions := func() []int64 {
			t.Helper()
			page, err := s.GraphHistory(ctx, owner, HistoryQuery{Category: category, ID: id})
			if err != nil {
				t.Fatal(category, err)
			}
			out := []int64{}
			for _, item := range page.Items {
				out = append(out, item.Version)
			}
			return out
		}
		if got := JSON(versions()); got != "[2,1]" {
			t.Fatal("history fixture", category, got)
		}
		purge := GraphChange{Action: "purge_history", Category: category, ID: id, ExpectedVersion: 2, BeforeVersion: 2}
		planCode(t, s, owner, "VERSION_CONFLICT", purge)
		purge.ExpectedVersion = 3
		if result := adminApply(t, s, owner, purge); result.Impact.HistoryRowsPurged != 1 || !result.Impact.Permanent {
			t.Fatalf("bounded purge of %s: %+v", category, result.Impact)
		}
		if got := JSON(versions()); got != "[2]" {
			t.Fatal("purge crossed before_version", category, got)
		}
		// The purged version cannot come back from an earlier export.
		found := false
		for _, entry := range exported {
			if entry.Category == category+"_history" && entry.ID == id && entry.Version == 1 {
				found = true
				planCode(t, s, owner, "MEMORY_PURGED", GraphChange{Action: "import_object", Import: &entry})
			}
		}
		if !found {
			t.Fatal("export lacks the purged version", category)
		}
	}
	for name, change := range map[string]GraphChange{
		"limit":            {Action: "purge_history", Category: "entity", ID: a.ID, ExpectedVersion: 3, Limit: 51},
		"negative version": {Action: "purge_history", Category: "entity", ID: a.ID, ExpectedVersion: 3, BeforeVersion: -1},
		"category":         {Action: "purge_history", Category: "relation", ID: a.ID, ExpectedVersion: 3},
		"type identifier":  {Action: "purge_history", Category: "type", ID: "KNOWS", ExpectedVersion: 3},
		"no selection":     {Action: "detach_memory_history", ID: a.ID, ExpectedVersion: 1},
	} {
		t.Run(name, func(t *testing.T) { planCode(t, s, owner, "INVALID_INPUT", change) })
	}
	// Every tombstone written above survives a complete transfer.
	target := sqliteTestStore(t, filepath.Join(t.TempDir(), "target.sqlite"))
	entries := exportAll(t, s, owner)
	for _, entry := range entries {
		adminApply(t, target, "target", GraphChange{Action: "import_object", Import: &entry})
	}
	if Hash(entries) != Hash(exportAll(t, target, "target")) {
		t.Fatal("history tombstones changed during transfer")
	}
}

func TestImportRejectsInvalidTombstones(t *testing.T) {
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "memory.sqlite"))
	e := adminEntity(t, s, "owner", "person", "Fictional")
	id := UUID()
	entry := func(category, id string) *GraphTransferEntry {
		return &GraphTransferEntry{FormatVersion: 1, Category: "tombstone", ID: category + ":" + id, Payload: map[string]any{"category": category, "id": id}}
	}
	mismatch := entry("entity", id)
	mismatch.ID = "entity:" + UUID()
	versioned := entry("entity", id)
	versioned.Version = 1
	for name, tc := range map[string]struct {
		code  string
		entry *GraphTransferEntry
	}{
		"unknown category":        {"INVALID_IMPORT", entry("operation", id)},
		"different identifier":    {"INVALID_IMPORT", mismatch},
		"unexpected version":      {"INVALID_IMPORT", versioned},
		"invalid UUID":            {"INVALID_IMPORT", entry("memory", "x")},
		"type without name":       {"INVALID_IMPORT", entry("type", "relation")},
		"unknown type kind":       {"INVALID_IMPORT", entry("type", "table:entities")},
		"built-in kind":           {"INVALID_IMPORT", entry("type", "entity:person")},
		"history without version": {"INVALID_IMPORT", entry("entity_history", "x")},
		"history version zero":    {"INVALID_IMPORT", entry("entity_history", id+":0")},
		"history padded version":  {"INVALID_IMPORT", entry("entity_history", id+":01")},
		"history invalid UUID":    {"INVALID_IMPORT", entry("assertion_history", "x:1")},
		"history invalid type":    {"INVALID_IMPORT", entry("type_history", "relation:1")},
		"current object":          {"IMPORT_CONFLICT", entry("entity", e.ID)},
	} {
		t.Run(name, func(t *testing.T) {
			planCode(t, s, "owner", tc.code, GraphChange{Action: "import_object", Import: tc.entry})
		})
	}
	adminApply(t, s, "owner", GraphChange{Action: "import_object", Import: entry("entity", id)})
	planCode(t, s, "owner", "IMPORT_CONFLICT", GraphChange{Action: "import_object", Import: entry("entity", id)})
}
