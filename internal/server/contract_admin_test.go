package server

import (
	"context"
	"personal-memory/internal/memory"
	"strings"
	"testing"
)

func TestDomainDailyAndAdministrationShareOneConnection(t *testing.T) {
	c, h, key, s, _ := domainHandler(t, "domain-v1")
	admin := signed(t, key, c, "memory:admin", nil)
	read := signed(t, key, c, "memory:read", nil)
	call := func(name string, args, out any) {
		t.Helper()
		if failure := domainCall(t, h, admin, name, args, out); failure != "" {
			t.Fatal(name, failure)
		}
	}
	source := memory.Source{OriginalText: "Fictional shared catalogue scenario"}
	var created memory.DomainReceipt
	call("record_knowledge", memory.DomainRecord{RequestKey: memory.UUID(), Source: source, Entities: []memory.DomainBinding{{Ref: "a", Create: &memory.DomainNewEntity{Name: "Duplicate Fiction", Kind: "person"}}, {Ref: "b", Create: &memory.DomainNewEntity{Name: "Canonical Fiction", Kind: "person"}}, {Ref: "c", Create: &memory.DomainNewEntity{Name: "Retype Fiction", Kind: "person"}}}, Memories: []memory.DomainNewMemory{{Ref: "story", Kind: "fact", MemoryContent: memory.MemoryContent{Text: "A fictional story to keep", Entities: []memory.EntityReference{{ID: "$a"}}}}}}, &created)
	ids := map[string]string{}
	for _, o := range created.Objects {
		ids[o.Ref] = o.ID
	}
	var overview memory.GraphOverview
	call("get_graph_overview", struct{}{}, &overview)
	if overview.SchemaVersion != memory.GraphStorageSchemaVersion {
		t.Fatal(overview)
	}
	var dependencies memory.DependencyPage
	call("get_graph_dependencies", memory.DependencyQuery{Category: "entity", ID: ids["a"]}, &dependencies)
	if len(dependencies.Items) == 0 {
		t.Fatal("missing linked memory")
	}
	blocked := domainCall(t, h, admin, "delete_objects", memory.DomainDelete{RequestKey: memory.UUID(), Objects: []memory.DomainDeleteTarget{{Category: "entity", ID: ids["a"], ExpectedVersion: 1}}}, nil)
	if !strings.Contains(blocked, "ENTITY_REFERENCED") || !strings.Contains(blocked, "plan_graph_changes") {
		t.Fatal(blocked)
	}
	var plan memory.GraphPreview
	merge := memory.ChangeSet{Source: source, Changes: []memory.GraphChange{{Action: "merge_entity", ID: ids["a"], ExpectedVersion: 1, TargetID: ids["b"]}}}
	if failure := domainCall(t, h, read, "plan_graph_changes", merge, nil); !strings.Contains(failure, "INSUFFICIENT_SCOPE") {
		t.Fatal(failure)
	}
	call("plan_graph_changes", merge, &plan)
	call("get_graph_plan", memory.PlanQuery{PlanID: plan.PlanID}, nil)
	before, err := s.EntityProfile(context.Background(), c.Subject, memory.EntityProfileQuery{ID: ids["a"], Sections: []string{"identity"}})
	if err != nil || before.Entity.MergedInto != "" {
		t.Fatal("preview wrote data", err)
	}
	apply := memory.ApplyGraphPlan{RequestKey: memory.UUID(), PlanID: plan.PlanID}
	if failure := domainCall(t, h, read, "apply_graph_changes", apply, nil); !strings.Contains(failure, "INSUFFICIENT_SCOPE") {
		t.Fatal(failure)
	}
	call("apply_graph_changes", apply, nil)
	var identity memory.DomainReadPage
	call("read_objects", memory.DomainRead{Objects: []memory.DomainRef{{Category: "entity", ID: ids["a"]}}}, &identity)
	if !strings.Contains(memory.JSON(identity), `"merged_into":"`+ids["b"]+`"`) {
		t.Fatal("missing merge redirect", identity)
	}
	var results memory.DomainPage
	call("search_knowledge", memory.DomainSearch{Entity: &memory.DomainSelector{ID: ids["b"]}}, &results)
	if len(results.Items) != 1 {
		t.Fatal("daily search after merge", results)
	}
	call("get_graph_history", memory.HistoryQuery{Category: "entity", ID: ids["a"]}, nil)
	// A daily edit invalidates an administrative plan touching the same entity.
	retype := memory.ChangeSet{Source: source, Changes: []memory.GraphChange{{Action: "update_entity", ID: ids["c"], ExpectedVersion: 1, Kind: "place"}}}
	call("plan_graph_changes", retype, &plan)
	call("update_entity", memory.DomainEntityUpdate{RequestKey: memory.UUID(), ID: ids["c"], ExpectedVersion: 1, AddAliases: []string{"Retype Alias"}, Source: source}, nil)
	if failure := domainCall(t, h, admin, "apply_graph_changes", memory.ApplyGraphPlan{RequestKey: memory.UUID(), PlanID: plan.PlanID}, nil); !strings.Contains(failure, "STALE_PLAN") {
		t.Fatal("stale plan", failure)
	}
	retype.Changes[0].ExpectedVersion = 2
	call("plan_graph_changes", retype, &plan)
	call("apply_graph_changes", memory.ApplyGraphPlan{RequestKey: memory.UUID(), PlanID: plan.PlanID}, nil)
	var typed memory.DomainReadPage
	call("read_objects", memory.DomainRead{Objects: []memory.DomainRef{{Category: "entity", ID: ids["c"]}}}, &typed)
	if !strings.Contains(memory.JSON(typed), `"kind":"place"`) || !strings.Contains(memory.JSON(typed), "Retype Alias") {
		t.Fatal(typed)
	}
	// Direct deletion is scoped and removes an unreferenced identity and its history.
	del := memory.DomainDelete{RequestKey: memory.UUID(), Objects: []memory.DomainDeleteTarget{{Category: "entity", ID: ids["c"], ExpectedVersion: 3}}}
	for _, scope := range []string{"memory:read", "memory:write"} {
		if failure := domainCall(t, h, signed(t, key, c, scope, nil), "delete_objects", del, nil); !strings.Contains(failure, "INSUFFICIENT_SCOPE") {
			t.Fatal(scope, failure)
		}
	}
	if failure := domainCall(t, h, signed(t, key, c, "memory:delete", nil), "delete_objects", del, nil); failure != "" {
		t.Fatal(failure)
	}
	// Explicit dependent purge retains the shared memory, deleting only its links.
	canonical, err := s.EntityProfile(context.Background(), c.Subject, memory.EntityProfileQuery{ID: ids["b"], Sections: []string{"identity"}})
	if err != nil {
		t.Fatal(err)
	}
	purge := memory.ChangeSet{Source: source, Changes: []memory.GraphChange{{Action: "purge_entity", ID: ids["b"], ExpectedVersion: canonical.Entity.Version, Cascade: true, DetachMemories: true}}}
	call("plan_graph_changes", purge, &plan)
	if !plan.Impact.Permanent || len(plan.Impact.Effects) == 0 {
		t.Fatal("purge preview missing effects")
	}
	var purged memory.GraphApplied
	request := memory.ApplyGraphPlan{RequestKey: memory.UUID(), PlanID: plan.PlanID}
	call("apply_graph_changes", request, &purged)
	if !purged.Impact.Permanent || len(purged.Impact.Effects) != 0 || len(purged.Impact.Affected) != 0 {
		t.Fatal("purge receipt retains deleted summaries", purged)
	}
	var replay memory.GraphApplied
	call("apply_graph_changes", request, &replay)
	if memory.JSON(purged) != memory.JSON(replay) {
		t.Fatal("admin replay changed")
	}
	var remaining memory.DomainReadPage
	call("read_objects", memory.DomainRead{Objects: []memory.DomainRef{{Category: "memory", ID: ids["story"]}}}, &remaining)
	if !strings.Contains(memory.JSON(remaining), "A fictional story to keep") {
		t.Fatal("shared memory deleted")
	}
}

func TestDomainAdministrationTransfersUseTheirOwnSchemasAndScopes(t *testing.T) {
	c, h, key, _, _ := domainHandler(t, "domain-v1")
	admin := signed(t, key, c, "memory:admin", nil)
	call := func(name string, args, out any) {
		t.Helper()
		if failure := domainCall(t, h, admin, name, args, out); failure != "" {
			t.Fatal(name, failure)
		}
	}
	var exported memory.GraphExport
	call("export_graph", memory.GraphExportQuery{RequestKey: memory.UUID(), Limit: 1}, &exported)
	if exported.FormatVersion != 1 || exported.SessionID == "" {
		t.Fatal(exported)
	}
	call("cancel_graph_transfer", memory.TransferCancel{SessionID: exported.SessionID}, nil)
	source := memory.Source{OriginalText: "Fictional transfer"}
	var session memory.ImportSession
	call("begin_graph_import", memory.ImportStart{RequestKey: memory.UUID(), Source: source}, &session)
	id := memory.UUID()
	payload := memory.Entity{ID: id, Name: "Imported Fiction", Kind: "person", Role: "subject", Status: "active", Version: 1, Source: &source}
	chunk := memory.ImportChunk{SessionID: session.SessionID, Entries: []memory.GraphTransferEntry{{FormatVersion: 1, Category: "entity", ID: id, Version: 1, Payload: payload}}}
	call("stage_graph_import", chunk, nil)
	commit := memory.ImportCommit{SessionID: session.SessionID, RequestKey: memory.UUID()}
	if failure := domainCall(t, h, signed(t, key, c, "memory:write", nil), "commit_graph_import", commit, nil); !strings.Contains(failure, "INSUFFICIENT_SCOPE") {
		t.Fatal(failure)
	}
	call("commit_graph_import", commit, nil)
	var found memory.DomainPage
	call("search_entities", memory.DomainEntityQuery{Query: "Imported Fiction"}, &found)
	if len(found.Items) != 1 || found.Items[0].ID != id {
		t.Fatal(found)
	}
}
