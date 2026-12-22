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

func TestGraphGiftWrites(t *testing.T) {
	c, b, _ := graphFixture(t)
	b.c.WebWriteEnabled = true
	ctx := context.Background()
	store, err := memory.OpenSQLite(filepath.Join(t.TempDir(), "gifts.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close(ctx)
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	b.store = store
	source := memory.Source{OriginalText: "Fictional gift note"}
	seed, err := store.DomainRecord(ctx, c.Subject, memory.DomainRecord{
		RequestKey: memory.UUID(), Source: source,
		Definitions: []memory.GraphType{
			{Category: "entity", Name: "foyer", Description: "Household"},
			{Category: "entity", Name: "cadeau_commun", Description: "Shared gift"},
			{Category: "relation", Name: "A_PRIS_CADEAU_POUR", Description: "Gift", SubjectKinds: []string{"foyer", "person"}, ObjectKinds: []string{"foyer", "person"},
				Properties: map[string]memory.AssertionPropertyDefinition{
					"cadeau":   {Description: "Gift name", ValueType: "string"},
					"occasion": {Description: "Occasion", ValueType: "string"},
					"annee":    {Description: "Occasion year", ValueType: "number"},
				}},
			{Category: "relation", Name: "CONTRIBUE_AU_CADEAU", Description: "Contribution", SubjectKinds: []string{"foyer", "person"}, ObjectKinds: []string{"cadeau_commun"},
				Properties: map[string]memory.AssertionPropertyDefinition{"part_eur": {Description: "Share in euros", ValueType: "number"}}},
		},
		Entities: []memory.DomainBinding{
			{Ref: "home", Create: &memory.DomainNewEntity{Kind: "foyer", Name: "Maison Alpha"}},
			{Ref: "to", Create: &memory.DomainNewEntity{Kind: "person", Name: "Aurélie"}},
			{Ref: "other", Create: &memory.DomainNewEntity{Kind: "person", Name: "Claudine"}},
			{Ref: "another", Create: &memory.DomainNewEntity{Kind: "person", Name: "Camille"}},
			{Ref: "wrong", Create: &memory.DomainNewEntity{Kind: "place", Name: "Paris"}},
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]string{}
	for _, row := range seed.Objects {
		ids[row.Ref] = row.ID
	}
	read := &http.Cookie{Name: graphSessionCookie, Value: strings.Repeat("r", 43)}
	write := &http.Cookie{Name: graphSessionCookie, Value: strings.Repeat("w", 43)}
	b.sessions[read.Value] = graphSession{expires: time.Now().Add(time.Hour)}
	b.sessions[write.Value] = graphSession{expires: time.Now().Add(time.Hour), canWrite: true}
	post := func(route string, input any, cookie *http.Cookie) *httptest.ResponseRecorder {
		t.Helper()
		body, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(http.MethodPost, c.Origin+"/graph/api/write/"+route, bytes.NewReader(body))
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("Origin", c.Origin)
		r.AddCookie(cookie)
		w := httptest.NewRecorder()
		b.ServeHTTP(w, r)
		return w
	}
	save := func(input map[string]any) map[string]string {
		t.Helper()
		w := post("gift", input, write)
		var result map[string]string
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || !memory.ValidID(result["id"]) {
			t.Fatalf("gift creation failed: %d %s", w.Code, w.Body)
		}
		return result
	}
	input := map[string]any{
		"request_key": memory.UUID(), "household_id": ids["home"], "recipient_id": ids["to"],
		"properties": map[string]any{"cadeau": "Album", "occasion": "Noël", "annee": 2026}, "source": source,
	}
	if w := post("gift", input, read); w.Code != 403 {
		t.Fatalf("read-only session created a gift: %d", w.Code)
	}
	direct := save(input)
	if direct["context_id"] != "" {
		t.Fatal("direct gift created a context")
	}
	input["request_key"] = memory.UUID()
	input["context_name"] = "Album commun pour Aurélie"
	input["household_part"] = 0
	input["contributors"] = []map[string]any{{"id": ids["wrong"], "part": 20}}
	if w := post("gift", input, write); w.Code != 400 {
		t.Fatalf("accepted a place as contributor: %d %s", w.Code, w.Body)
	}
	contexts, err := store.Entities(ctx, c.Subject, memory.EntityQuery{Kind: "cadeau_commun"})
	if err != nil || len(contexts.Items) != 0 {
		t.Fatalf("failed contribution left a gift context: %v", err)
	}
	input["contributors"] = []map[string]any{{"id": ids["other"], "part": 20}}
	shared := save(input)
	replay := save(input)
	if !memory.ValidID(shared["context_id"]) || replay["id"] != shared["id"] || replay["context_id"] != shared["context_id"] {
		t.Fatalf("unstable response after retry: %v %v", shared, replay)
	}
	key := memory.UUID()
	changeSource := memory.Source{OriginalText: "Cadeau modifié depuis la vue Cadeaux. Champs modifiés : Destinataire."}
	revision := memory.AssertionRevision{RequestKey: key, ID: shared["id"], ExpectedVersion: 1,
		Replacement: memory.AssertionWrite{RequestKey: key, Kind: "relation", Type: "A_PRIS_CADEAU_POUR",
			SubjectID: ids["home"], ObjectID: ids["other"], ContextID: shared["context_id"], Source: changeSource},
	}
	if w := post("relation/revise", revision, write); w.Code != 200 {
		t.Fatalf("change gift recipient: %d %s", w.Code, w.Body)
	}
	corrected, err := store.GetAssertion(ctx, c.Subject, shared["id"])
	if err != nil {
		t.Fatal(err)
	}
	got := corrected.Assertion
	if got.ObjectID != ids["other"] || got.ContextID != shared["context_id"] || got.Properties["cadeau"] != "Album" ||
		got.Source.OriginalText != source.OriginalText || got.ChangeSource.OriginalText != changeSource.OriginalText {
		t.Fatalf("recipient correction lost gift data or evidence: %s", memory.JSON(got))
	}
	profile, err := store.EntityProfile(ctx, c.Subject, memory.EntityProfileQuery{ID: shared["context_id"], Sections: []string{"assertions"}})
	if err != nil || profile.Assertions == nil || len(profile.Assertions.Items) != 3 {
		t.Fatalf("want one gift and two contributions: %v", err)
	}
	var codonor memory.Assertion
	for _, assertion := range profile.Assertions.Items {
		if assertion.Type != "CONTRIBUE_AU_CADEAU" {
			continue
		}
		if assertion.SubjectID == ids["other"] {
			codonor = assertion
		} else if memory.JSON(assertion.Properties["part_eur"]) != "0" {
			t.Fatal("zero contribution not preserved")
		}
	}

	t.Run("edit shared gift and contributions", func(t *testing.T) {
		getAssertion := func(id string) memory.Assertion {
			t.Helper()
			detail, err := store.GetAssertion(ctx, c.Subject, id)
			if err != nil {
				t.Fatal(err)
			}
			return detail.Assertion
		}
		change := memory.CommonGiftRevision{
			RequestKey: memory.UUID(), ID: got.ID, ExpectedVersion: got.Version, RecipientID: got.ObjectID,
			PropertyChanges: map[string]any{"cadeau": "Album annoté"}, Source: changeSource,
			Contributions: &memory.GiftContributionsRevision{
				ExpectedVersions: map[string]int64{codonor.ID: codonor.Version},
				Changes: []memory.GiftContributionChange{
					{ID: codonor.ID, Part: json.RawMessage("0")},
					{DonorID: ids["wrong"], Part: json.RawMessage("12.5")},
				},
			},
		}
		if w := post("gift/revise", change, read); w.Code != 403 {
			t.Fatalf("read-only revision: %d %s", w.Code, w.Body)
		}
		if w := post("gift/revise", change, write); w.Code != 400 {
			t.Fatalf("invalid donor revision: %d %s", w.Code, w.Body)
		}
		if getAssertion(got.ID).Version != got.Version || getAssertion(codonor.ID).Version != codonor.Version {
			t.Fatal("invalid donor partially updated the gift")
		}
		change.Contributions.Changes[1].DonorID = ids["another"]
		for i := 0; i < 2; i++ {
			if w := post("gift/revise", change, write); w.Code != 200 {
				t.Fatalf("shared gift revision %d: %d %s", i, w.Code, w.Body)
			}
		}
		gift := getAssertion(got.ID)
		correctedPart := getAssertion(codonor.ID)
		if gift.Version != got.Version+1 || gift.Properties["cadeau"] != "Album annoté" || gift.ContextID != got.ContextID ||
			correctedPart.Version != codonor.Version+1 || memory.JSON(correctedPart.Properties["part_eur"]) != "0" {
			t.Fatalf("unexpected gift or contribution after retry: %s %s", memory.JSON(gift), memory.JSON(correctedPart))
		}
		// Contributions point at the gift context, so its profile lists them all.
		query := memory.EntityProfileQuery{ID: gift.ContextID, Sections: []string{"assertions"}, GraphType: "CONTRIBUE_AU_CADEAU", GraphLimit: 50}
		contributions := func() (memory.GraphPage, error) {
			profile, err := store.EntityProfile(ctx, c.Subject, query)
			if err != nil || profile.Assertions == nil {
				return memory.GraphPage{}, err
			}
			return *profile.Assertions, nil
		}
		active, err := contributions()
		if err != nil || len(active.Items) != 3 {
			t.Fatalf("want three contributions after retry: %s %v", memory.JSON(active), err)
		}
		var added memory.Assertion
		for _, part := range active.Items {
			if part.SubjectID == ids["another"] {
				added = part
			}
		}
		if memory.JSON(added.Properties["part_eur"]) != "12.5" {
			t.Fatalf("contribution not added: %s", memory.JSON(added))
		}
		change.RequestKey, change.ExpectedVersion, change.PropertyChanges = memory.UUID(), gift.Version, nil
		change.Contributions.Changes = []memory.GiftContributionChange{{ID: codonor.ID, Remove: true}}
		if w := post("gift/revise", change, write); w.Code != 409 {
			t.Fatalf("stale contribution list accepted: %d %s", w.Code, w.Body)
		}
		change.Contributions.ExpectedVersions = map[string]int64{codonor.ID: correctedPart.Version, added.ID: added.Version}
		change.Contributions.Changes = append(change.Contributions.Changes, memory.GiftContributionChange{
			ID: added.ID, DonorID: ids["to"], Part: json.RawMessage("null"),
		})
		if w := post("gift/revise", change, write); w.Code != 200 {
			t.Fatalf("remove and replace contributions: %d %s", w.Code, w.Body)
		}
		removed, replaced := getAssertion(codonor.ID), getAssertion(added.ID)
		if removed.ValidTo == "" || replaced.SubjectID != ids["to"] || replaced.Properties["part_eur"] != nil {
			t.Fatalf("unexpected removed or replaced contribution: %s %s", memory.JSON(removed), memory.JSON(replaced))
		}
		query.At = time.Now().UTC().Format(time.RFC3339)
		active, err = contributions()
		if err != nil || len(active.Items) != 2 || getAssertion(got.ID).Version != gift.Version {
			t.Fatalf("contribution-only edit affected unrelated records: %s %v", memory.JSON(active), err)
		}
	})

	input["request_key"] = memory.UUID()
	input["household_id"] = ids["wrong"]
	if w := post("gift", input, write); w.Code != 400 {
		t.Fatalf("accepted a place as donor: %d %s", w.Code, w.Body)
	}
	input["household_id"] = ids["other"]
	input["context_name"] = "Album commun de Claudine pour Aurélie"
	input["household_part"] = 12.5
	input["contributors"] = []map[string]any{{"id": ids["home"], "part": 20}}
	personGift := save(input)
	profile, err = store.EntityProfile(ctx, c.Subject, memory.EntityProfileQuery{ID: personGift["context_id"], Sections: []string{"assertions"}})
	if err != nil || profile.Assertions == nil || len(profile.Assertions.Items) != 3 {
		t.Fatalf("want a person's shared gift and two contributions: %v", err)
	}
	personAttribution, personPart := false, false
	for _, assertion := range profile.Assertions.Items {
		if assertion.SubjectID != ids["other"] {
			continue
		}
		switch assertion.Type {
		case "A_PRIS_CADEAU_POUR":
			personAttribution = assertion.ID == personGift["id"] && assertion.ObjectID == ids["to"]
		case "CONTRIBUE_AU_CADEAU":
			personPart = memory.JSON(assertion.Properties["part_eur"]) == "12.5"
		}
	}
	if !personAttribution || !personPart {
		t.Fatal("person's gift attribution or contribution missing")
	}
}
