package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"personal-memory/internal/memory"
)

func TestJournalCreationWithoutIdentityKeepsWriteGuards(t *testing.T) {
	c, b, _ := graphFixture(t)
	ctx := context.Background()
	store, err := memory.OpenSQLite(filepath.Join(t.TempDir(), "journal-create.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close(ctx) })
	if err = store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	b.store = store
	writeCookie := &http.Cookie{Name: graphSessionCookie, Value: strings.Repeat("w", 43)}
	readCookie := &http.Cookie{Name: graphSessionCookie, Value: strings.Repeat("r", 43)}
	b.sessions[writeCookie.Value] = graphSession{expires: time.Now().Add(time.Hour), canWrite: true}
	b.sessions[readCookie.Value] = graphSession{expires: time.Now().Add(time.Hour)}
	post := func(kind string, input memory.Write, cookie *http.Cookie, origin string) *httptest.ResponseRecorder {
		t.Helper()
		data, _ := json.Marshal(map[string]any{"kind": kind, "memory": input})
		r := httptest.NewRequest("POST", c.Origin+"/graph/api/write/memory", bytes.NewReader(data))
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
	input := memory.Write{RequestKey: memory.UUID(), Text: "Souvenir fictif sans identité", OccurredAt: "2026-11-05", Source: memory.Source{OriginalText: "Texte original fictif", Client: "untrusted-client"}}
	if out := post("event", input, writeCookie, c.Origin); out.Code != 403 {
		t.Fatal("write opt-in bypassed", out.Code)
	}
	b.c.WebWriteEnabled = true
	for _, tc := range []struct {
		cookie *http.Cookie
		origin string
		status int
	}{{nil, c.Origin, 401}, {readCookie, c.Origin, 403}, {writeCookie, "", 403}, {writeCookie, "https://foreign.example", 403}} {
		if out := post("event", input, tc.cookie, tc.origin); out.Code != tc.status {
			t.Fatal("write guard", out.Code, tc.status)
		}
	}
	for _, kind := range []string{"event", "fact", "decision"} {
		input.RequestKey = memory.UUID()
		var id string
		for retry := 0; retry < 2; retry++ {
			out := post(kind, input, writeCookie, c.Origin)
			var record memory.Record
			if out.Code != 200 || json.Unmarshal(out.Body.Bytes(), &record) != nil {
				t.Fatal("creation", kind, out.Code, out.Body)
			}
			if record.Kind != kind || record.OccurredAt != input.OccurredAt || len(record.Entities) != 0 || record.Source.OriginalText != input.Source.OriginalText || record.Source.Client != "graph-web" || record.Version != 1 {
				t.Fatal("record changed", record)
			}
			if retry == 0 {
				id = record.ID
			} else if id != record.ID {
				t.Fatal("retry created a duplicate")
			}
		}
	}
	page, err := store.Journal(ctx, c.Subject, memory.JournalQuery{Period: "2026-11", Focus: "2026-11-05"})
	if err != nil || page.Total != 3 || len(page.Items) != 3 {
		t.Fatal("created memories missing from journal", page, err)
	}
	foreign, err := createEntity(ctx, store, "foreign", memory.DomainNewEntity{Name: "Identité étrangère fictive", Kind: "person"}, memory.Source{OriginalText: "Source fictive"})
	if err != nil {
		t.Fatal(err)
	}
	for _, entities := range [][]memory.Entity{
		{{Name: "Nouvelle identité interdite", Kind: "person", Role: "subject"}},
		{{ID: foreign.ID, Name: foreign.Name, Kind: foreign.Kind, Role: "participant"}},
	} {
		input.RequestKey = memory.UUID()
		input.Entities = entities
		if out := post("event", input, writeCookie, c.Origin); out.Code < 400 || out.Code >= 500 {
			t.Fatal("unverified identity accepted", out.Code, out.Body)
		}
	}
	input.Entities = nil
	input.RequestKey = memory.UUID()
	input.OccurredAt = "2026-02-30"
	if out := post("event", input, writeCookie, c.Origin); out.Code != 400 {
		t.Fatal("impossible date accepted", out.Code)
	}
	page, err = store.Journal(ctx, c.Subject, memory.JournalQuery{})
	if err != nil || page.Total != 3 {
		t.Fatal("rejected writes changed the journal", page, err)
	}
}
