package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"path/filepath"
	"personal-memory/internal/memory"
	"strings"
	"testing"
	"time"
)

func TestGraphLoginPreservesOnlyLocalExploration(t *testing.T) {
	c, b, key := graphFixture(t)
	target := "/graph/?v=1&root=00000000-0000-4000-8000-000000000001&view=list&p.GIFT.occasion.eq=No%C3%ABl"
	target += strings.Repeat("&hide=00000000-0000-4000-8000-000000000002", 60)
	alias := graphRequest(b, "GET", "/graph?"+strings.SplitN(target, "?", 2)[1])
	if alias.Code != 308 || alias.Header().Get("Location") != target {
		t.Fatal("slash redirect lost the view", alias.Code, alias.Header())
	}
	start := graphRequest(b, "GET", "/graph/auth/login?"+url.Values{"return_to": {target}}.Encode())
	if start.Code != 302 {
		t.Fatal(start.Code, start.Body)
	}
	location, _ := url.Parse(start.Header().Get("Location"))
	state := location.Query().Get("state")
	token := signed(t, key, c, "memory:read", nil)
	b.client.Transport = graphRoundTrip(func(*http.Request) (*http.Response, error) { return graphTokenResponse(token, 60), nil })
	out := graphRequest(b, "GET", "/graph/auth/callback?state="+state+"&code=test", start.Result().Cookies()[0])
	if out.Code != 303 || out.Header().Get("Location") != target {
		t.Fatal("view lost", out.Code, out.Header())
	}
	for _, target := range []string{"https://evil.test/graph/", "//evil.test/graph/", "/graph/auth/logout", "/graph/../auth/logout", "/graph/%2e%2e/auth/logout", "/graph/?x=\nfoo", "/graph/#x", "/graph/\\evil"} {
		out = graphRequest(b, "GET", "/graph/auth/login?"+url.Values{"return_to": {target}}.Encode())
		if out.Code != 400 {
			t.Fatal("unsafe return", target, out.Code)
		}
	}
}
func TestGraphExplorationStrictPrivateRead(t *testing.T) {
	c, b, _ := graphFixture(t)
	ctx := context.Background()
	store, err := memory.OpenSQLite(filepath.Join(t.TempDir(), "view.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close(ctx)
	if err = store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	b.store = store
	e, err := createEntity(ctx, store, c.Subject, memory.DomainNewEntity{Name: "Fictional view", Kind: "person"}, memory.Source{OriginalText: "Fictional"})
	if err != nil {
		t.Fatal(err)
	}
	cookie := &http.Cookie{Name: graphSessionCookie, Value: strings.Repeat("s", 43)}
	b.sessions[cookie.Value] = graphSession{expires: time.Now().Add(time.Hour)}
	path := "/graph/api/exploration?" + url.Values{"id": {e.ID}, "filter": {"{}"}}.Encode()
	if out := graphRequest(b, "GET", path); out.Code != 401 {
		t.Fatal("anonymous", out.Code)
	}
	if out := graphRequest(b, "GET", path, cookie); out.Code != 200 {
		t.Fatal(out.Code, out.Body)
	}
	asset := graphRequest(b, "GET", "/graph/assets/graph-url.js")
	if asset.Code != 200 || !strings.HasPrefix(asset.Header().Get("Content-Type"), "text/javascript") || !strings.Contains(asset.Body.String(), "scope.GraphURL=api") {
		t.Fatal("URL codec not served", asset.Code, asset.Header())
	}
	large := memory.ExplorationFilters{}
	for i := 0; i < 300; i++ {
		large.HiddenRelations = append(large.HiddenRelations, fmt.Sprintf("TYPE_%03d", i))
	}
	encoded, _ := json.Marshal(large)
	if len(encoded) < 2048 {
		t.Fatal("fixture must exceed the ordinary parameter budget")
	}
	out := graphRequest(b, "GET", "/graph/api/exploration?"+url.Values{"id": {e.ID}, "filter": {string(encoded)}}.Encode(), cookie)
	if out.Code != 200 {
		t.Fatal("bounded large filter", out.Code, out.Body)
	}
	for _, filter := range []string{"null", "[]", "{} {}", `{"direction":"sideways"}`, `{"extra":true}`, `{"properties":[{"type":"MISSING","name":"x","op":"eq","value":"x"}]}`} {
		out := graphRequest(b, "GET", "/graph/api/exploration?"+url.Values{"id": {e.ID}, "filter": {filter}}.Encode(), cookie)
		if out.Code == 200 {
			t.Fatal("bad filter accepted", filter)
		}
	}
}

func TestGraphExplorationValidityAtInstant(t *testing.T) {
	c, b, _ := graphFixture(t)
	ctx := context.Background()
	store, err := memory.OpenSQLite(filepath.Join(t.TempDir(), "validity.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close(ctx)
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	b.store = store
	source := memory.Source{OriginalText: "Fictional contribution"}
	if _, err := defineType(ctx, store, c.Subject, memory.GraphType{Category: "relation", Name: "TEST_CONTRIBUTES", Description: "Fictional contribution", SubjectKinds: []string{"person"}, ObjectKinds: []string{"person"}}, source); err != nil {
		t.Fatal(err)
	}
	person := func(name string) memory.Entity {
		e, err := createEntity(ctx, store, c.Subject, memory.DomainNewEntity{Name: name, Kind: "person"}, source)
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	target := person("Recipient")
	for _, row := range []struct{ name, from, to string }{
		{"Past", "", "2026-12-13T17:22:16Z"},
		{"Current", "", ""},
		{"Future", "2026-12-13T17:22:18Z", ""},
	} {
		_, err := store.RememberAssertion(ctx, c.Subject, memory.AssertionWrite{
			RequestKey: memory.UUID(), Kind: "relation", Type: "TEST_CONTRIBUTES", SubjectID: person(row.name).ID,
			ObjectID: target.ID, ValidFrom: row.from, ValidTo: row.to, Source: source,
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	cookie := &http.Cookie{Name: graphSessionCookie, Value: strings.Repeat("s", 43)}
	b.sessions[cookie.Value] = graphSession{expires: time.Now().Add(time.Hour)}
	query := url.Values{"id": {target.ID}, "filter": {`{"direction":"in","relations":["TEST_CONTRIBUTES"]}`}}
	for _, test := range []struct {
		at   string
		want int
	}{
		{"2026-12-13T17:22:16.999Z", 2},
		{"2026-12-13T17:22:17.000Z", 1},
		{"2026-12-13T17:22:18.000Z", 2},
		{"", 3},
	} {
		query.Del("at")
		if test.at != "" {
			query.Set("at", test.at)
		}
		out := graphRequest(b, "GET", "/graph/api/exploration?"+query.Encode(), cookie)
		var profile graphWebProfile
		if out.Code != 200 || json.Unmarshal(out.Body.Bytes(), &profile) != nil || profile.Assertions == nil || len(profile.Assertions.Items) != test.want {
			t.Fatalf("at %q wanted %d assertions, got %d %s", test.at, test.want, out.Code, out.Body)
		}
	}
}
