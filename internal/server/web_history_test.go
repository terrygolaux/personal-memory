package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"path/filepath"
	"personal-memory/internal/memory"
	"strings"
	"testing"
	"time"
)

func TestGraphBrowserHistoryOwnerPaginationAndProvenance(t *testing.T) {
	c, b, _ := graphFixture(t)
	store, err := memory.OpenSQLite(filepath.Join(t.TempDir(), "history.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close(context.Background())
	ctx := context.Background()
	if err = store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	b.store = store
	original := memory.Source{OriginalText: "Fictional original spelling", Client: "fixture"}
	e, err := createEntity(ctx, store, c.Subject, memory.DomainNewEntity{Name: "Alice typo fictive", Kind: "person"}, original)
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"Alice fictive", "Alice Fictive"} {
		aliases := []string{"Alicia fictive"}
		e, err = store.UpdateEntity(ctx, c.Subject, memory.EntityUpdate{RequestKey: memory.UUID(), ID: e.ID, ExpectedVersion: e.Version, GivenNames: testGivenNames(name), Aliases: &aliases, Source: memory.Source{OriginalText: "Fictional correction: " + name, Client: "graph-web"}})
		if err != nil {
			t.Fatal(err)
		}
	}
	foreign, err := createEntity(ctx, store, "foreign-owner", memory.DomainNewEntity{Name: "Foreign fictive", Kind: "person"}, original)
	if err != nil {
		t.Fatal(err)
	}
	cookie := &http.Cookie{Name: graphSessionCookie, Value: strings.Repeat("h", 43)}
	b.sessions[cookie.Value] = graphSession{expires: time.Now().Add(time.Hour)}
	path := "/graph/api/history?category=entity&id=" + e.ID + "&limit=1"
	if got := graphRequest(b, "GET", path); got.Code != 401 {
		t.Fatal("anonymous history", got.Code)
	}
	got := graphRequest(b, "GET", path, cookie)
	if got.Code != 200 {
		t.Fatal(got.Code, got.Body)
	}
	var page struct {
		Items   []memory.HistoryEntry `json:"items"`
		Current memory.Entity         `json:"current"`
		Next    int64                 `json:"next_before_version"`
	}
	if err = json.Unmarshal(got.Body.Bytes(), &page); err != nil {
		t.Fatal(err)
	}
	if page.Current.Name != e.Name || page.Current.Version != 3 || len(page.Items) != 1 || page.Items[0].Version != 2 || page.Next != 2 {
		t.Fatal("incoherent current/history/page", page)
	}
	if page.Items[0].CorrectionSource == nil || page.Items[0].CorrectionSource.OriginalText != "Fictional correction: Alice Fictive" {
		t.Fatal("wrong transition provenance", page.Items)
	}
	if _, err = time.Parse(time.RFC3339Nano, page.Items[0].ChangedAt); err != nil {
		t.Fatal("missing audit date", err)
	}
	page.Next = 0
	got = graphRequest(b, "GET", path+"&before_version=2", cookie)
	if err = json.Unmarshal(got.Body.Bytes(), &page); err != nil || got.Code != 200 || len(page.Items) != 1 || page.Items[0].Version != 1 || page.Next != 0 {
		t.Fatal("older history", got.Code, got.Body, err)
	}
	if page.Items[0].CorrectionSource.OriginalText != "Fictional correction: Alice fictive" {
		t.Fatal("wrong older provenance")
	}
	for _, suffix := range []string{"&before_version=-1", "&before_version=no", "&limit=51", "&extra=1", "&id=" + e.ID} {
		if out := graphRequest(b, "GET", path+suffix, cookie); out.Code != 400 {
			t.Fatal("invalid query", suffix, out.Code)
		}
	}
	for _, q := range []url.Values{{"category": {"type"}, "id": {e.ID}}, {"category": {"entity"}, "id": {"bad"}}} {
		if out := graphRequest(b, "GET", "/graph/api/history?"+q.Encode(), cookie); out.Code != 400 {
			t.Fatal("invalid category/id", out.Code)
		}
	}
	if out := graphRequest(b, "GET", "/graph/api/history?category=entity&id="+foreign.ID, cookie); out.Code != 404 {
		t.Fatal("foreign history disclosed", out.Code)
	}
}

func TestGraphHistoryBrowserPreservesLargeAttributeNumbers(t *testing.T) {
	page := memory.HistoryPage{Current: memory.Assertion{Kind: "attribute", Value: json.Number("9007199254740995")}, Items: []memory.HistoryEntry{{Version: 1, Payload: map[string]any{"kind": "attribute", "value": json.Number("9007199254740993")}}}}
	raw, err := json.Marshal(graphHistoryPage(page, "assertion"))
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		Current struct {
			Display string `json:"value_display"`
		}
		Items []struct {
			Payload struct {
				Display string `json:"value_display"`
			}
		}
	}
	if err = json.Unmarshal(raw, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Current.Display != "9007199254740995" || decoded.Items[0].Payload.Display != "9007199254740993" {
		t.Fatal("browser precision lost", string(raw))
	}
}
