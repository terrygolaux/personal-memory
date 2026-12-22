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

func TestBrowserQualityPrivateReadOnlyAndStrictQueries(t *testing.T) {
	c, b, _ := graphFixture(t)
	store, err := memory.OpenSQLite(filepath.Join(t.TempDir(), "quality.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close(context.Background())
	ctx := context.Background()
	if err = store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	b.store = store
	for _, owner := range []string{c.Subject, "foreign"} {
		if _, err = createEntity(ctx, store, owner, memory.DomainNewEntity{Name: "Fictional identity", Kind: "person"}, memory.Source{OriginalText: "Fictional source"}); err != nil {
			t.Fatal(err)
		}
	}
	cookie := &http.Cookie{Name: graphSessionCookie, Value: strings.Repeat("q", 43)}
	b.sessions[cookie.Value] = graphSession{expires: time.Now().Add(time.Hour)}
	if got := graphRequest(b, "GET", "/graph/api/quality"); got.Code != 401 {
		t.Fatal("anonymous access", got.Code)
	}
	got := graphRequest(b, "GET", "/graph/api/quality?category=isolated&limit=1", cookie)
	var page memory.QualityPage
	if err = json.Unmarshal(got.Body.Bytes(), &page); err != nil || got.Code != 200 || len(page.Items) != 1 || page.Counts["isolated"] != 1 || page.Counts["source"] != 0 {
		t.Fatal(got.Code, got.Body, err)
	}
	for _, q := range []string{"category=nope", "limit=0", "limit=51", "limit=nan", "category=source&category=isolated", "extra=1", "cursor=!"} {
		if out := graphRequest(b, "GET", "/graph/api/quality?"+q, cookie); out.Code != 400 {
			t.Fatal("invalid query accepted", q, out.Code)
		}
	}
	if out := graphRequest(b, "POST", "/graph/api/quality", cookie); out.Code < 400 {
		t.Fatal("write accepted", out.Code)
	}
}
