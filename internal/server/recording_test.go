package server

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"personal-memory/internal/memory"
	"regexp"
	"strings"
	"testing"
)

// Initialization must not suggest tools or batch actions the selected backend
// does not advertise. Behavioral tests below exercise the recording effects.
func TestRecordingInstructionsMatchAdvertisedCapabilities(t *testing.T) {
	for _, backend := range []string{"legacy", "sqlite"} {
		t.Run(backend, func(t *testing.T) {
			c, h, key, _ := fixture(t)
			if backend == "sqlite" {
				c, h, key, _, _ = graphHandler(t)
			}
			token := signed(t, key, c, "memory:read", nil)
			init := rpc(t, h, token, "initialize", map[string]any{"protocolVersion": "2025-11-25", "capabilities": map[string]any{}, "clientInfo": map[string]any{"name": "recording-test", "version": "1"}})
			var initialized struct {
				Result struct {
					Instructions string `json:"instructions"`
				} `json:"result"`
			}
			if err := json.Unmarshal(init.Body.Bytes(), &initialized); err != nil || initialized.Result.Instructions == "" {
				t.Fatal("missing initialization workflow", init.Body)
			}
			listed := rpc(t, h, token, "tools/list", map[string]any{})
			var catalog struct {
				Result struct {
					Tools []struct {
						Name        string         `json:"name"`
						InputSchema map[string]any `json:"inputSchema"`
					} `json:"tools"`
				} `json:"result"`
			}
			if err := json.Unmarshal(listed.Body.Bytes(), &catalog); err != nil || len(catalog.Result.Tools) == 0 {
				t.Fatal("missing catalog", listed.Body)
			}
			available := map[string]bool{}
			fields := map[string]bool{}
			var collectFields func(any)
			collectFields = func(value any) {
				switch v := value.(type) {
				case map[string]any:
					if properties, ok := v["properties"].(map[string]any); ok {
						for name := range properties {
							fields[name] = true
						}
					}
					for _, child := range v {
						collectFields(child)
					}
				case []any:
					for _, child := range v {
						collectFields(child)
					}
				}
			}
			for _, tool := range catalog.Result.Tools {
				available[tool.Name] = true
				collectFields(tool.InputSchema)
			}
			if available["plan_graph_changes"] {
				for action := range memory.ActionFields {
					available[action] = true
				}
			}
			names := regexp.MustCompile(`\b(?:remember|search|get|plan|apply|begin|stage|commit|cancel|define|revise|update|create|delete)_[a-z_]+\b`)
			for _, name := range names.FindAllString(initialized.Result.Instructions, -1) {
				// Fields such as plan_id share a verb prefix with tools.
				if !available[name] && !fields[name] {
					t.Errorf("workflow references unavailable capability %s", name)
				}
			}
		})
	}
}

// Exercise the published example through the same HTTP/schema/auth boundary as
// a client. This validates the workflow, not whether an LLM follows instructions.
func TestRecordingWorkflowExample(t *testing.T) {
	for _, tc := range []struct {
		name, file string
		memories   int
	}{
		{"structured only", "recording-batch.json", 0},
		{"complementary narrative", "recording-mixed-batch.json", 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			c, h, key, store, logs := graphHandler(t)
			token := signed(t, key, c, "memory:admin", nil)
			call := func(name string, args any, out any) bool {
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
					t.Fatalf("%s: %v", name, err)
				}
				return !body.Result.IsError
			}
			succeed := func(name string, args any, out any) {
				t.Helper()
				if !call(name, args, out) {
					t.Fatalf("%s failed: %s", name, memory.JSON(out))
				}
			}

			setup := memory.Source{OriginalText: "Fictional setup: Élodie, alias Lolo fictive, was a club member in 2025-2026."}
			ctx := context.Background()
			seed := func(e memory.DomainNewEntity) memory.Entity {
				t.Helper()
				out, err := createEntity(ctx, store, c.Subject, e, setup)
				if err != nil {
					t.Fatal(err)
				}
				return out
			}
			person := seed(memory.DomainNewEntity{Name: "Élodie fictive", Kind: "person", Aliases: []string{"Lolo fictive"}})
			oldClub := seed(memory.DomainNewEntity{Name: "Ancien club fictif", Kind: "organization"})
			typ, err := defineType(ctx, store, c.Subject, memory.GraphType{Category: "relation", Name: "MEMBER_OF", Description: "Adhésion à un club", SubjectKinds: []string{"person"}, ObjectKinds: []string{"organization"}}, setup)
			if err != nil {
				t.Fatal(err)
			}
			var oldAssertion memory.Assertion
			succeed("remember_graph_assertion", memory.AssertionWrite{RequestKey: memory.UUID(), Kind: "relation", Type: typ.Name, SubjectID: person.ID, ObjectID: oldClub.ID, PeriodLabel: "2025-2026", Source: setup}, &oldAssertion)

			var resolved memory.EntityDetail
			succeed("get_entity", map[string]any{"name": "LOLO FICTIVE"}, &resolved)
			if resolved.Entity.ID != person.ID {
				t.Fatal("alias selected a different identity")
			}
			var candidates memory.EntityPage
			succeed("search_entities", memory.EntityQuery{Name: "Club fictif Atlas"}, &candidates)
			if len(candidates.Items) != 0 {
				t.Fatal("fixture club should be new")
			}
			var schema memory.SchemaPage
			succeed("get_graph_schema", memory.SchemaQuery{Category: "relation"}, &schema)
			if len(schema.Items) != 1 || schema.Items[0].Name != typ.Name {
				t.Fatal("existing relation type was not found")
			}

			raw, err := os.ReadFile("../../docs/examples/" + tc.file)
			if err != nil {
				t.Fatal(err)
			}
			// As in a real client, substitute the example's fictitious ID with the
			// identity actually resolved above; never invent an existing UUID.
			raw = bytes.ReplaceAll(raw, []byte("11111111-1111-4111-8111-111111111111"), []byte(resolved.Entity.ID))
			var batch memory.ChangeSet
			if err = json.Unmarshal(raw, &batch); err != nil {
				t.Fatal(err)
			}
			var before, planned memory.GraphOverview
			succeed("get_graph_overview", map[string]any{}, &before)
			var preview memory.GraphPreview
			succeed("plan_graph_changes", batch, &preview)
			succeed("get_graph_overview", map[string]any{}, &planned)
			if memory.Hash(before) != memory.Hash(planned) || len(preview.Actions) != len(batch.Changes) || preview.Impact.Permanent {
				t.Fatal("preview published business objects or altered the recording scope")
			}

			request := memory.ApplyGraphPlan{PlanID: preview.PlanID, RequestKey: memory.UUID()}
			var applied, replayed memory.GraphApplied
			succeed("apply_graph_changes", request, &applied)
			var profile memory.EntityDetail
			succeed("get_entity", map[string]any{"id": person.ID}, &profile)
			if len(profile.Memories.Items) != tc.memories || profile.Assertions == nil || len(profile.Assertions.Items) != 2 {
				t.Fatal("recording added a paraphrase or lost the requested narrative/memberships")
			}
			var club memory.EntityDetail
			succeed("get_entity", map[string]any{"name": "Club fictif Atlas"}, &club)
			if tc.memories > 0 {
				record := profile.Memories.Items[0]
				if record.Source != batch.Source || record.Text != batch.Changes[1].Memory.Text || len(record.Entities) != 2 || record.ValidFrom != "" || record.ValidTo != "" {
					t.Fatal("recording changed the evidence or invented validity dates")
				}
				linked := map[string]bool{}
				for _, link := range record.Entities {
					if (link.ID == person.ID && (link.Name != person.Name || link.Kind != person.Kind)) ||
						(link.ID == club.Entity.ID && (link.Name != club.Entity.Name || link.Kind != club.Entity.Kind)) ||
						(link.ID != person.ID && link.ID != club.Entity.ID) || linked[link.ID] || link.Role != "subject" {
						t.Fatal("batch did not fill canonical labels for ID-only links")
					}
					linked[link.ID] = true
				}
			}
			oldSeen, newSeen := false, false
			for _, assertion := range profile.Assertions.Items {
				if assertion.ID == oldAssertion.ID {
					oldSeen = true
					if memory.Hash(assertion) != memory.Hash(oldAssertion) {
						t.Fatal("recording a new season rewrote the previous one")
					}
				} else if assertion.SubjectID != person.ID || assertion.ObjectID != club.Entity.ID || assertion.PeriodLabel != "2026-2027" || assertion.Source != batch.Source || assertion.ValidFrom != "" || assertion.ValidTo != "" {
					t.Fatal("new assertion lost the original source, endpoints or named season")
				} else {
					newSeen = true
				}
			}
			if !oldSeen || !newSeen {
				t.Fatal("recording did not preserve both distinct seasons")
			}
			var after, afterReplay memory.GraphOverview
			succeed("get_graph_overview", map[string]any{}, &after)
			succeed("apply_graph_changes", request, &replayed)
			succeed("get_graph_overview", map[string]any{}, &afterReplay)
			if memory.Hash(applied) != memory.Hash(replayed) || memory.Hash(after) != memory.Hash(afterReplay) {
				t.Fatal("retry created duplicates instead of returning the original receipt")
			}
			succeed("search_entities", memory.EntityQuery{Kind: "person"}, &candidates)
			if len(candidates.Items) != 1 || candidates.Items[0].ID != person.ID {
				t.Fatal("recording created a duplicate person")
			}
			succeed("get_graph_schema", memory.SchemaQuery{Category: "relation"}, &schema)
			if len(schema.Items) != 1 || schema.Items[0].Version != typ.Version {
				t.Fatal("recording duplicated or revised the existing type")
			}

			// A malformed relation after an identity creation must leave no partial
			// identity behind, even though the engine has already executed that action.
			invalid := memory.ChangeSet{Source: batch.Source, Changes: []memory.GraphChange{
				{Action: "create_entity", Ref: "invalid_club", Name: "Club fictif rollback", Kind: "organization"},
				{Action: "create_assertion", Assertion: &memory.AssertionContent{Kind: "relation", Type: typ.Name, SubjectID: person.ID, ObjectID: person.ID}},
			}}
			var failure map[string]any
			if call("plan_graph_changes", invalid, &failure) {
				t.Fatal("relation with an incompatible endpoint was accepted")
			}
			succeed("search_entities", memory.EntityQuery{Name: "Club fictif rollback"}, &candidates)
			planned = memory.GraphOverview{}
			succeed("get_graph_overview", map[string]any{}, &planned)
			if len(candidates.Items) != 0 || memory.Hash(after) != memory.Hash(planned) {
				t.Fatal("failed recording left partial business objects")
			}
			if strings.Contains(logs.String(), batch.Source.OriginalText) || strings.Contains(logs.String(), token) {
				t.Fatal("recording source or token leaked into logs")
			}
		})
	}
}
