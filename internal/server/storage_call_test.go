package server

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"

	"personal-memory/internal/memory"
)

// storageCall runs the setup and inspection steps of workflow tests directly
// against storage. Those steps used tools of the removed legacy catalogue; the
// workflow under test (plan_graph_changes/apply_graph_changes) still goes
// through MCP. handled is false for names that must be sent to MCP.
func storageCall(t *testing.T, s *memory.SQLite, owner, name string, args, out any) (handled, ok bool) {
	t.Helper()
	ctx := context.Background()
	decode := func(v any) {
		t.Helper()
		raw, err := json.Marshal(args)
		if err != nil {
			t.Fatal(err)
		}
		if err = json.Unmarshal(raw, v); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
	}
	var result any
	var err error
	switch name {
	case "remember_graph_assertion":
		var in memory.AssertionWrite
		decode(&in)
		result, err = s.RememberAssertion(ctx, owner, in)
	case "get_entity":
		var in memory.EntityProfileQuery
		decode(&in)
		result, err = s.EntityProfile(ctx, owner, in)
	case "search_entities":
		var in memory.EntityQuery
		decode(&in)
		result, err = s.Entities(ctx, owner, in)
	case "get_graph_schema":
		var in memory.SchemaQuery
		decode(&in)
		result, err = s.GraphSchema(ctx, owner, in)
	case "get_graph_assertion":
		var in struct {
			ID string `json:"id"`
		}
		decode(&in)
		result, err = s.GetAssertion(ctx, owner, in.ID)
	default:
		return false, false
	}
	if err != nil {
		result = map[string]any{"error": memory.Code(err), "message": err.Error()}
	}
	raw, e := json.Marshal(result)
	if e != nil {
		t.Fatal(e)
	}
	if e = json.Unmarshal(raw, out); e != nil {
		t.Fatalf("%s: %v", name, e)
	}
	return true, err == nil
}

// memoryDetail is one stored memory and the prior versions still retained.
type memoryDetail struct {
	Memory  memory.Record
	History []memory.DomainReadItem
}

// storedMemory reads one memory and its retained history through domain-v1.
func storedMemory(ctx context.Context, s *memory.SQLite, owner, id string) (memoryDetail, error) {
	ref := []memory.DomainRef{{Category: "memory", ID: id}}
	page, err := s.DomainRead(ctx, owner, memory.DomainRead{Objects: ref})
	if err != nil {
		return memoryDetail{}, err
	}
	var d memoryDetail
	if err = json.Unmarshal([]byte(memory.JSON(page.Items[0].Data)), &d.Memory); err != nil {
		return memoryDetail{}, err
	}
	history, err := s.DomainRead(ctx, owner, memory.DomainRead{Objects: ref, View: "history"})
	d.History = history.Items
	return d, err
}

// createEntity records one identity through domain-v1 for test setup. Persons
// may share a name, as the removed legacy create_entity tool allowed.
func createEntity(ctx context.Context, s *memory.SQLite, owner string, e memory.DomainNewEntity, source memory.Source) (memory.Entity, error) {
	e.AllowHomonym = e.Kind == "person"
	r, err := s.DomainRecord(ctx, owner, memory.DomainRecord{RequestKey: memory.UUID(), Entities: []memory.DomainBinding{{Ref: "entity", Create: &e}}, Source: source})
	if err != nil {
		return memory.Entity{}, err
	}
	d, err := s.EntityProfile(ctx, owner, memory.EntityProfileQuery{ID: r.Objects[0].ID})
	return d.Entity, err
}

// defineType records one type definition through domain-v1 for test setup.
func defineType(ctx context.Context, s *memory.SQLite, owner string, d memory.GraphType, source memory.Source) (memory.GraphType, error) {
	if _, err := s.DomainRecord(ctx, owner, memory.DomainRecord{RequestKey: memory.UUID(), Definitions: []memory.GraphType{d}, Source: source}); err != nil {
		return memory.GraphType{}, err
	}
	page, err := s.GraphSchema(ctx, owner, memory.SchemaQuery{Category: d.Category, Name: d.Name, Limit: 1})
	if err != nil || len(page.Items) != 1 {
		return memory.GraphType{}, fmt.Errorf("defined type not found: %v", err)
	}
	return page.Items[0], nil
}
