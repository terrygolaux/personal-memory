package server

import (
	"context"
	"encoding/json"
	"net/http"
	"path/filepath"
	"personal-memory/internal/memory"
	"strings"
	"testing"
	"time"
)

func TestBrowserSidebarOrderAndRemovedListAPI(t *testing.T) {
	c, b, _ := graphFixture(t)
	ctx := context.Background()
	store, err := memory.OpenSQLite(filepath.Join(t.TempDir(), "search.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close(ctx)
	if err = store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	b.store = store
	for _, owner := range []string{c.Subject, "foreign"} {
		if _, err = createEntity(ctx, store, owner, memory.DomainNewEntity{Name: "Fictional identity", Kind: "person"}, memory.Source{OriginalText: "Fictional source"}); err != nil {
			t.Fatal(err)
		}
	}
	cookie := &http.Cookie{Name: graphSessionCookie, Value: strings.Repeat("s", 43)}
	b.sessions[cookie.Value] = graphSession{expires: time.Now().Add(time.Hour)}
	path := "/graph/api/entities?sort=created-desc&limit=1"
	if got := graphRequest(b, "GET", path); got.Code != 401 {
		t.Fatal("anonymous access", got.Code)
	}
	got := graphRequest(b, "GET", path, cookie)
	var page memory.EntitySearchPage
	if err = json.Unmarshal(got.Body.Bytes(), &page); err != nil || got.Code != 200 || len(page.Items) != 1 || page.NextCursor != "" || page.CreationDates[page.Items[0].ID] == "" {
		t.Fatal(got.Code, got.Body, err)
	}
	for _, tc := range []struct {
		query string
		count int
	}{{"q=iden&sort=relevance", 1}, {"q=iden&sort=name", 1}, {"q=iden", 0}, {"sort=activity-desc", 1}} {
		got := graphRequest(b, "GET", "/graph/api/entities?"+tc.query, cookie)
		var page memory.EntitySearchPage
		if err := json.Unmarshal(got.Body.Bytes(), &page); err != nil || got.Code != 200 || len(page.Items) != tc.count {
			t.Fatal(tc.query, got.Code, got.Body, err)
		}
	}
	for _, q := range []string{"sort=bad", "sort=name&sort=created-desc", "sort=created-desc&extra=1"} {
		if out := graphRequest(b, "GET", "/graph/api/entities?"+q, cookie); out.Code != 400 {
			t.Fatal(q, out.Code)
		}
	}
	if out := graphRequest(b, "GET", "/graph/api/entity-dates?ids="+page.Items[0].ID, cookie); out.Code != 404 {
		t.Fatal("old list API remains", out.Code)
	}
}
