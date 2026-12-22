package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"personal-memory/internal/memory"
	"strings"
	"testing"
	"time"
)

func TestJournalTextCorrectionPreservesEvidenceAndRejectsOtherFields(t *testing.T) {
	c, b, _ := graphFixture(t)
	ctx := context.Background()
	store, err := memory.OpenSQLite(filepath.Join(t.TempDir(), "journal-edit.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close(ctx) })
	if err = store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	b.store = store
	person, err := createEntity(ctx, store, c.Subject, memory.DomainNewEntity{Name: "Personne fictive", Kind: "person"}, memory.Source{OriginalText: "Identité fictive"})
	if err != nil {
		t.Fatal(err)
	}
	writeCookie := &http.Cookie{Name: graphSessionCookie, Value: strings.Repeat("e", 43)}
	readCookie := &http.Cookie{Name: graphSessionCookie, Value: strings.Repeat("r", 43)}
	b.sessions[writeCookie.Value] = graphSession{expires: time.Now().Add(time.Hour), canWrite: true}
	b.sessions[readCookie.Value] = graphSession{expires: time.Now().Add(time.Hour)}
	post := func(value any, cookie *http.Cookie, origin string) *httptest.ResponseRecorder {
		t.Helper()
		data, _ := json.Marshal(value)
		r := httptest.NewRequest("POST", c.Origin+"/graph/api/write/memory/revise", bytes.NewReader(data))
		r.Header.Set("Content-Type", "application/json")
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if cookie != nil {
			r.AddCookie(cookie)
		}
		out := httptest.NewRecorder()
		b.ServeHTTP(out, r)
		return out
	}
	for _, kind := range []string{"fact", "event", "decision"} {
		t.Run(kind, func(t *testing.T) {
			source := memory.Source{OriginalText: "Source originale fictive", Client: "fixture"}
			w := memory.Write{RequestKey: memory.UUID(), Text: "Texte initial fictif", OccurredAt: "2026-11", Entities: []memory.Entity{{ID: person.ID, Name: person.Name, Kind: person.Kind, Role: "participant"}}, Source: source}
			if kind != "event" {
				w.ValidFrom, w.ValidTo = "2027", "2028"
			}
			original, err := store.Remember(ctx, c.Subject, kind, w)
			if err != nil {
				t.Fatal(err)
			}
			input := map[string]any{"request_key": memory.UUID(), "id": original.ID, "expected_version": 1, "text": "  Texte corrigé fictif\navec sa nuance.  "}
			if kind == "fact" {
				if out := post(input, writeCookie, c.Origin); out.Code != 403 {
					t.Fatal("write opt-in bypassed", out.Code)
				}
				b.c.WebWriteEnabled = true
			}
			for _, test := range []struct {
				cookie *http.Cookie
				origin string
				want   int
			}{{nil, c.Origin, 401}, {readCookie, c.Origin, 403}, {writeCookie, "", 403}, {writeCookie, "https://evil.test", 403}} {
				if out := post(input, test.cookie, test.origin); out.Code != test.want {
					t.Fatalf("authorization %d != %d", out.Code, test.want)
				}
			}
			for _, field := range []string{"occurred_at", "valid_from", "valid_to", "entities", "status", "kind", "source", "change_source"} {
				bad := map[string]any{}
				for key, value := range input {
					bad[key] = value
				}
				bad[field] = "forbidden"
				if out := post(bad, writeCookie, c.Origin); out.Code != 400 {
					t.Fatal("extra field accepted", field, out.Code)
				}
			}
			for _, text := range []string{"", "   ", strings.Repeat("a", 4097), strings.Repeat("é", 2049), "a\x00b"} {
				bad := map[string]any{}
				for key, value := range input {
					bad[key] = value
				}
				bad["text"] = text
				if out := post(bad, writeCookie, c.Origin); out.Code != 400 {
					t.Fatal("invalid text accepted", out.Code)
				}
			}
			for attempt := 0; attempt < 2; attempt++ {
				out := post(input, writeCookie, c.Origin)
				var saved memory.Record
				if out.Code != 200 || json.Unmarshal(out.Body.Bytes(), &saved) != nil || saved.Version != 2 {
					t.Fatal("correction or identical retry", out.Code, out.Body)
				}
			}
			detail, err := storedMemory(ctx, store, c.Subject, original.ID)
			if err != nil {
				t.Fatal(err)
			}
			saved := detail.Memory
			if saved.Text != strings.TrimSpace(input["text"].(string)) || saved.Kind != kind || saved.OccurredAt != original.OccurredAt || saved.ValidFrom != original.ValidFrom || saved.ValidTo != original.ValidTo || saved.CreatedAt != original.CreatedAt || memory.JSON(saved.Entities) != memory.JSON(original.Entities) || saved.Source != source {
				t.Fatal("text correction changed unrelated data", saved)
			}
			if saved.ChangeSource == nil || saved.ChangeSource.OriginalText != input["text"] || saved.ChangeSource.Client != "graph-web" || len(detail.History) != 0 {
				t.Fatal("evidence or history lost", detail)
			}
			input["request_key"] = memory.UUID()
			input["text"] = "Stale correction"
			if out := post(input, writeCookie, c.Origin); out.Code != 409 {
				t.Fatal("concurrent correction overwritten", out.Code)
			}
		})
	}
	foreign, err := store.Remember(ctx, "another-owner", "fact", memory.Write{RequestKey: memory.UUID(), Text: "Fait étranger fictif", Source: memory.Source{OriginalText: "Source fictive"}})
	if err != nil {
		t.Fatal(err)
	}
	if out := post(map[string]any{"request_key": memory.UUID(), "id": foreign.ID, "expected_version": 1, "text": "Forbidden"}, writeCookie, c.Origin); out.Code != 404 {
		t.Fatal("foreign memory edited", out.Code)
	}
}

func TestJournalCorrectionReplacesVerifiedEntityLinks(t *testing.T) {
	c, b, _ := graphFixture(t)
	ctx := context.Background()
	store, err := memory.OpenSQLite(filepath.Join(t.TempDir(), "journal-links.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close(ctx) })
	if err = store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	b.store = store
	b.c.WebWriteEnabled = true
	cookie := &http.Cookie{Name: graphSessionCookie, Value: strings.Repeat("l", 43)}
	b.sessions[cookie.Value] = graphSession{expires: time.Now().Add(time.Hour), canWrite: true}
	entity := func(owner, name, kind string) memory.Entity {
		t.Helper()
		e, err := createEntity(ctx, store, owner, memory.DomainNewEntity{Name: name, Kind: kind}, memory.Source{OriginalText: "Identité fictive"})
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	person := entity(c.Subject, "Personne fictive", "person")
	place := entity(c.Subject, "Lieu fictif", "place")
	foreign := entity("other-owner", "Identité étrangère", "person")
	person.Role, place.Role, foreign.Role = "subject", "place", "participant"
	post := func(input any) *httptest.ResponseRecorder {
		t.Helper()
		body, _ := json.Marshal(input)
		r := httptest.NewRequest("POST", c.Origin+"/graph/api/write/memory/revise", bytes.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", c.Origin)
		r.AddCookie(cookie)
		out := httptest.NewRecorder()
		b.ServeHTTP(out, r)
		return out
	}
	for _, kind := range []string{"event", "fact", "decision"} {
		t.Run(kind, func(t *testing.T) {
			original, err := store.Remember(ctx, c.Subject, kind, memory.Write{RequestKey: memory.UUID(), Text: "Récit fictif", OccurredAt: "2026-11-17", Entities: []memory.Entity{person}, Source: memory.Source{OriginalText: "Source originale"}})
			if err != nil {
				t.Fatal(err)
			}
			request := func(links []memory.Entity, version int64) map[string]any {
				return map[string]any{"request_key": memory.UUID(), "id": original.ID, "expected_version": version, "text": original.Text, "entities": links}
			}
			invented := person
			invented.ID = memory.UUID()
			missingID := person
			missingID.ID = ""
			renamed := person
			renamed.Name = "Nom non vérifié"
			tooMany := make([]memory.Entity, 21)
			for i := range tooMany {
				tooMany[i] = person
			}
			for _, test := range []struct {
				links []memory.Entity
				want  int
			}{{[]memory.Entity{foreign}, 404}, {[]memory.Entity{invented}, 404}, {[]memory.Entity{missingID}, 400}, {[]memory.Entity{renamed}, 409}, {[]memory.Entity{person, person}, 400}, {tooMany, 400}} {
				out := post(request(test.links, 1))
				if out.Code != test.want {
					t.Fatalf("invalid links: %d != %d: %s", out.Code, test.want, out.Body)
				}
			}
			input := request([]memory.Entity{person, place}, 1)
			for i := 0; i < 2; i++ {
				out := post(input)
				if out.Code != 200 {
					t.Fatal(out.Code, out.Body)
				}
			}
			detail, err := storedMemory(ctx, store, c.Subject, original.ID)
			if err != nil {
				t.Fatal(err)
			}
			if detail.Memory.Version != 2 || len(detail.Memory.Entities) != 2 || detail.Memory.Entities[0].Role != "subject" || detail.Memory.Source != original.Source || detail.Memory.OccurredAt != original.OccurredAt || len(detail.History) != 0 {
				t.Fatalf("links/evidence/history: %+v", detail)
			}
			if out := post(request([]memory.Entity{}, 1)); out.Code != 409 {
				t.Fatal("stale link edit", out.Code, out.Body)
			}
			for _, links := range [][]memory.Entity{{place}, {}} {
				out := post(request(links, detail.Memory.Version))
				if out.Code != 200 {
					t.Fatal(out.Code, out.Body)
				}
				detail, err = storedMemory(ctx, store, c.Subject, original.ID)
				if err != nil {
					t.Fatal(err)
				}
				if len(detail.Memory.Entities) != len(links) {
					t.Fatal("removal not saved", detail.Memory.Entities)
				}
			}
		})
	}
}
