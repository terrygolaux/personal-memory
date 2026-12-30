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

func TestJournalBrowserAPI(t *testing.T) {
	c, b, _ := graphFixture(t)
	store, err := memory.OpenSQLite(filepath.Join(t.TempDir(), "journal.sqlite"))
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
		tag := "Privé"
		if owner == c.Subject {
			tag = "Humour"
		}
		_, err = store.Remember(ctx, owner, "decision", memory.Write{RequestKey: memory.UUID(), Text: "Décision fictive", OccurredAt: "2026-11-14", ValidFrom: "2027", Tags: []string{tag}, Source: memory.Source{OriginalText: "Décision du 14 novembre, applicable en 2027."}})
		if err != nil {
			t.Fatal(err)
		}
	}
	cookie := &http.Cookie{Name: graphSessionCookie, Value: strings.Repeat("j", 43)}
	b.sessions[cookie.Value] = graphSession{expires: time.Now().Add(time.Hour)}
	if r := graphRequest(b, "GET", "/graph/api/journal"); r.Code != 401 {
		t.Fatal("anonymous journal", r.Code)
	}
	if r := graphRequest(b, "GET", "/graph/api/journal/tags"); r.Code != 401 {
		t.Fatal("anonymous tag suggestions", r.Code)
	}
	if r := graphRequest(b, "GET", "/graph/api/journal/tags", cookie); r.Code != 200 || strings.TrimSpace(r.Body.String()) != `["Humour"]` || r.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("tag suggestions outside session scope", r.Code, r.Body)
	}
	if r := graphRequest(b, "GET", "/graph/api/journal/tags?q=h&q=p", cookie); r.Code != 400 {
		t.Fatal("ambiguous tag query accepted", r.Code)
	}
	r := graphRequest(b, "GET", "/graph/api/journal?tag=HUMOUR&from=2026-11", cookie)
	var page memory.JournalPage
	if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &page) != nil || page.Total != 1 || len(page.Items) != 1 || page.Items[0].JournalDate != "2026-11-14" || r.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("journal scope", r.Code, r.Body)
	}
	r = graphRequest(b, "GET", "/graph/api/journal?calendar_month=2026-12", cookie)
	page = memory.JournalPage{}
	if r.Code != 200 || json.Unmarshal(r.Body.Bytes(), &page) != nil || page.Total != 1 || len(page.Items) != 1 || page.CalendarMonth != "2026-12" || len(page.Days) != 0 {
		t.Fatal("independent calendar month", r.Code, r.Body)
	}
	for _, query := range []string{"?limit=51", "?kind=assertion", "?content=other", "?q=a&q=b", "?entity_id=invented", "?from=tomorrow", "?period=2026-11&focus=2026-12-01", "?calendar_month=2026", "?calendar_month=2026-13", "?calendar_month=2026-11-01", "?cursor=foreign", "?unknown=x"} {
		if r := graphRequest(b, "GET", "/graph/api/journal"+query, cookie); r.Code != 400 {
			t.Fatal("invalid query", query, r.Code)
		}
	}
	if r := graphRequest(b, "POST", "/graph/api/journal", cookie); r.Code != 405 {
		t.Fatal("journal accepted a write", r.Code)
	}
	if r := graphRequest(b, "GET", "/graph/assets/journal.js"); r.Code != 200 || !strings.Contains(r.Body.String(), "PersonalJournal") {
		t.Fatal("journal resource unavailable", r.Code)
	}
}
