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

func TestGraphAttributeWrites(t *testing.T) {
	c, b, _ := graphFixture(t)
	ctx := context.Background()
	store, err := memory.OpenSQLite(filepath.Join(t.TempDir(), "attributes.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close(ctx)
	if err = store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	b.store = store
	b.c.WebWriteEnabled = true
	source := memory.Source{OriginalText: "Fictional attribute fixture"}
	created, err := store.DomainRecord(ctx, c.Subject, memory.DomainRecord{RequestKey: memory.UUID(), Source: source,
		Definitions: []memory.GraphType{
			{Category: "attribute", Name: "birth_date", Description: "Fictional date", SubjectKinds: []string{"person"}, ValueType: "date"},
			{Category: "attribute", Name: "height", Description: "Fictional number", SubjectKinds: []string{"person"}, ValueType: "number"},
			{Category: "attribute", Name: "area", Description: "Fictional number", SubjectKinds: []string{"place"}, ValueType: "number"},
		},
		Entities: []memory.DomainBinding{
			{Ref: "a", Create: &memory.DomainNewEntity{Kind: "person", GivenNames: memory.GivenNames{"Fictional Alice"}}},
			{Ref: "b", Create: &memory.DomainNewEntity{Kind: "person", GivenNames: memory.GivenNames{"Fictional Bob"}}},
		}})
	if err != nil {
		t.Fatal(err)
	}
	ids := []string{}
	for _, object := range created.Objects {
		if object.Category == "entity" {
			ids = append(ids, object.ID)
		}
	}
	if len(ids) != 2 {
		t.Fatal("fixture entities", memory.JSON(created))
	}
	writer := &http.Cookie{Name: graphSessionCookie, Value: strings.Repeat("w", 43)}
	reader := &http.Cookie{Name: graphSessionCookie, Value: strings.Repeat("r", 43)}
	deleter := &http.Cookie{Name: graphSessionCookie, Value: strings.Repeat("d", 43)}
	b.sessions[deleter.Value] = graphSession{expires: time.Now().Add(time.Hour), canWrite: true, canDelete: true}
	b.sessions[writer.Value] = graphSession{expires: time.Now().Add(time.Hour), canWrite: true}
	b.sessions[reader.Value] = graphSession{expires: time.Now().Add(time.Hour)}
	post := func(route string, body any, cookie *http.Cookie) *httptest.ResponseRecorder {
		data, _ := json.Marshal(body)
		r := httptest.NewRequest(http.MethodPost, c.Origin+"/graph/api/write/"+route, bytes.NewReader(data))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", c.Origin)
		r.AddCookie(cookie)
		w := httptest.NewRecorder()
		b.ServeHTTP(w, r)
		return w
	}
	write := func(kind string, value any) memory.AssertionWrite {
		return memory.AssertionWrite{RequestKey: memory.UUID(), Kind: "attribute", Type: kind, SubjectID: ids[0], Value: value, Source: source}
	}

	birth := write("birth_date", "1960")
	birth.ContextID, birth.ValidFrom = ids[1], "1961"
	if w := post("attribute", birth, reader); w.Code != 403 {
		t.Fatal("read-only session added an attribute", w.Code, w.Body)
	}
	var added memory.Assertion
	for range 2 {
		w := post("attribute", birth, writer)
		var got memory.Assertion
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &got) != nil || (added.ID != "" && got.ID != added.ID) {
			t.Fatal("attribute creation or retry", w.Code, w.Body)
		}
		added = got
	}
	if added.Value != "1960" || added.Source.Client != "graph-web" {
		t.Fatal("attribute precision or origin", memory.JSON(added))
	}
	for _, bad := range []memory.AssertionWrite{write("birth_date", "1960-02-30"), write("height", "1.70"), write("birth_date", nil), write("area", 12), write("missing", "x")} {
		if w := post("attribute", bad, writer); w.Code != 400 {
			t.Fatal("invalid attribute accepted", memory.JSON(bad), w.Code, w.Body)
		}
	}
	if w := post("relation", write("birth_date", "1961"), writer); w.Code != 400 {
		t.Fatal("relation route accepted an attribute", w.Code)
	}

	type correction = memory.ProfileCorrection
	type creation = memory.ProfileCreation
	type deletion = memory.ProfileDeletion
	profile := func(change func(*memory.ProfileUpdate)) memory.ProfileUpdate {
		w := memory.ProfileUpdate{RequestKey: memory.UUID(), ID: ids[0], Source: memory.Source{OriginalText: "Fictional correction"}}
		change(&w)
		return w
	}
	other := write("birth_date", "1950")
	other.SubjectID = ids[1]
	var foreign memory.Assertion
	if w := post("attribute", other, writer); w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &foreign) != nil {
		t.Fatal("second person attribute", w.Code, w.Body)
	}
	family := "Fictional"
	identity := &memory.ProfileIdentity{ExpectedVersion: 1, FamilyName: &family}
	read := func() (memory.Entity, []memory.Assertion) {
		t.Helper()
		p, err := store.EntityProfile(ctx, c.Subject, memory.EntityProfileQuery{ID: ids[0]})
		if err != nil {
			t.Fatal(err)
		}
		return p.Entity, p.Assertions.Items
	}

	// Each rejected form also carries valid changes: none of them may be saved.
	for name, test := range map[string]struct {
		code   int
		change func(*memory.ProfileUpdate)
	}{
		"empty": {400, func(w *memory.ProfileUpdate) { w.Identity = nil }},
		"invalid correction": {400, func(w *memory.ProfileUpdate) {
			w.Update = []correction{{ID: added.ID, ExpectedVersion: 1, Value: "avril 1960"}}
		}},
		"missing value": {400, func(w *memory.ProfileUpdate) { w.Update = []correction{{ID: added.ID, ExpectedVersion: 1}} }},
		"invalid creation": {400, func(w *memory.ProfileUpdate) {
			w.Create = []creation{{Type: "height", Value: 2}, {Type: "area", Value: 2}}
		}},
		"other identity": {400, func(w *memory.ProfileUpdate) {
			w.Update = []correction{{ID: foreign.ID, ExpectedVersion: 1, Value: "1951"}}
		}},
		"other deletion": {400, func(w *memory.ProfileUpdate) { w.Delete = []deletion{{ID: foreign.ID, ExpectedVersion: 1}} }},
		"duplicate target": {400, func(w *memory.ProfileUpdate) {
			w.Update = []correction{{ID: added.ID, ExpectedVersion: 1, Value: "1961"}}
			w.Delete = []deletion{{ID: added.ID, ExpectedVersion: 1}}
		}},
		"stale attribute": {409, func(w *memory.ProfileUpdate) {
			w.Update = []correction{{ID: added.ID, ExpectedVersion: 2, Value: "1961"}}
		}},
		"stale identity": {409, func(w *memory.ProfileUpdate) {
			w.Identity = &memory.ProfileIdentity{ExpectedVersion: 2, FamilyName: &family}
			w.Create = []creation{{Type: "height", Value: 2}}
		}},
	} {
		body := profile(func(w *memory.ProfileUpdate) { w.Identity = identity; test.change(w) })
		if w := post("profile", body, deleter); w.Code != test.code {
			t.Fatal(name, w.Code, w.Body)
		}
		if e, items := read(); e.Version != 1 || len(items) != 1 || items[0].Value != "1960" || items[0].Version != 1 {
			t.Fatal(name, "was partially saved", memory.JSON(e), memory.JSON(items))
		}
	}

	valid := profile(func(w *memory.ProfileUpdate) {
		w.Identity = identity
		w.Update = []correction{{ID: added.ID, ExpectedVersion: 1, Value: "1960-04"}}
		w.Create = []creation{{Type: "height", Value: 0}}
	})
	if w := post("profile", valid, reader); w.Code != 403 {
		t.Fatal("read-only session changed a profile", w.Code)
	}
	for range 2 {
		if w := post("profile", valid, writer); w.Code != 200 {
			t.Fatal("profile update or retry", w.Code, w.Body)
		}
	}
	e, items := read()
	if e.Version != 2 || e.FamilyName != family || len(items) != 2 {
		t.Fatal("profile update", memory.JSON(e), memory.JSON(items))
	}
	got, err := store.GetAssertion(ctx, c.Subject, added.ID)
	a := got.Assertion
	if err != nil || a.Value != "1960-04" || a.Version != 2 || a.ContextID != ids[1] || a.ValidFrom != "1961" || a.Source.OriginalText != source.OriginalText || a.ChangeSource == nil || a.ChangeSource.OriginalText != "Fictional correction" || a.ChangeSource.Client != "graph-web" {
		t.Fatal("correction lost context, period or evidence", memory.JSON(got), err)
	}

	removal := profile(func(w *memory.ProfileUpdate) { w.Delete = []deletion{{ID: added.ID, ExpectedVersion: 2}} })
	if w := post("profile", removal, writer); w.Code != 403 || !strings.Contains(w.Body.String(), "DELETE_FORBIDDEN") {
		t.Fatal("deletion without permission", w.Code, w.Body)
	}
	for range 2 {
		if w := post("profile", removal, deleter); w.Code != 200 {
			t.Fatal("deletion or retry", w.Code, w.Body)
		}
	}
	if _, items = read(); len(items) != 1 || items[0].Type != "height" {
		t.Fatal("deletion", memory.JSON(items))
	}
}
