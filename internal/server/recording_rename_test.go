package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"personal-memory/internal/memory"
	"strings"
	"testing"
	"time"
)

func TestCanonicalRenameThroughMCPAndGraphUI(t *testing.T) {
	for _, transport := range []string{"mcp", "graph-web"} {
		t.Run(transport, func(t *testing.T) {
			c, h, key, store, _ := graphHandler(t)
			ctx := context.Background()
			source := memory.Source{OriginalText: "Fictional evidence about Élodie and her acquaintance."}
			create := func(name string) memory.Entity {
				t.Helper()
				e, err := createEntity(ctx, store, c.Subject, memory.DomainNewEntity{Name: name, Kind: "person"}, source)
				if err != nil {
					t.Fatal(err)
				}
				return e
			}
			person, homonym, peer := create("Élodie fictive"), create("Élodie fictive"), create("Bob fictif")
			_, err := defineType(ctx, store, c.Subject, memory.GraphType{Category: "relation", Name: "KNOWS", Description: "Fictional acquaintance", SubjectKinds: []string{"person"}, ObjectKinds: []string{"person"}}, source)
			if err != nil {
				t.Fatal(err)
			}
			assertions := []memory.Assertion{}
			for _, endpoints := range [][3]string{{person.ID, peer.ID, peer.ID}, {peer.ID, person.ID, peer.ID}, {peer.ID, peer.ID, person.ID}} {
				a, err := store.RememberAssertion(ctx, c.Subject, memory.AssertionWrite{RequestKey: memory.UUID(), Kind: "relation", Type: "KNOWS", SubjectID: endpoints[0], ObjectID: endpoints[1], ContextID: endpoints[2], PeriodLabel: "2026-2027", Source: source})
				if err != nil {
					t.Fatal(err)
				}
				assertions = append(assertions, a)
			}
			// A retained narrative is evidence, not a generated label. Renaming
			// the linked person must not rewrite its text or factual history.
			m, err := store.Remember(ctx, c.Subject, "fact", memory.Write{RequestKey: memory.UUID(), Text: "Élodie fictive se souvient d'une conversation difficile.", Entities: []memory.Entity{{ID: person.ID, Name: person.Name, Kind: person.Kind, Role: "subject"}}, Source: source})
			if err != nil {
				t.Fatal(err)
			}
			input := memory.EntityUpdate{RequestKey: memory.UUID(), ID: person.ID, ExpectedVersion: person.Version, GivenNames: testGivenNames("Élodie corrigée"), Source: memory.Source{OriginalText: "Fictional spelling correction only."}}
			if transport == "mcp" {
				update := memory.DomainEntityUpdate{RequestKey: input.RequestKey, ID: input.ID, ExpectedVersion: input.ExpectedVersion, GivenNames: input.GivenNames, Source: input.Source}
				r := rpc(t, h, signed(t, key, c, "memory:write", nil), "tools/call", map[string]any{"name": "update_entity", "arguments": update})
				var body struct {
					Result struct {
						IsError bool                 `json:"isError"`
						Data    memory.DomainReceipt `json:"structuredContent"`
					} `json:"result"`
				}
				if err := json.Unmarshal(r.Body.Bytes(), &body); err != nil || r.Code != 200 || body.Result.IsError || len(body.Result.Data.Objects) != 1 || body.Result.Data.Objects[0].ID != person.ID || body.Result.Data.Objects[0].Version != person.Version+1 {
					t.Fatal("MCP rename failed", r.Body)
				}
			} else {
				c.WebWriteEnabled = true
				web := newGraphWeb(c, store, nil)
				cookie := &http.Cookie{Name: graphSessionCookie, Value: strings.Repeat("w", 43)}
				web.sessions[cookie.Value] = graphSession{expires: time.Now().Add(time.Hour), canWrite: true}
				raw, _ := json.Marshal(input)
				r := httptest.NewRequest(http.MethodPost, c.Origin+"/graph/api/write/entity", bytes.NewReader(raw))
				r.Header.Set("Content-Type", "application/json")
				r.Header.Set("Origin", c.Origin)
				r.AddCookie(cookie)
				out := httptest.NewRecorder()
				web.ServeHTTP(out, r)
				if out.Code != 200 {
					t.Fatal("graph UI rename failed", out.Code, out.Body)
				}
			}
			profile, err := store.EntityProfile(ctx, c.Subject, memory.EntityProfileQuery{Name: (*input.GivenNames)[0]})
			if err != nil || profile.Entity.ID != person.ID || profile.Assertions == nil || len(profile.Assertions.Items) != 3 {
				t.Fatal("renamed identity lost its subject/object/context references", err)
			}
			other, err := store.EntityProfile(ctx, c.Subject, memory.EntityProfileQuery{ID: homonym.ID})
			if err != nil || other.Entity.Name != homonym.Name || other.Entity.Version != homonym.Version {
				t.Fatal("rename modified a homonym", err)
			}
			peerProfile, err := store.EntityProfile(ctx, c.Subject, memory.EntityProfileQuery{ID: peer.ID})
			if err != nil {
				t.Fatal(err)
			}
			found := false
			for _, label := range peerProfile.RelatedEntities {
				if label.ID == person.ID {
					found = label.Name == (*input.GivenNames)[0]
				}
			}
			if !found {
				t.Fatal("related profile returned a stale canonical name")
			}
			for _, original := range assertions {
				current, err := store.GetAssertion(ctx, c.Subject, original.ID)
				if err != nil || memory.Hash(current.Assertion) != memory.Hash(original) || len(current.History) != 0 {
					t.Fatal("identity rename rewrote an assertion or its evidence", err)
				}
			}
			current, err := storedMemory(ctx, store, c.Subject, m.ID)
			if err != nil || current.Memory.Text != m.Text || current.Memory.Source != source || current.Memory.ChangeSource != nil || current.Memory.Version != m.Version || len(current.History) != 0 || len(current.Memory.Entities) != 1 || current.Memory.Entities[0].Name != (*input.GivenNames)[0] {
				t.Fatal("rename rewrote narrative evidence or left a stale structured label", err)
			}
		})
	}
}
