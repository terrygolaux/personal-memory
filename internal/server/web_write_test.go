package server

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"personal-memory/internal/memory"
)

func TestGraphBrowserWriteRequiresOptInAndGrantedScope(t *testing.T) {
	for _, tc := range []struct {
		enabled   bool
		scopes    string
		writable  bool
		deletable bool
	}{
		{false, "memory:read memory:write memory:delete", false, false},
		{true, "memory:read memory:delete", false, false},
		{true, "memory:read memory:write", true, false},
		{true, "memory:read memory:write memory:delete", true, true},
	} {
		c, b, key := graphFixture(t)
		b.c.WebWriteEnabled = tc.enabled
		q, binding := graphStart(t, b)
		wantScope := "memory:read"
		if tc.enabled {
			wantScope += " memory:write memory:delete"
		}
		if q.Get("scope") != wantScope {
			t.Fatal("wrong requested scope", q.Get("scope"))
		}
		token := signed(t, key, c, tc.scopes, nil)
		b.client.Transport = graphRoundTrip(func(*http.Request) (*http.Response, error) { return graphTokenResponse(token, 60), nil })
		out := graphRequest(b, "GET", "/graph/auth/callback?state="+url.QueryEscape(q.Get("state"))+"&code=fixture", binding)
		if out.Code != 303 {
			t.Fatal("login failed", out.Code, out.Body)
		}
		var session *http.Cookie
		for _, cookie := range out.Result().Cookies() {
			if cookie.Name == graphSessionCookie {
				session = cookie
			}
		}
		if session == nil {
			t.Fatal("missing session")
		}
		var result map[string]bool
		out = graphRequest(b, "GET", "/graph/api/session", session)
		if err := json.Unmarshal(out.Body.Bytes(), &result); err != nil || result["can_write"] != tc.writable || result["can_delete"] != tc.deletable {
			t.Fatal("session privilege escalation", result, err)
		}
	}
}

func TestGraphTargetedWrites(t *testing.T) {
	c, b, _ := graphFixture(t)
	path := os.Getenv("GRAPH_WEB_TEST_DB")
	if path == "" {
		path = filepath.Join(t.TempDir(), "writes.sqlite")
	} else if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("fixture output must not exist")
	}
	store, err := memory.OpenSQLite(path)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close(context.Background())
	ctx := context.Background()
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	b.store = store
	create := func(owner, name string) memory.Entity {
		t.Helper()
		e, err := createEntity(ctx, store, owner, memory.DomainNewEntity{Name: name, Kind: "person"}, memory.Source{OriginalText: "Fictional test identity"})
		if err != nil {
			t.Fatal(err)
		}
		return e
	}
	a, peer := create(c.Subject, "Recette V3 Alice"), create(c.Subject, "Recette V3 Bob")
	foreign := create("foreign-owner", "Foreign fictional identity")
	_, err = defineType(ctx, store, c.Subject, memory.GraphType{Category: "relation", Name: "KNOWS", Description: "Fictional acquaintance", SubjectKinds: []string{"person"}, ObjectKinds: []string{"person"}, Properties: map[string]memory.AssertionPropertyDefinition{"opaque_number": {Description: "Exact opaque code", ValueType: "number"}, "is_current": {Description: "Reported current situation", ValueType: "boolean"}, "contract_type": {Description: "Contract", ValueType: "string", Enum: []any{"CDI", "CDD"}}, "workload_pct": {Description: "Workload", ValueType: "number"}, "reported_on": {Description: "Report date", ValueType: "date"}}}, memory.Source{OriginalText: "Fictional test definition"})
	if err != nil {
		t.Fatal(err)
	}
	writeCookie := &http.Cookie{Name: graphSessionCookie, Value: strings.Repeat("w", 43)}
	readCookie := &http.Cookie{Name: graphSessionCookie, Value: strings.Repeat("r", 43)}
	b.sessions[writeCookie.Value] = graphSession{expires: time.Now().Add(time.Hour), canWrite: true}
	b.sessions[readCookie.Value] = graphSession{expires: time.Now().Add(time.Hour)}
	post := func(route string, value any, cookie *http.Cookie, origin string) *httptest.ResponseRecorder {
		t.Helper()
		data, _ := json.Marshal(value)
		r := httptest.NewRequest("POST", c.Origin+"/graph/api/write/"+route, bytes.NewReader(data))
		r.Header.Set("Content-Type", "application/json")
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		if cookie != nil {
			r.AddCookie(cookie)
		}
		w := httptest.NewRecorder()
		b.ServeHTTP(w, r)
		return w
	}
	update := memory.EntityUpdate{RequestKey: memory.UUID(), ID: a.ID, ExpectedVersion: a.Version, GivenNames: testGivenNames("Recette V3 Alice corrigée"), Source: memory.Source{OriginalText: "Fictional identity correction"}}
	if w := post("entity", update, writeCookie, c.Origin); w.Code != 403 {
		t.Fatal("writes enabled by default", w.Code)
	}
	b.c.WebWriteEnabled = true
	for _, tc := range []struct {
		cookie *http.Cookie
		origin string
		code   int
	}{{nil, c.Origin, 401}, {readCookie, c.Origin, 403}, {writeCookie, "", 403}, {writeCookie, "https://evil.test", 403}} {
		if w := post("entity", update, tc.cookie, tc.origin); w.Code != tc.code {
			t.Fatalf("authorization: %d != %d", w.Code, tc.code)
		}
	}
	for i := 0; i < 2; i++ {
		w := post("entity", update, writeCookie, c.Origin)
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body)
		}
		var result memory.Entity
		_ = json.Unmarshal(w.Body.Bytes(), &result)
		if result.Version != 2 {
			t.Fatal("duplicate identity revision", result.Version)
		}
		a = result
	}
	stale := update
	stale.RequestKey = memory.UUID()
	if w := post("entity", stale, writeCookie, c.Origin); w.Code != 409 {
		t.Fatal("stale identity edit accepted", w.Code)
	}
	badOwner := update
	badOwner.RequestKey = memory.UUID()
	badOwner.ID = foreign.ID
	badOwner.ExpectedVersion = foreign.Version
	if w := post("entity", badOwner, writeCookie, c.Origin); w.Code != 404 {
		t.Fatal("foreign identity edited", w.Code)
	}
	relation := memory.AssertionWrite{RequestKey: memory.UUID(), Kind: "relation", Type: "KNOWS", SubjectID: a.ID, ObjectID: peer.ID, ValidFrom: "2020", Properties: map[string]any{"opaque_number": json.Number("9007199254740993"), "is_current": false}, Source: memory.Source{OriginalText: "Fictional initial relationship"}}
	w := post("relation", relation, writeCookie, c.Origin)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	var assertion memory.Assertion
	_ = json.Unmarshal(w.Body.Bytes(), &assertion)
	key := memory.UUID()
	replacement := relation
	replacement.Properties = nil // The browser must not retransmit opaque numbers.
	replacement.RequestKey = key
	replacement.ValidTo = "2024-06"
	replacement.Source = memory.Source{OriginalText: "Fictional correction with partial date"}
	revision := memory.AssertionRevision{RequestKey: key, ID: assertion.ID, ExpectedVersion: assertion.Version, Replacement: replacement}
	for i := 0; i < 2; i++ {
		w = post("relation/revise", revision, writeCookie, c.Origin)
		if w.Code != 200 {
			t.Fatal(w.Code, w.Body)
		}
	}
	detail, err := store.GetAssertion(ctx, c.Subject, assertion.ID)
	if err != nil || detail.Assertion.Version != 2 || detail.Assertion.ValidTo != "2024-06" || len(detail.History) != 0 || detail.Assertion.Source.OriginalText != relation.Source.OriginalText || memory.JSON(detail.Assertion.Properties["opaque_number"]) != "9007199254740993" || detail.Assertion.Properties["is_current"] != false {
		t.Fatal("revision/history/precision not preserved", err)
	}
	// A subsequent correction also discards the prior receipt.
	patchValue, _ := json.Marshal(map[string]any{"is_current": true})
	_, err = store.DomainCorrect(ctx, c.Subject, memory.DomainCorrection{RequestKey: memory.UUID(), ChangeSource: memory.Source{OriginalText: "Fictional later property correction"}, Changes: []memory.DomainPatch{{Category: "assertion", ID: assertion.ID, ExpectedVersion: 2, Patch: map[string]json.RawMessage{"properties": patchValue}}}})
	if err != nil {
		t.Fatal(err)
	}
	if replay := post("relation/revise", revision, writeCookie, c.Origin); replay.Code != 400 || !strings.Contains(replay.Body.String(), "MEMORY_PURGED") {
		t.Fatal("web replay exposed a replaced receipt", replay.Code, replay.Body)
	}
	revision.RequestKey = memory.UUID()
	revision.Replacement.RequestKey = revision.RequestKey
	if w := post("relation/revise", revision, writeCookie, c.Origin); w.Code != 409 {
		t.Fatal("stale relation accepted", w.Code)
	}
	// The editor sends only changed properties. Structural edits and property
	// changes must share one version and idempotency receipt.
	propertyRevision := revision
	propertyRevision.RequestKey = memory.UUID()
	propertyRevision.Replacement.RequestKey = propertyRevision.RequestKey
	propertyRevision.ExpectedVersion = 3
	propertyRevision.Replacement.ValidTo = "2025"
	propertyRevision.Replacement.Source = memory.Source{OriginalText: "Fictional contract details correction"}
	propertyRequest := struct {
		memory.AssertionRevision
		PropertyChanges map[string]any `json:"property_changes"`
	}{propertyRevision, map[string]any{"is_current": false, "workload_pct": 0, "contract_type": "CDI", "reported_on": "2024-02"}}
	for i := 0; i < 2; i++ {
		if w := post("relation/revise", propertyRequest, writeCookie, c.Origin); w.Code != 200 {
			t.Fatal("property correction/retry", w.Code, w.Body)
		}
	}
	detail, err = store.GetAssertion(ctx, c.Subject, assertion.ID)
	if err != nil || detail.Assertion.Version != 4 || len(detail.History) != 0 || detail.Assertion.ValidTo != "2025" || detail.Assertion.Properties["is_current"] != false || memory.JSON(detail.Assertion.Properties["workload_pct"]) != "0" || detail.Assertion.Properties["reported_on"] != "2024-02" || memory.JSON(detail.Assertion.Properties["opaque_number"]) != "9007199254740993" || detail.Assertion.ChangeSource.OriginalText != propertyRevision.Replacement.Source.OriginalText {
		t.Fatal("property correction lost values, precision, provenance or atomic history", memory.JSON(detail), err)
	}
	for _, invalid := range []map[string]any{{"missing": "value"}, {"is_current": "false"}, {"contract_type": "invalid"}, {"reported_on": "2024-02-30"}, {"workload_pct": []any{1}}} {
		bad := propertyRequest
		bad.RequestKey = memory.UUID()
		bad.Replacement.RequestKey = bad.RequestKey
		bad.ExpectedVersion = 4
		bad.Replacement.ValidTo = "2026"
		bad.PropertyChanges = invalid
		if w := post("relation/revise", bad, writeCookie, c.Origin); w.Code != 400 {
			t.Fatal("invalid property change accepted", memory.JSON(invalid), w.Code, w.Body)
		}
	}
	remove := propertyRequest
	remove.RequestKey = memory.UUID()
	remove.Replacement.RequestKey = remove.RequestKey
	remove.ExpectedVersion = 4
	remove.PropertyChanges = map[string]any{"contract_type": nil, "opaque_number": nil}
	if w := post("relation/revise", remove, writeCookie, c.Origin); w.Code != 200 {
		t.Fatal("property removal", w.Code, w.Body)
	}
	detail, err = store.GetAssertion(ctx, c.Subject, assertion.ID)
	if err != nil || detail.Assertion.Version != 5 || detail.Assertion.ValidTo != "2025" || detail.Assertion.Properties["contract_type"] != nil || detail.Assertion.Properties["opaque_number"] != nil || detail.Assertion.Properties["is_current"] != false || memory.JSON(detail.Assertion.Properties["workload_pct"]) != "0" || len(detail.History) != 0 {
		t.Fatal("property deletion or invalid write atomicity", memory.JSON(detail), err)
	}
	if replay := post("relation/revise", propertyRequest, writeCookie, c.Origin); replay.Code != 400 || !strings.Contains(replay.Body.String(), "MEMORY_PURGED") {
		t.Fatal("replaced property receipt still exposed", replay.Code, replay.Body)
	}
	changedRetry := propertyRequest
	changedRetry.PropertyChanges = map[string]any{"contract_type": "CDD"}
	if w := post("relation/revise", changedRetry, writeCookie, c.Origin); w.Code != 400 {
		t.Fatal("different patch reused an idempotency key", w.Code, w.Body)
	}
	blank := relation
	blank.RequestKey = memory.UUID()
	blank.Properties = nil
	w = post("relation", blank, writeCookie, c.Origin)
	var blankAssertion memory.Assertion
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &blankAssertion) != nil {
		t.Fatal("blank property fixture", w.Code, w.Body)
	}
	firstProperty := propertyRequest
	firstProperty.ID = blankAssertion.ID
	firstProperty.ExpectedVersion = 1
	firstProperty.RequestKey = memory.UUID()
	firstProperty.Replacement.RequestKey = firstProperty.RequestKey
	firstProperty.PropertyChanges = map[string]any{"is_current": false}
	if w := post("relation/revise", firstProperty, writeCookie, c.Origin); w.Code != 200 {
		t.Fatal("adding the first property", w.Code, w.Body)
	}
	deletion := memory.Delete{RequestKey: memory.UUID(), ID: blankAssertion.ID, ExpectedVersion: 2}
	if w := post("assertion/delete", deletion, writeCookie, c.Origin); w.Code != 403 {
		t.Fatal("assertion deletion accepted without permission", w.Code, w.Body)
	}
	deleteCookie := &http.Cookie{Name: graphSessionCookie, Value: strings.Repeat("d", 43)}
	b.sessions[deleteCookie.Value] = graphSession{expires: time.Now().Add(time.Hour), canWrite: true, canDelete: true}
	for range 2 {
		if w := post("assertion/delete", deletion, deleteCookie, c.Origin); w.Code != 200 {
			t.Fatal("assertion deletion or replay", w.Code, w.Body)
		}
	}
	if _, err := store.GetAssertion(ctx, c.Subject, blankAssertion.ID); memory.Code(err) != "NOT_FOUND" {
		t.Fatal("deleted assertion is still readable", err)
	}
	input := map[string]any{"kind": "event", "memory": memory.Write{RequestKey: memory.UUID(), Text: "Fictional V3 test event", OccurredAt: "2026-10", Entities: []memory.Entity{{ID: a.ID, Name: a.Name, Kind: a.Kind, Role: "subject"}}, Source: memory.Source{OriginalText: "Fictional V3 test event"}}}
	w = post("memory", input, writeCookie, c.Origin)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body)
	}
	var record memory.Record
	_ = json.Unmarshal(w.Body.Bytes(), &record)
	_, err = store.UpdateEntity(ctx, c.Subject, memory.EntityUpdate{RequestKey: memory.UUID(), ID: a.ID, ExpectedVersion: a.Version, GivenNames: testGivenNames("Recette V3 Alice"), Source: memory.Source{OriginalText: "Fictional concurrent rename"}})
	if err != nil {
		t.Fatal(err)
	}
	w = post("memory", input, writeCookie, c.Origin)
	if w.Code != 200 {
		t.Fatal("retry after rename failed", w.Code, w.Body)
	}
	var replay memory.Record
	_ = json.Unmarshal(w.Body.Bytes(), &replay)
	if replay.ID != record.ID || replay.OccurredAt != "2026-10" {
		t.Fatal("duplicate memory or invented precision")
	}
	if w := post("entity", map[string]any{"action": "purge_entity", "id": a.ID}, writeCookie, c.Origin); w.Code != 400 {
		t.Fatal("extra fields accepted", w.Code)
	}
	if w := post("purge", input, writeCookie, c.Origin); w.Code != 400 && w.Code != 405 {
		t.Fatal("unapproved route exposed", w.Code)
	}
	if w := post("memory", map[string]any{"kind": "fact", "memory": memory.Write{RequestKey: memory.UUID(), Text: "Fictional oversized " + strings.Repeat("x", 25000), Source: memory.Source{OriginalText: "Fixture"}}}, writeCookie, c.Origin); w.Code != 400 {
		t.Fatal("oversized write accepted", w.Code)
	}
	if w := graphRequest(b, "GET", "/graph/api/assertions/"+assertion.ID); w.Code != 401 {
		t.Fatal("anonymous assertion history exposed")
	}
}

func TestGraphRelationPropertySchemaRequiresExplicitAdminSession(t *testing.T) {
	c, b, _ := graphFixture(t)
	store, err := memory.OpenSQLite(filepath.Join(t.TempDir(), "schema-write.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close(context.Background())
	if err = store.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	b.store = store
	definition := memory.GraphType{Category: "relation", Name: "SCHEMA_TEST", Description: "Fictional schema test", SubjectKinds: []string{"person"}, ObjectKinds: []string{"person"}, Properties: map[string]memory.AssertionPropertyDefinition{"status": {Description: "Reported status", ValueType: "string"}}}
	if _, err := defineType(context.Background(), store, c.Subject, definition, memory.Source{OriginalText: "Fictional type"}); err != nil {
		t.Fatal(err)
	}
	b.c.WebWriteEnabled = true
	writeCookie := &http.Cookie{Name: graphSessionCookie, Value: strings.Repeat("w", 43)}
	adminCookie := &http.Cookie{Name: graphSessionCookie, Value: strings.Repeat("a", 43)}
	b.sessions[writeCookie.Value] = graphSession{expires: time.Now().Add(time.Hour), canWrite: true}
	b.sessions[adminCookie.Value] = graphSession{expires: time.Now().Add(time.Hour), canWrite: true, canManageSchema: true}
	input := memory.RelationPropertySchemaUpdate{RequestKey: memory.UUID(), Type: "SCHEMA_TEST", ExpectedVersion: 1, LabelChanges: map[string]string{"status": "Situation"}, Additions: []memory.RelationPropertyAddition{{Label: "Date observée", ValueType: "date"}}, Source: memory.Source{OriginalText: "Fictional schema correction"}}
	post := func(cookie *http.Cookie, origin string) *httptest.ResponseRecorder {
		data, _ := json.Marshal(input)
		r := httptest.NewRequest(http.MethodPost, c.Origin+"/graph/api/write/relation/properties", bytes.NewReader(data))
		r.Header.Set("Content-Type", "application/json")
		if origin != "" {
			r.Header.Set("Origin", origin)
		}
		r.AddCookie(cookie)
		w := httptest.NewRecorder()
		b.ServeHTTP(w, r)
		return w
	}
	if out := post(writeCookie, c.Origin); out.Code != 403 {
		t.Fatal("memory:write authorized schema mutation", out.Code, out.Body)
	}
	if out := post(adminCookie, ""); out.Code != 403 {
		t.Fatal("schema mutation accepted without origin", out.Code, out.Body)
	}
	if out := post(adminCookie, "https://evil.test"); out.Code != 403 {
		t.Fatal("foreign origin accepted", out.Code, out.Body)
	}
	if out := post(adminCookie, c.Origin); out.Code != 200 {
		t.Fatal("admin schema mutation rejected", out.Code, out.Body)
	}
	page, err := store.GraphSchema(context.Background(), c.Subject, memory.SchemaQuery{Name: "SCHEMA_TEST", Category: "relation"})
	if err != nil || len(page.Items) != 1 || page.Items[0].Properties["status"].Label != "Situation" || page.Items[0].Properties["date_observee"].ValueType != "date" {
		t.Fatal("web schema mutation result", err, memory.JSON(page))
	}
}
