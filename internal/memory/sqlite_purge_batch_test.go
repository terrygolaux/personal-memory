package memory

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

func TestAdminPurgeMemoryWithHistory(t *testing.T) {
	ctx := context.Background()
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "memory.sqlite"))
	m, err := s.Remember(ctx, "owner", "fact", Write{RequestKey: UUID(), Text: "Fictional original", Source: adminSource})
	if err != nil {
		t.Fatal(err)
	}
	seedMemoryHistory(t, s, "owner", m, 1)
	m.Version++
	c := GraphChange{Action: "purge_memory", ID: m.ID, ExpectedVersion: m.Version}
	_, err = s.PlanGraphChanges(ctx, "other", ChangeSet{Source: adminSource, Changes: []GraphChange{c}})
	requireCode(t, err, "NOT_FOUND")
	stale := c
	stale.ExpectedVersion = 1
	_, err = s.PlanGraphChanges(ctx, "owner", ChangeSet{Source: adminSource, Changes: []GraphChange{stale}})
	requireCode(t, err, "VERSION_CONFLICT")
	p := adminPlan(t, s, "owner", c)
	if !p.Impact.Permanent || p.Impact.Memories != 1 || p.Impact.HistoryRowsPurged != 1 || len(p.Impact.Effects) != 1 || p.Impact.Effects[0].After != nil {
		t.Fatalf("unexpected purge preview: %#v", p.Impact)
	}
	d, err := s.Get(ctx, "owner", m.ID)
	if err != nil || d.Memory.Version != 2 || len(d.History) != 1 {
		t.Fatal("preview changed data", err)
	}
	if _, err = s.ApplyGraphChanges(ctx, "owner", ApplyGraphPlan{PlanID: p.PlanID, RequestKey: UUID()}); err != nil {
		t.Fatal(err)
	}
	_, err = s.Get(ctx, "owner", m.ID)
	requireCode(t, err, "NOT_FOUND")
	var n int
	if err = s.reader.QueryRowContext(ctx, "SELECT count(*) FROM revisions WHERE owner=? AND memory_id=?", "owner", m.ID).Scan(&n); err != nil || n != 0 {
		t.Fatal("purged history remains", err)
	}
}

func TestAdminPurgeResidenceScenarioPreservesSharedPlaces(t *testing.T) {
	for _, mode := range []string{"explicit_assertions", "cascade_assertions"} {
		t.Run(mode, func(t *testing.T) {
			ctx := context.Background()
			s := sqliteTestStore(t, filepath.Join(t.TempDir(), "memory.sqlite"))
			person := adminEntity(t, s, "owner", "person", "Fictional residence test")
			lyon := adminEntity(t, s, "owner", "place", "Lyon")
			nantes := adminEntity(t, s, "owner", "place", "Nantes")
			graphType(t, s, "owner", GraphType{Category: "relation", Name: "RESIDENCE", Description: "Fictional residence", SubjectKinds: []string{"person"}, ObjectKinds: []string{"place"}})
			old, err := s.RememberAssertion(ctx, "owner", AssertionWrite{RequestKey: UUID(), Kind: "relation", Type: "RESIDENCE", SubjectID: person.ID, ObjectID: lyon.ID, ValidFrom: "2023-09-01", ValidTo: "2025-08-31", Source: adminSource})
			if err != nil {
				t.Fatal(err)
			}
			current, err := s.RememberAssertion(ctx, "owner", AssertionWrite{RequestKey: UUID(), Kind: "relation", Type: "RESIDENCE", SubjectID: person.ID, ObjectID: nantes.ID, ValidFrom: "2025-09-01", Source: adminSource})
			if err != nil {
				t.Fatal(err)
			}
			links := []Entity{{ID: person.ID, Name: person.Name, Kind: person.Kind, Role: "subject"}, {ID: lyon.ID, Name: lyon.Name, Kind: lyon.Kind, Role: "place"}, {ID: nantes.ID, Name: nantes.Name, Kind: nantes.Kind, Role: "place"}}
			m, err := s.Remember(ctx, "owner", "fact", Write{RequestKey: UUID(), Text: "Fictional residence scenario", Entities: links, Source: adminSource})
			if err != nil {
				t.Fatal(err)
			}
			m, err = s.Revise(ctx, "owner", Revision{RequestKey: UUID(), ID: m.ID, ExpectedVersion: 1, Text: "Fictional corrected residence scenario", Entities: &links, Source: adminSource})
			if err != nil {
				t.Fatal(err)
			}
			shared, err := s.Remember(ctx, "owner", "fact", Write{RequestKey: UUID(), Text: "Unrelated city information", Entities: links[1:], Source: adminSource})
			if err != nil {
				t.Fatal(err)
			}
			beforeShared, err := s.Get(ctx, "owner", shared.ID)
			if err != nil {
				t.Fatal(err)
			}
			adminApply(t, s, "owner", GraphChange{Action: "update_entity", ID: person.ID, ExpectedVersion: 1, GivenNames: testGivenNames("Renamed fictional residence test")})
			changes := []GraphChange{
				{Action: "purge_memory", ID: m.ID, ExpectedVersion: m.Version},
				{Action: "purge_assertion", ID: old.ID, ExpectedVersion: 1},
				{Action: "purge_assertion", ID: current.ID, ExpectedVersion: 1},
				{Action: "purge_entity", ID: person.ID, ExpectedVersion: 2},
			}
			if mode == "cascade_assertions" {
				changes = []GraphChange{
					{Action: "purge_memory", ID: m.ID, ExpectedVersion: m.Version},
					{Action: "purge_entity", ID: person.ID, ExpectedVersion: 2, Cascade: true},
				}
			}
			p := adminPlan(t, s, "owner", changes...)
			if p.Impact.Memories != 1 || p.Impact.Assertions != 2 || p.Impact.Entities != 1 || p.Impact.HistoryRowsPurged != 1 {
				t.Fatalf("unexpected scenario impact: %#v", p.Impact)
			}
			if _, err = s.EntityProfile(ctx, "owner", EntityProfileQuery{ID: person.ID}); err != nil {
				t.Fatal("preview deleted person", err)
			}
			if _, err = s.ApplyGraphChanges(ctx, "owner", ApplyGraphPlan{PlanID: p.PlanID, RequestKey: UUID()}); err != nil {
				t.Fatal(err)
			}
			_, err = s.EntityProfile(ctx, "owner", EntityProfileQuery{ID: person.ID})
			requireCode(t, err, "NOT_FOUND")
			_, err = s.Get(ctx, "owner", m.ID)
			requireCode(t, err, "NOT_FOUND")
			for _, id := range []string{old.ID, current.ID} {
				_, err = s.GetAssertion(ctx, "owner", id)
				requireCode(t, err, "NOT_FOUND")
			}
			for _, place := range []Entity{lyon, nantes} {
				d, err := s.EntityProfile(ctx, "owner", EntityProfileQuery{ID: place.ID})
				if err != nil || d.Entity.Version != place.Version {
					t.Fatal("shared place changed", err)
				}
			}
			afterShared, err := s.Get(ctx, "owner", shared.ID)
			if err != nil || Hash(beforeShared) != Hash(afterShared) {
				t.Fatal("unrelated memory changed", err)
			}
			var n int
			for _, query := range []string{
				"SELECT count(*) FROM revisions WHERE owner='owner'",
				"SELECT count(*) FROM graph_revisions WHERE owner='owner'",
				"SELECT count(*) FROM admin_revisions WHERE owner='owner'",
			} {
				if err = s.reader.QueryRowContext(ctx, query).Scan(&n); err != nil || n != 0 {
					t.Fatal("scenario history remains", query, err)
				}
			}
		})
	}
}

func TestAdminPurgeAfterDetachReportsVersionAndRollsBack(t *testing.T) {
	ctx := context.Background()
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "memory.sqlite"))
	e := adminEntity(t, s, "owner", "person", "Fictional detach test")
	m, err := s.Remember(ctx, "owner", "fact", Write{RequestKey: UUID(), Text: "Fictional linked memory", Source: adminSource, Entities: []Entity{{ID: e.ID, Name: e.Name, Kind: e.Kind, Role: "subject"}}})
	if err != nil {
		t.Fatal(err)
	}
	before := adminClock(t, s, "owner")
	_, err = s.PlanGraphChanges(ctx, "owner", ChangeSet{Source: adminSource, Changes: []GraphChange{
		{Action: "purge_entity", ID: e.ID, ExpectedVersion: 1, Cascade: true, DetachMemories: true},
		{Action: "purge_memory", ID: m.ID, ExpectedVersion: 1},
	}})
	requireCode(t, err, "VERSION_CONFLICT")
	var app *Error
	if !errors.As(err, &app) {
		t.Fatal(err)
	}
	details := app.Details.(map[string]any)
	cause := details["cause"].(map[string]any)
	if details["change_index"] != 1 || details["action"] != "purge_memory" || cause["id"] != m.ID || cause["expected_version"] != int64(1) || cause["actual_version"] != int64(2) {
		t.Fatalf("missing conflict context: %#v", app)
	}
	profile, err := s.EntityProfile(ctx, "owner", EntityProfileQuery{ID: e.ID})
	if err != nil || len(profile.Memories.Items) != 1 || profile.Memories.Items[0].Version != 1 || adminClock(t, s, "owner") != before {
		t.Fatal("failed preview changed data", err)
	}
	// A failed later action must roll back a memory purge already simulated.
	_, err = s.PlanGraphChanges(ctx, "owner", ChangeSet{Source: adminSource, Changes: []GraphChange{
		{Action: "purge_memory", ID: m.ID, ExpectedVersion: 1},
		{Action: "purge_entity", ID: e.ID, ExpectedVersion: 2},
	}})
	requireCode(t, err, "VERSION_CONFLICT")
	if _, err = s.Get(ctx, "owner", m.ID); err != nil || adminClock(t, s, "owner") != before {
		t.Fatal("partial purge escaped rollback", err)
	}
}
