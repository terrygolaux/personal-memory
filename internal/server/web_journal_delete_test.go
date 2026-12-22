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

func TestJournalPermanentDelete(t *testing.T) {
	c, b, _ := graphFixture(t)
	ctx := context.Background()
	store, err := memory.OpenSQLite(filepath.Join(t.TempDir(), "journal.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = store.Close(ctx) })
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	b.store = store
	b.c.WebWriteEnabled = true
	source := memory.Source{OriginalText: "Source fictive"}
	person, err := createEntity(ctx, store, c.Subject, memory.DomainNewEntity{Name: "Personne fictive", Kind: "person"}, source)
	if err != nil {
		t.Fatal(err)
	}
	record, err := store.Remember(ctx, c.Subject, "fact", memory.Write{RequestKey: memory.UUID(), Text: "Souvenir fictif", Entities: []memory.Entity{person}, Source: source})
	if err != nil {
		t.Fatal(err)
	}
	record, err = store.Revise(ctx, c.Subject, memory.Revision{RequestKey: memory.UUID(), ID: record.ID, ExpectedVersion: record.Version, Text: "Souvenir fictif corrigé", Source: source})
	if err != nil {
		t.Fatal(err)
	}
	writer := &http.Cookie{Name: graphSessionCookie, Value: strings.Repeat("w", 43)}
	deleter := &http.Cookie{Name: graphSessionCookie, Value: strings.Repeat("d", 43)}
	b.sessions[writer.Value] = graphSession{expires: time.Now().Add(time.Hour), canWrite: true}
	b.sessions[deleter.Value] = graphSession{expires: time.Now().Add(time.Hour), canWrite: true, canDelete: true}
	post := func(cookie *http.Cookie, origin string, payload memory.Delete) *httptest.ResponseRecorder {
		data, _ := json.Marshal(payload)
		r := httptest.NewRequest("POST", c.Origin+"/graph/api/write/memory/delete", bytes.NewReader(data))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", origin)
		r.AddCookie(cookie)
		w := httptest.NewRecorder()
		b.ServeHTTP(w, r)
		return w
	}
	input := memory.Delete{RequestKey: memory.UUID(), ID: record.ID, ExpectedVersion: record.Version - 1}
	if response := post(writer, c.Origin, input); response.Code != 403 {
		t.Fatal("write permission alone allowed deletion", response.Code)
	}
	if response := post(deleter, "https://foreign.test", input); response.Code != 403 {
		t.Fatal("foreign origin allowed deletion", response.Code)
	}
	if response := post(deleter, c.Origin, input); response.Code != 409 {
		t.Fatal("stale version allowed deletion", response.Code, response.Body)
	}
	input.ExpectedVersion = record.Version
	for range 2 {
		response := post(deleter, c.Origin, input)
		var result memory.Deleted
		if response.Code != 200 || json.Unmarshal(response.Body.Bytes(), &result) != nil || !result.Deleted || result.ID != record.ID {
			t.Fatal("deletion or identical retry failed", response.Code, response.Body)
		}
	}
	if _, err := storedMemory(ctx, store, c.Subject, record.ID); memory.Code(err) != "NOT_FOUND" {
		t.Fatal("purged memory remains readable", err)
	}
	history := graphRequest(b, "GET", "/graph/api/history?category=memory&id="+record.ID, deleter)
	if history.Code != 404 {
		t.Fatal("history remains accessible", history.Code, history.Body)
	}
	if profile, err := store.EntityProfile(ctx, c.Subject, memory.EntityProfileQuery{ID: person.ID, Limit: 20}); err != nil || len(profile.Memories.Items) != 0 {
		t.Fatal("identity missing or still linked to the memory", err)
	}
}
