package server

import (
	"context"
	"encoding/json"
	"os"
	"personal-memory/internal/memory"
	"strings"
	"testing"
)

func TestBatchMemoryDateGuidanceInCatalog(t *testing.T) {
	c, h, key, _, _ := graphHandler(t)
	r := rpc(t, h, signed(t, key, c, "memory:admin", nil), "tools/list", map[string]any{})
	var catalog struct {
		Result struct {
			Tools []struct {
				Name  string         `json:"name"`
				Input map[string]any `json:"inputSchema"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(r.Body.Bytes(), &catalog); err != nil || r.Code != 200 {
		t.Fatalf("catalog: %s", r.Body)
	}
	// Inspect the actual tools/list response, including its nested action schema.
	// Both create_memory and update_memory must expose the temporal guidance.
	memories := 0
	var inspect func(any)
	inspect = func(value any) {
		switch v := value.(type) {
		case map[string]any:
			if properties, ok := v["properties"].(map[string]any); ok {
				if payload, ok := properties["memory"].(map[string]any); ok {
					memories++
					fields := payload["properties"].(map[string]any)
					for _, field := range []string{"occurred_at", "valid_from", "valid_to"} {
						description, _ := fields[field].(map[string]any)["description"].(string)
						for _, term := range []string{"event", "YYYY-MM-DD", "RFC3339"} {
							if !strings.Contains(description, term) {
								t.Errorf("%s lacks %s guidance: %s", field, term, description)
							}
						}
					}
					description, _ := payload["description"].(string)
					if !strings.Contains(description, "2026-10-12") || !strings.Contains(description, "not the full trip duration") {
						t.Error("batch memory lacks the multi-day event example and precision caveat")
					}
				}
			}
			for _, child := range v {
				inspect(child)
			}
		case []any:
			for _, child := range v {
				inspect(child)
			}
		}
	}
	for _, tool := range catalog.Result.Tools {
		if tool.Name == "plan_graph_changes" {
			inspect(tool.Input)
		}
	}
	if memories != 2 {
		t.Fatalf("expected create/update memory date contracts, got %d", memories)
	}
}

func TestDomainNarrativeOccurrenceSeparateFromValidity(t *testing.T) {
	c, h, key, store, _ := domainHandler(t, "domain-v1")
	token := signed(t, key, c, "memory:admin", nil)
	request := memory.DomainRecord{RequestKey: memory.UUID(), Source: memory.Source{OriginalText: "Fictional decision on November 14, effective January 2027."}, Memories: []memory.DomainNewMemory{
		{Kind: "decision", MemoryContent: memory.MemoryContent{Text: "Fictional decision", OccurredAt: "2026-11-14", ValidFrom: "2027-01"}},
		{Kind: "fact", MemoryContent: memory.MemoryContent{Text: "Fictional dated observation", OccurredAt: "2026-11", ValidFrom: "2020"}},
	}}
	var receipt memory.DomainReceipt
	if failure := domainCall(t, h, token, "record_knowledge", request, &receipt); failure != "" {
		t.Fatal(failure)
	}
	if len(receipt.Objects) != 2 {
		t.Fatal("expected both narrative memories", receipt)
	}
	for _, object := range receipt.Objects {
		if object.Category != "memory" {
			continue
		}
		// The HTTP contract above creates the records; inspect the same store to
		// ensure the accepted date survives writes and a partial correction.
		detail, err := storedMemory(context.Background(), store, c.Subject, object.ID)
		if err != nil || detail.Memory.OccurredAt == "" || detail.Memory.ValidFrom == "" {
			t.Fatal("date dropped", detail, err)
		}
		patch := memory.DomainCorrection{RequestKey: memory.UUID(), ChangeSource: memory.Source{OriginalText: "Fictional clarification: the day is unknown."}, Changes: []memory.DomainPatch{{Category: "memory", ID: object.ID, ExpectedVersion: 1, Patch: map[string]json.RawMessage{"occurred_at": json.RawMessage("null")}}}}
		if failure := domainCall(t, h, token, "correct_knowledge", patch, nil); failure != "" {
			t.Fatal(failure)
		}
		updated, err := storedMemory(context.Background(), store, c.Subject, object.ID)
		if err != nil || updated.Memory.OccurredAt != "" || updated.Memory.ValidFrom != detail.Memory.ValidFrom || len(updated.History) != 0 {
			t.Fatal("date correction lost evidence", updated, err)
		}
	}
}

func TestRecordingTripBatch(t *testing.T) {
	c, h, key, store, _ := graphHandler(t)
	token := signed(t, key, c, "memory:admin", nil)
	call := func(t *testing.T, name string, args, out any) bool {
		t.Helper()
		if handled, ok := storageCall(t, store, c.Subject, name, args, out); handled {
			return ok
		}
		r := rpc(t, h, token, "tools/call", map[string]any{"name": name, "arguments": args})
		var body struct {
			Result struct {
				IsError bool            `json:"isError"`
				Data    json.RawMessage `json:"structuredContent"`
			} `json:"result"`
			Error json.RawMessage `json:"error"`
		}
		if err := json.Unmarshal(r.Body.Bytes(), &body); err != nil || r.Code != 200 || len(body.Error) > 0 || len(body.Result.Data) == 0 {
			t.Fatalf("%s: %s", name, r.Body)
		}
		if err := json.Unmarshal(body.Result.Data, out); err != nil {
			t.Fatal(err)
		}
		return !body.Result.IsError
	}
	succeed := func(t *testing.T, name string, args, out any) {
		t.Helper()
		if !call(t, name, args, out) {
			t.Fatalf("%s failed: %s", name, memory.JSON(out))
		}
	}
	raw, err := os.ReadFile("../../docs/examples/recording-trip-batch.json")
	if err != nil {
		t.Fatal(err)
	}
	var batch memory.ChangeSet
	if err = json.Unmarshal(raw, &batch); err != nil {
		t.Fatal(err)
	}
	var before, planned memory.GraphOverview
	succeed(t, "get_graph_overview", map[string]any{}, &before)
	var preview memory.GraphPreview
	succeed(t, "plan_graph_changes", batch, &preview)
	succeed(t, "get_graph_overview", map[string]any{}, &planned)
	if memory.Hash(before) != memory.Hash(planned) || preview.Impact.Entities != 1 || preview.Impact.Memories != 1 || preview.Impact.Permanent {
		t.Fatal("preview published business objects or changed the example's scope")
	}
	request := memory.ApplyGraphPlan{PlanID: preview.PlanID, RequestKey: memory.UUID()}
	var applied, replayed memory.GraphApplied
	succeed(t, "apply_graph_changes", request, &applied)
	var profile memory.EntityDetail
	succeed(t, "get_entity", map[string]any{"name": "Paul fictif"}, &profile)
	if len(profile.Memories.Items) != 1 || (profile.Assertions != nil && len(profile.Assertions.Items) != 0) {
		t.Fatal("trip did not create exactly one narrative event")
	}
	record := profile.Memories.Items[0]
	if record.Kind != "event" || record.OccurredAt != "2026-10-10" || record.Precision != "day" || record.ValidFrom != "" || record.ValidTo != "" || record.Text != batch.Changes[1].Memory.Text || record.Source != batch.Source {
		t.Fatal("trip lost its dates, narrative, kind or exact evidence")
	}
	// The precision interval covers the departure day, not the three-day stay.
	if record.TimeStart != "2026-10-09T22:00:00Z" || record.TimeEnd != "2026-10-10T22:00:00Z" {
		t.Fatal("event precision interval was interpreted as the full trip duration")
	}
	if len(record.Entities) != 1 || record.Entities[0].ID != profile.Entity.ID || record.Entities[0].Name != profile.Entity.Name || record.Entities[0].Kind != "person" || record.Entities[0].Role != "participant" {
		t.Fatal("trip lost its canonical participant link")
	}
	var after, checked memory.GraphOverview
	succeed(t, "get_graph_overview", map[string]any{}, &after)
	succeed(t, "apply_graph_changes", request, &replayed)
	succeed(t, "get_graph_overview", map[string]any{}, &checked)
	if memory.Hash(applied) != memory.Hash(replayed) || memory.Hash(after) != memory.Hash(checked) {
		t.Fatal("retry duplicated the trip or person")
	}
	for _, tc := range []struct {
		name, occurredAt, validFrom, validTo string
	}{
		{"missing date", "", "", ""},
		{"fact start", "2026-10-10", "2026-10-10", ""},
		{"fact end", "2026-10-10", "", "2026-10-12"},
		{"relative date", "yesterday", "", ""},
		{"date range", "2026-10-10/2026-10-12", "", ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var invalid memory.ChangeSet
			if err := json.Unmarshal(raw, &invalid); err != nil {
				t.Fatal(err)
			}
			invalid.Changes[0].Name = "Invalid trip participant"
			content := invalid.Changes[1].Memory
			content.OccurredAt, content.ValidFrom, content.ValidTo = tc.occurredAt, tc.validFrom, tc.validTo
			var failure struct {
				Error string `json:"error"`
			}
			if call(t, "plan_graph_changes", invalid, &failure) || failure.Error != "INVALID_DATE" {
				t.Fatalf("invalid event date was accepted or misreported: %+v", failure)
			}
			var candidates memory.EntityPage
			succeed(t, "search_entities", memory.EntityQuery{Name: invalid.Changes[0].Name}, &candidates)
			succeed(t, "get_graph_overview", map[string]any{}, &checked)
			if len(candidates.Items) != 0 || memory.Hash(after) != memory.Hash(checked) {
				t.Fatal("invalid trip left partial business objects")
			}
		})
	}
}
