package server

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"personal-memory/internal/memory"
)

type graphShareFixture struct {
	*graphWeb
	store  *memory.SQLite
	ids    map[string]string
	cookie *http.Cookie
}

func newGraphShareFixture(t *testing.T) graphShareFixture {
	t.Helper()
	c, b, _ := graphFixture(t)
	ctx := context.Background()
	store, err := memory.OpenSQLite(filepath.Join(t.TempDir(), "shares.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { store.Close(ctx) })
	if err := store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	b.store, b.c.WebWriteEnabled = store, true
	b.c.WebClientSecret = "fictional-share-secret"
	cookie := &http.Cookie{Name: graphSessionCookie, Value: strings.Repeat("s", 43)}
	b.sessions[cookie.Value] = graphSession{expires: time.Now().Add(time.Hour), canWrite: true}
	fixture := graphShareFixture{b, store, map[string]string{}, cookie}
	definitions := []memory.GraphType{
		{Category: "entity", Name: "foyer", Description: "Foyer"},
		{Category: "entity", Name: "cadeau_commun", Description: "Cadeau commun"},
		{Category: "relation", Name: shareGiftType, Description: "Cadeau", SubjectKinds: []string{"foyer", "person"}, ObjectKinds: []string{"person"},
			Properties: map[string]memory.AssertionPropertyDefinition{
				"cadeau": {Description: "Titre", ValueType: "string"}, "statut": {Description: "Statut", ValueType: "string"},
				"occasion": {Description: "Occasion", ValueType: "string"}, "annee": {Description: "Année", ValueType: "number"},
				"details": {Description: "Détails", ValueType: "string"}, "prix_eur": {Description: "Prix", ValueType: "number"},
			}},
		{Category: "relation", Name: shareContributionType, Description: "Participation", SubjectKinds: []string{"foyer", "person"}, ObjectKinds: []string{"cadeau_commun"},
			Properties: map[string]memory.AssertionPropertyDefinition{"part_eur": {Description: "Montant", ValueType: "number"}}},
	}
	for name, valueType := range map[string]string{"birth_date": "date", "death_date": "date", "birth_name": "string", "sex": "string"} {
		definitions = append(definitions, memory.GraphType{Category: "attribute", Name: name, Description: name, SubjectKinds: []string{"person"}, ValueType: valueType})
	}
	for _, name := range []string{"PARENT_OF", "MARRIED_TO", "SIBLING_OF"} {
		definitions = append(definitions, memory.GraphType{Category: "relation", Name: name, Description: name, SubjectKinds: []string{"person"}, ObjectKinds: []string{"person"}})
	}
	for _, name := range []string{"EST_NE_DANS_COMMUNE", "EST_DECEDE_DANS_COMMUNE"} {
		definitions = append(definitions, memory.GraphType{Category: "relation", Name: name, Description: name, SubjectKinds: []string{"person"}, ObjectKinds: []string{"place"}})
	}
	entities := []memory.DomainBinding{
		{Ref: "home", Create: &memory.DomainNewEntity{Kind: "foyer", Name: "Foyer des Tilleuls"}},
		{Ref: "common", Create: &memory.DomainNewEntity{Kind: "cadeau_commun", Name: "ContexteSecretDuGraphe"}},
		{Ref: "root", Create: &memory.DomainNewEntity{Kind: "person", GivenNames: memory.GivenNames{"Camille", "PrénomSecret"}, FamilyName: "Martin"}},
		{Ref: "birthplace", Create: &memory.DomainNewEntity{Kind: "place", Name: "CommuneNaissance"}},
		{Ref: "deathplace", Create: &memory.DomainNewEntity{Kind: "place", Name: "CommuneDécès"}},
		{Ref: "deepplace", Create: &memory.DomainNewEntity{Kind: "place", Name: "CommuneHorsBranche"}},
	}
	for ref, name := range map[string]string{
		"recipient": "Nora", "excluded": "DestinataireSecret", "donor": "Ariane", "parent": "Élise",
		"deep": "AscendantSecret", "newparent": "Thomas", "partner": "Morgan", "former": "UnionSecrète",
		"child": "Robin", "coparent": "Sacha", "sibling": "FratrieSecrète", "closed": "BrancheFermée",
		"partnerparent": "ParentMorgan", "partnerchild": "EnfantMorgan", "partnersibling": "FratrieMorgan", "formerparent": "ParentAncienneUnion", "siblingparent": "ParentFratrieNonPartagé",
		"siblingspouse": "PartenaireFratrie", "siblingspouseparent": "ParentDuPartenaireDeFratrie",
		"ancestor3": "AscendantTrois", "ancestor4": "AscendantQuatre",
		"ancestorsibling": "FratrieÉlise", "lateralchild": "EnfantDeLaBrancheLatérale",
		"descendant2": "DescendantDeux", "descendant3": "DescendantTrois", "descendant4": "DescendantQuatre",
	} {
		entities = append(entities, memory.DomainBinding{Ref: ref, Create: &memory.DomainNewEntity{Kind: "person", Name: name}})
	}
	for group := range slices.Chunk(entities, 16) {
		seed, err := store.DomainRecord(ctx, c.Subject, memory.DomainRecord{
			RequestKey: memory.UUID(), Source: memory.Source{OriginalText: "Source privée du jeu de données"},
			Definitions: definitions, Entities: group,
		})
		if err != nil {
			t.Fatal(err)
		}
		definitions = nil
		for _, event := range seed.Objects {
			if event.Ref != "" {
				fixture.ids[event.Ref] = event.ID
			}
		}
	}
	err = fixture.write(
		fixture.gift("recipient", "Sortie au théâtre", "common", "Noël", 2026),
		fixture.gift("excluded", "IntituléSecret", "common", "Noël", 2026),
		fixture.gift("recipient", "MauvaiseAnnée", "", "Noël", 2025),
		fixture.gift("recipient", "MauvaiseOccasion", "", "Anniversaire", 2026),
		memory.AssertionWrite{Kind: "relation", Type: shareContributionType, SubjectID: fixture.ids["donor"], ObjectID: fixture.ids["common"], Properties: map[string]any{"part_eur": 30}},
		memory.AssertionWrite{Kind: "relation", Type: shareContributionType, SubjectID: fixture.ids["excluded"], ObjectID: fixture.ids["common"]},
		fixture.relation("PARENT_OF", "parent", "root"),
		fixture.relation("PARENT_OF", "deep", "parent"),
		fixture.relation("PARENT_OF", "root", "child"),
		fixture.relation("PARENT_OF", "coparent", "child"),
		fixture.relation("SIBLING_OF", "root", "sibling"),
		fixture.relation("MARRIED_TO", "sibling", "siblingspouse"),
		fixture.relation("PARENT_OF", "siblingspouseparent", "siblingspouse"),
		fixture.relation("MARRIED_TO", "root", "partner"),
		fixture.relation("PARENT_OF", "partnerparent", "partner"),
		fixture.relation("PARENT_OF", "partner", "partnerchild"),
		fixture.relation("SIBLING_OF", "partner", "partnersibling"),
		fixture.relation("MARRIED_TO", "partnersibling", "formerparent"),
		fixture.relation("PARENT_OF", "formerparent", "former"),
		fixture.relation("PARENT_OF", "siblingparent", "sibling"),
		fixture.relation("PARENT_OF", "ancestor3", "deep"),
		fixture.relation("PARENT_OF", "ancestor4", "ancestor3"),
		fixture.relation("SIBLING_OF", "parent", "ancestorsibling"),
		fixture.relation("PARENT_OF", "ancestorsibling", "lateralchild"),
		fixture.relation("PARENT_OF", "child", "descendant2"),
		fixture.relation("PARENT_OF", "descendant2", "descendant3"),
		fixture.relation("PARENT_OF", "descendant3", "descendant4"),
		memory.AssertionWrite{Kind: "relation", Type: "MARRIED_TO", SubjectID: fixture.ids["root"], ObjectID: fixture.ids["former"], ValidTo: "2001"},
		fixture.attribute("birth_date", "root", "1987-04-23"),
		fixture.attribute("death_date", "parent", "2014-11-09"),
		fixture.attribute("birth_name", "root", "NomDeNaissanceSecret"),
		fixture.attribute("sex", "parent", "female"),
		fixture.relation("EST_NE_DANS_COMMUNE", "root", "birthplace"),
		fixture.relation("EST_DECEDE_DANS_COMMUNE", "parent", "deathplace"),
		fixture.relation("EST_NE_DANS_COMMUNE", "deep", "deepplace"),
	)
	if err != nil {
		t.Fatal(err)
	}
	return fixture
}

func (f graphShareFixture) write(writes ...memory.AssertionWrite) error {
	for _, a := range writes {
		a.RequestKey = memory.UUID()
		a.Source = memory.Source{OriginalText: "Source privée du jeu de données"}
		if _, err := f.store.RememberAssertion(context.Background(), f.c.Subject, a); err != nil {
			return fmt.Errorf("%s: %w", a.Type, err)
		}
	}
	return nil
}

func (f graphShareFixture) add() error {
	return f.write(f.gift("recipient", "Nouveau carnet", "", "Noël", 2026),
		f.gift("excluded", "NouvelExclu", "", "Noël", 2026),
		f.relation("PARENT_OF", "newparent", "root"), f.relation("PARENT_OF", "closed", "newparent"))
}

func (f graphShareFixture) gift(recipient, title, group, occasion string, year int) memory.AssertionWrite {
	return memory.AssertionWrite{
		Kind: "relation", Type: shareGiftType, SubjectID: f.ids["home"], ObjectID: f.ids[recipient], ContextID: f.ids[group],
		Properties: map[string]any{"cadeau": title, "occasion": occasion, "annee": year, "statut": "reserved", "details": "DétailsSecrets", "prix_eur": 123.45},
	}
}

func (f graphShareFixture) relation(kind, from, to string) memory.AssertionWrite {
	return memory.AssertionWrite{Kind: "relation", Type: kind, SubjectID: f.ids[from], ObjectID: f.ids[to]}
}

func (f graphShareFixture) attribute(kind, subject, value string) memory.AssertionWrite {
	return memory.AssertionWrite{Kind: "attribute", Type: kind, SubjectID: f.ids[subject], Value: value}
}

func (f graphShareFixture) request(t *testing.T, path, method, token string, input any, authenticated bool, status int) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest(method, f.c.Origin+path, bytes.NewReader(body))
	if input == nil {
		r = httptest.NewRequest(method, f.c.Origin+path, nil)
	}
	if authenticated {
		r.AddCookie(f.cookie)
	}
	if token != "" {
		r.Header.Set("Authorization", "Bearer "+token)
	}
	r.Header.Set("Origin", f.c.Origin)
	r.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	f.ServeHTTP(w, r)
	if w.Code != status || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("%s %s: %d %s", method, path, w.Code, w.Body)
	}
	return w
}

func TestGraphPrivateShares(t *testing.T) {
	f := newGraphShareFixture(t)
	f.request(t, shareReadPath, http.MethodGet, "", nil, false, 404)
	f.request(t, shareListPath, http.MethodGet, "", nil, false, 401)
	draft := map[string]any{"kind": "gifts", "settings": giftShareSettings{Root: f.ids["home"], Occasion: "Noël", Year: 2026, Fields: []string{"statut"}, Excluded: []string{f.ids["excluded"]}}}
	f.request(t, shareListPath, http.MethodPost, "", draft, false, 401)
	f.c.WebWriteEnabled = false
	f.request(t, shareListPath, http.MethodPost, "", draft, true, 403)
	f.c.WebWriteEnabled = true
	off := false
	tree := map[string]any{"kind": "tree", "settings": familyShareSettings{
		Root: f.ids["root"], Generations: 1, Colors: true, LegacyReading: true,
		Filters: map[string]bool{"ancestors": true, "partners": true, "children": true, "siblings": false},
		Fields:  familyShareFields{Density: "compact", Birth: "year", Death: "hidden", BirthName: &off, OtherGiven: &off},
	}}
	create := func(input any, shown, hidden []string) map[string]string {
		t.Helper()
		preview := f.request(t, sharePreviewPath, http.MethodPost, "", input, true, 200)
		result := f.request(t, shareListPath, http.MethodPost, "", input, true, 201)
		link := map[string]string{}
		if err := json.Unmarshal(result.Body.Bytes(), &link); err != nil {
			t.Fatal(err)
		}
		token, ok := strings.CutPrefix(link["url"], sharePagePath+"#")
		if !ok || len(token) != 43 || !memory.ValidID(link["id"]) {
			t.Fatal("invalid invitation link")
		}
		link["token"] = token
		guest := f.request(t, shareReadPath, http.MethodGet, token, nil, false, 200)
		if guest.Header().Get("Referrer-Policy") != "no-referrer" || guest.Body.String() != preview.Body.String() {
			t.Fatalf("preview and guest projection differ\n%s\n%s", preview.Body, guest.Body)
		}
		for _, value := range shown {
			if !strings.Contains(guest.Body.String(), value) {
				t.Fatalf("missing %q in %s", value, guest.Body)
			}
		}
		for _, value := range append(hidden, "Source privée", "original_text", "change_source", "token_hash") {
			if strings.Contains(guest.Body.String(), value) {
				t.Fatalf("leaked %q in %s", value, guest.Body)
			}
		}
		return link
	}
	giftLink := create(draft, []string{"Ariane", "Nora", "Sortie au théâtre", "reserved"},
		[]string{"DestinataireSecret", f.ids["excluded"], "IntituléSecret", "ContexteSecretDuGraphe", "DétailsSecrets", "123.45", "part_eur", "MauvaiseAnnée", "MauvaiseOccasion"})
	personGift := f.gift("recipient", "Carnet offert par Camille", "", "Noël", 2026)
	personGift.SubjectID = f.ids["root"]
	if err := f.write(personGift); err != nil {
		t.Fatal(err)
	}
	personLink := create(map[string]any{"kind": "gifts", "settings": giftShareSettings{Root: f.ids["root"], Occasion: "Noël", Year: 2026, Fields: []string{}}},
		[]string{"Camille Martin", "Nora", "Carnet offert par Camille"}, []string{"Foyer des Tilleuls", "Sortie au théâtre", "PrénomSecret", "DétailsSecrets"})
	f.request(t, shareRevokePath, http.MethodPost, "", map[string]string{"id": personLink["id"]}, true, 200)
	multiLink := create(map[string]any{"kind": "gifts", "settings": giftShareSettings{Root: f.ids["home"], AdditionalRoots: []string{f.ids["root"]}, Occasion: "Noël", Year: 2026, Fields: []string{}, Excluded: []string{f.ids["excluded"]}}},
		[]string{"Foyer des Tilleuls", "Camille Martin", "Sortie au théâtre", "Carnet offert par Camille"}, []string{"DestinataireSecret", "DétailsSecrets", "PrénomSecret", "IntituléSecret"})
	f.request(t, shareRevokePath, http.MethodPost, "", map[string]string{"id": multiLink["id"]}, true, 200)
	if err := f.write(f.gift("deep", "Cadeau hors sélection", "", "Noël", 2026)); err != nil {
		t.Fatal(err)
	}
	filteredLink := create(map[string]any{"kind": "gifts", "settings": giftShareSettings{
		Root: f.ids["home"], AdditionalRoots: []string{f.ids["root"]}, Occasion: "Noël", Year: 2026, Fields: []string{},
		Included: []string{f.ids["recipient"], f.ids["excluded"]}, Excluded: []string{f.ids["excluded"]},
	}}, []string{"Sortie au théâtre", "Carnet offert par Camille", "Ariane"},
		[]string{"Cadeau hors sélection", "AscendantSecret", f.ids["deep"], "IntituléSecret", f.ids["excluded"]})
	f.request(t, shareRevokePath, http.MethodPost, "", map[string]string{"id": filteredLink["id"]}, true, 200)
	recipientsOnly := create(map[string]any{"kind": "gifts", "settings": giftShareSettings{
		Occasion: "Noël", Year: 2026, Fields: []string{},
		Included: []string{f.ids["recipient"]}, Excluded: []string{f.ids["excluded"]},
	}}, []string{"Pour Nora", "Foyer des Tilleuls", "Camille Martin", "Sortie au théâtre", "Carnet offert par Camille"},
		[]string{"Cadeau hors sélection", "AscendantSecret", f.ids["deep"], "IntituléSecret", f.ids["excluded"]})
	f.request(t, shareRevokePath, http.MethodPost, "", map[string]string{"id": recipientsOnly["id"]}, true, 200)
	treeLink := create(tree, []string{"Camille", "Élise", "Morgan", "Robin", "Sacha", `"1987"`, `"density":"compact"`},
		[]string{`"reading":true`, "AscendantSecret", f.ids["deep"], "FratrieSecrète", "UnionSecrète", "1987-04-23", "2014", "PrénomSecret", "NomDeNaissanceSecret",
			"CommuneNaissance", "CommuneDécès", f.ids["birthplace"], f.ids["deathplace"]})
	if err := f.write(f.relation("SIBLING_OF", "sibling", "closed")); err != nil {
		t.Fatal(err)
	}
	scope := familyShareSettings{
		Root: f.ids["root"], Generations: 1, ScopeDepth: 1,
		Filters: map[string]bool{"ancestors": false, "partners": true, "children": false, "siblings": true},
		Fields:  familyShareFields{OtherGiven: &off},
	}
	bounded := create(map[string]any{"kind": "tree", "settings": scope},
		[]string{"Camille", "Morgan", "FratrieSecrète"}, []string{"BrancheFermée", f.ids["closed"], "Robin", "Élise", "UnionSecrète", "scopeLinks"})
	scope.ScopeDepth = 2
	deeper := create(map[string]any{"kind": "tree", "settings": scope},
		[]string{"Camille", "Morgan", "FratrieSecrète", "BrancheFermée"}, []string{"Robin", "Élise", "UnionSecrète", "scopeLinks"})
	scope.ScopeDepth = 4
	f.request(t, sharePreviewPath, http.MethodPost, "", map[string]any{"kind": "tree", "settings": scope}, true, 400)
	scope.ScopeDepth = 0
	scope.Filters["ancestors"], scope.Filters["children"] = true, true
	scope.AllUnions = true
	partnerGrants := map[string]familyBranchGrant{f.ids["partner"]: {Ancestors: true}}
	scope.PartnerBranches = &partnerGrants
	branchLink := create(map[string]any{"kind": "tree", "settings": scope},
		[]string{"AscendantQuatre", "DescendantQuatre", "ParentMorgan", "FratrieSecrète", "UnionSecrète", "FratrieÉlise", "EnfantDeLaBrancheLatérale"},
		[]string{"ParentAncienneUnion", "ParentFratrieNonPartagé", "Sacha", "BrancheFermée", "PartenaireFratrie", "scopeLinks"})
	standard := scope
	standard.AllUnions = false
	standard.FullPartnerBranches = true
	standard.PartnerBranches = &map[string]familyBranchGrant{}
	standardRequest := standardFamilyShareSettings{Policy: familySharePolicyV1, Root: f.ids["root"]}
	standardLink := create(map[string]any{"kind": "tree", "settings": standardRequest},
		[]string{"ParentMorgan", "EnfantMorgan", "FratrieMorgan", "DescendantQuatre", "EnfantDeLaBrancheLatérale", "PartenaireFratrie"},
		[]string{"ParentAncienneUnion", f.ids["formerparent"], "UnionSecrète", "ParentDuPartenaireDeFratrie", f.ids["siblingspouseparent"], "scopeLinks"})
	saved, err := f.store.GraphShareByID(context.Background(), f.c.Subject, standardLink["id"])
	if err != nil {
		t.Fatal(err)
	}
	for _, unexpected := range []string{"scopeLinks", "filters", "partnerBranches", "generations"} {
		if bytes.Contains(saved.Settings, []byte(unexpected)) {
			t.Fatalf("derived settings stored with the versioned share: %s", saved.Settings)
		}
	}
	f.request(t, sharePreviewPath, http.MethodPost, "", map[string]any{"kind": "tree", "settings": map[string]any{
		"policy": "family-unknown", "root": f.ids["root"],
	}}, true, 400)
	f.request(t, sharePreviewPath, http.MethodPost, "", map[string]any{"kind": "tree", "settings": map[string]any{
		"policy": familySharePolicyV1, "root": f.ids["root"], "allUnions": true,
	}}, true, 400)
	partnerGrants[f.ids["sibling"]] = familyBranchGrant{Ancestors: true}
	f.request(t, sharePreviewPath, http.MethodPost, "", map[string]any{"kind": "tree", "settings": scope}, true, 400)
	delete(partnerGrants, f.ids["sibling"])
	// Simulate a link created before the switch to live projections.
	standard.LegacyScopeLinks = json.RawMessage(`{}`)
	legacySettings, err := json.Marshal(standard)
	if err != nil {
		t.Fatal(err)
	}
	legacyToken, err := graphRandom()
	if err != nil {
		t.Fatal(err)
	}
	tokenBytes, err := base64.RawURLEncoding.DecodeString(legacyToken)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	legacyShare := memory.GraphShare{ID: memory.UUID(), Kind: "tree", Label: "Ancien lien", Settings: legacySettings}
	if err = f.store.CreateGraphShare(ctx, f.c.Subject, legacyShare, sha256.Sum256(tokenBytes)); err != nil {
		t.Fatal(err)
	}
	newAncestor := f.relation("PARENT_OF", "closed", "partnerparent")
	newAncestor.RequestKey = memory.UUID()
	newAncestor.Source = memory.Source{OriginalText: "Nouvelle filiation fictive"}
	added, err := f.store.RememberAssertion(ctx, f.c.Subject, newAncestor)
	if err != nil {
		t.Fatal(err)
	}
	if err := f.write(f.relation("SIBLING_OF", "root", "recipient")); err != nil {
		t.Fatal(err)
	}
	for _, link := range []map[string]string{bounded, deeper, branchLink, standardLink, {"token": legacyToken}} {
		guest := f.request(t, shareReadPath, http.MethodGet, link["token"], nil, false, 200)
		if !strings.Contains(guest.Body.String(), f.ids["recipient"]) || strings.Contains(guest.Body.String(), "scopeLinks") {
			t.Fatalf("new sibling not reflected or obsolete settings exposed: %s", guest.Body)
		}
		hasAncestor := strings.Contains(guest.Body.String(), added.ID)
		if hasAncestor == (link["token"] == bounded["token"] || link["token"] == deeper["token"]) {
			t.Fatalf("new ancestor was not filtered by the saved rules: %s", guest.Body)
		}
	}
	if _, err := f.store.DomainDelete(ctx, f.c.Subject, memory.DomainDelete{
		RequestKey: memory.UUID(), Objects: []memory.DomainDeleteTarget{{Category: "assertion", ID: added.ID, ExpectedVersion: added.Version}},
	}); err != nil {
		t.Fatal(err)
	}
	guest := f.request(t, shareReadPath, http.MethodGet, legacyToken, nil, false, 200)
	if strings.Contains(guest.Body.String(), added.ID) {
		t.Fatalf("deleted relation still visible: %s", guest.Body)
	}
	f.request(t, shareRevokePath, http.MethodPost, "", map[string]string{"id": legacyShare.ID}, true, 200)
	for _, fields := range []familyShareFields{
		{BirthPlace: true}, {Death: "hidden", DeathPlace: true}, {BirthPlace: true, DeathPlace: true},
	} {
		settings := tree["settings"].(familyShareSettings)
		settings.Fields = fields
		var shown []string
		hidden := []string{"CommuneHorsBranche", f.ids["deepplace"]}
		for _, place := range []struct {
			enabled   bool
			ref, name string
		}{
			{fields.BirthPlace, "birthplace", "CommuneNaissance"},
			{fields.DeathPlace, "deathplace", "CommuneDécès"},
		} {
			if place.enabled {
				shown = append(shown, place.name)
			} else {
				hidden = append(hidden, place.name, f.ids[place.ref])
			}
		}
		if fields.Death == "hidden" {
			hidden = append(hidden, "2014-11-09")
		}
		link := create(map[string]any{"kind": "tree", "settings": settings}, shown, hidden)
		f.request(t, shareRevokePath, http.MethodPost, "", map[string]string{"id": link["id"]}, true, 200)
	}
	f.request(t, shareReadPath+"?id="+f.ids["excluded"], http.MethodGet, giftLink["token"], nil, false, 400)
	f.request(t, "/graph/api/entities/"+f.ids["root"]+"/family", http.MethodGet, treeLink["token"], nil, false, 401)
	f.request(t, shareReadPath, http.MethodPost, giftLink["token"], nil, false, 405)
	f.request(t, shareReadPath, http.MethodPost, giftLink["token"], draft, false, 400)
	f.request(t, "/graph/api/write/gift", http.MethodPost, giftLink["token"], draft, false, 401)
	f.request(t, shareRevokePath, http.MethodPost, giftLink["token"], map[string]string{"id": giftLink["id"]}, false, 401)

	originalOwner := f.c.Subject
	f.c.Subject = "another-owner"
	f.request(t, shareReadPath, http.MethodGet, giftLink["token"], nil, false, 404)
	f.request(t, sharePreviewPath, http.MethodPost, "", map[string]string{"id": treeLink["id"]}, true, 404)
	f.request(t, shareRevokePath, http.MethodPost, "", map[string]string{"id": giftLink["id"]}, true, 200)
	f.c.Subject = originalOwner
	if err := f.add(); err != nil {
		t.Fatal(err)
	}
	guestGift := f.request(t, shareReadPath, http.MethodGet, giftLink["token"], nil, false, 200)
	guestTree := f.request(t, shareReadPath, http.MethodGet, treeLink["token"], nil, false, 200)
	if !strings.Contains(guestGift.Body.String(), "Nouveau carnet") || strings.Contains(guestGift.Body.String(), "NouvelExclu") ||
		!strings.Contains(guestTree.Body.String(), "Thomas") || strings.Contains(guestTree.Body.String(), "BrancheFermée") {
		t.Fatalf("saved scope was not reapplied to current data\n%s\n%s", guestGift.Body, guestTree.Body)
	}
	list := f.request(t, shareListPath, http.MethodGet, "", nil, true, 200)
	if !strings.Contains(list.Body.String(), giftLink["token"]) || !strings.Contains(list.Body.String(), treeLink["token"]) {
		t.Fatal("the owner cannot copy active links again")
	}
	f.c.WebWriteEnabled = false
	for _, link := range []map[string]string{giftLink, treeLink, bounded, deeper, branchLink, standardLink} {
		f.request(t, shareRevokePath, http.MethodPost, "", map[string]string{"id": link["id"]}, true, 200)
		f.request(t, shareReadPath, http.MethodGet, link["token"], nil, false, 404)
		f.request(t, sharePreviewPath, http.MethodPost, "", map[string]string{"id": link["id"]}, true, 404)
	}
}

func TestGraphShareLinkCanBeCopiedAgain(t *testing.T) {
	f := newGraphShareFixture(t)
	f.request(t, shareListPath, http.MethodGet, "", nil, false, http.StatusUnauthorized)
	created := f.request(t, shareListPath, http.MethodPost, "", map[string]any{
		"kind": "gifts", "settings": giftShareSettings{Root: f.ids["home"], Occasion: "Noël", Year: 2026, Fields: []string{}},
	}, true, http.StatusCreated)
	var link struct{ URL string }
	if err := json.Unmarshal(created.Body.Bytes(), &link); err != nil || link.URL == "" {
		t.Fatal(link, err)
	}
	listed := func() string {
		var shares []memory.GraphShare
		w := f.request(t, shareListPath, http.MethodGet, "", nil, true, http.StatusOK)
		if err := json.Unmarshal(w.Body.Bytes(), &shares); err != nil || len(shares) != 1 {
			t.Fatal(w.Body, err)
		}
		return shares[0].URL
	}
	if got := listed(); got != link.URL {
		t.Fatalf("listed %q, created %q", got, link.URL)
	}
	// A new secret hides the address but leaves the link working.
	f.c.WebClientSecret = "another-fictional-secret"
	if got := listed(); got != "" {
		t.Fatalf("listed %q after the secret changed", got)
	}
	f.request(t, shareReadPath, http.MethodGet, strings.TrimPrefix(link.URL, sharePagePath+"#"), nil, false, http.StatusOK)
}
