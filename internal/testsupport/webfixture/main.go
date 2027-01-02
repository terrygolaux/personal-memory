// Seed a fresh, entirely fictional graph for the web end-to-end tests.
// It never opens an existing database: the path must not exist yet.
package main

import (
	"context"
	"flag"
	"fmt"
	"os"

	"personal-memory/internal/memory"
)

const owner = "web-test-owner"

var source = memory.Source{OriginalText: "Données entièrement fictives pour les tests de l’interface web.", Client: "web-test-fixture"}

type seeder struct {
	ctx   context.Context
	store *memory.SQLite
}

func must[T any](value T, err error) T {
	if err != nil {
		panic(err)
	}
	return value
}

func (s seeder) defineType(t memory.GraphType) {
	must(s.store.DomainRecord(s.ctx, owner, memory.DomainRecord{RequestKey: memory.UUID(), Definitions: []memory.GraphType{t}, Source: source}))
}

func (s seeder) create(e memory.DomainNewEntity) memory.Entity {
	r := must(s.store.DomainRecord(s.ctx, owner, memory.DomainRecord{RequestKey: memory.UUID(), Entities: []memory.DomainBinding{{Ref: "entity", Create: &e}}, Source: source}))
	return must(s.store.EntityProfile(s.ctx, owner, memory.EntityProfileQuery{ID: r.Objects[0].ID})).Entity
}

func (s seeder) person(given, family string, aliases ...string) memory.Entity {
	return s.create(memory.DomainNewEntity{Kind: "person", GivenNames: memory.GivenNames{given}, FamilyName: family, Aliases: aliases})
}

func (s seeder) entity(name, kind string) memory.Entity {
	return s.create(memory.DomainNewEntity{Kind: kind, Name: name})
}

func (s seeder) relation(kind string, from, to memory.Entity, validFrom, validTo string, properties map[string]any) memory.Assertion {
	return must(s.store.RememberAssertion(s.ctx, owner, memory.AssertionWrite{RequestKey: memory.UUID(), Kind: "relation", Type: kind, SubjectID: from.ID, ObjectID: to.ID, ValidFrom: validFrom, ValidTo: validTo, Properties: properties, Source: source}))
}

func (s seeder) attribute(kind string, subject memory.Entity, value any) {
	must(s.store.RememberAssertion(s.ctx, owner, memory.AssertionWrite{RequestKey: memory.UUID(), Kind: "attribute", Type: kind, SubjectID: subject.ID, Value: value, Source: source}))
}

func (s seeder) memory(kind, date, text string, tags []string, entities ...memory.Entity) {
	links := make([]memory.Entity, len(entities))
	for i, e := range entities {
		links[i] = memory.Entity{ID: e.ID, Name: e.Name, Kind: e.Kind, Role: "participant"}
	}
	must(s.store.Remember(s.ctx, owner, kind, memory.Write{RequestKey: memory.UUID(), Text: text, OccurredAt: date, Entities: links, Tags: tags, Source: source}))
}

func main() {
	path := flag.String("db", "", "New private SQLite fixture path")
	flag.Parse()
	if *path == "" {
		panic("supply a new fixture path")
	}
	if _, err := os.Lstat(*path); !os.IsNotExist(err) {
		panic("fixture path must not exist")
	}
	store := must(memory.OpenSQLite(*path))
	defer store.Close(context.Background())
	s := seeder{ctx: context.Background(), store: store}
	if err := store.Migrate(s.ctx); err != nil {
		panic(err)
	}

	// Catalogue: custom kinds, family, places, gifts and a relation with typed properties.
	s.defineType(memory.GraphType{Category: "entity", Name: "foyer", Description: "Foyer fictif"})
	s.defineType(memory.GraphType{Category: "entity", Name: "cadeau_commun", Description: "Cadeau commun fictif"})
	people := []string{"person"}
	for _, t := range []struct{ name, description string }{
		{"EST_PARENT_DE", "Parent de"}, {"EST_FRERE_OU_SOEUR_DE", "Frère ou sœur de"},
		{"EST_MARIE_AVEC", "Marié avec"}, {"EST_EN_COUPLE_AVEC", "En couple avec"},
	} {
		s.defineType(memory.GraphType{Category: "relation", Name: t.name, Description: t.description, SubjectKinds: people, ObjectKinds: people})
	}
	s.defineType(memory.GraphType{Category: "relation", Name: "TRAVAILLE_AVEC", Description: "Collègue de travail", SubjectKinds: people, ObjectKinds: people, Properties: map[string]memory.AssertionPropertyDefinition{
		"anciennete": {Label: "Ancienneté (ans)", Description: "Années de collaboration", ValueType: "number"},
		"equipe":     {Label: "Équipe", Description: "Équipe commune", ValueType: "string", Enum: []any{"Produit", "Support"}},
	}})
	s.defineType(memory.GraphType{Category: "relation", Name: "EST_NE_DANS_COMMUNE", Description: "Né dans la commune", SubjectKinds: people, ObjectKinds: []string{"place"}})
	s.defineType(memory.GraphType{Category: "relation", Name: "HABITE_A", Description: "Habite à", SubjectKinds: people, ObjectKinds: []string{"place"}})
	s.defineType(memory.GraphType{Category: "relation", Name: "UTILISE", Description: "Utilise l’appareil", SubjectKinds: people, ObjectKinds: []string{"device"}})
	s.defineType(memory.GraphType{Category: "relation", Name: "A_PRIS_CADEAU_POUR", Description: "Cadeau offert", SubjectKinds: []string{"person", "foyer"}, ObjectKinds: people, Properties: map[string]memory.AssertionPropertyDefinition{
		"cadeau":   {Label: "Cadeau", Description: "Nom du cadeau", ValueType: "string"},
		"occasion": {Label: "Occasion", Description: "Occasion", ValueType: "string", Enum: []any{"Noël", "Anniversaire"}},
		"annee":    {Label: "Année", Description: "Année", ValueType: "number"},
		"prix_eur": {Label: "Prix (€)", Description: "Prix", ValueType: "number"},
		"statut":   {Label: "Statut", Description: "Avancement du cadeau", ValueType: "string", Enum: []any{"idea", "ordered", "received", "wrapped", "gifted", "delegated"}},
	}})
	s.defineType(memory.GraphType{Category: "relation", Name: "CONTRIBUE_AU_CADEAU", Description: "Contribue au cadeau commun", SubjectKinds: []string{"person", "foyer"}, ObjectKinds: []string{"cadeau_commun"}, Properties: map[string]memory.AssertionPropertyDefinition{
		"part_eur": {Label: "Part (€)", Description: "Montant de la part", ValueType: "number"},
	}})
	s.defineType(memory.GraphType{Category: "entity", Name: "vehicle", Description: "Véhicule fictif"})
	s.defineType(memory.GraphType{Category: "relation", Name: "POSSEDE", Description: "Possède", SubjectKinds: people, ObjectKinds: []string{"vehicle"}, Properties: map[string]memory.AssertionPropertyDefinition{
		"statut": {Label: "Situation", Description: "Situation de la possession", ValueType: "string", Enum: []any{"en_cours", "terminee", "inconnue"}},
	}})
	for _, t := range []struct{ name, value string }{{"sex", "string"}, {"birth_date", "date"}, {"death_date", "date"}, {"birth_name", "string"}} {
		s.defineType(memory.GraphType{Category: "attribute", Name: t.name, Description: "Attribut fictif " + t.name, SubjectKinds: people, ValueType: t.value})
	}

	for _, t := range []struct{ name, value string }{{"vehicle_registration", "string"}, {"vehicle_model_year", "number"}, {"vehicle_imported", "boolean"}} {
		s.defineType(memory.GraphType{Category: "attribute", Name: t.name, Description: "Attribut fictif " + t.name, SubjectKinds: []string{"vehicle"}, ValueType: t.value})
	}

	s.defineType(memory.GraphType{Category: "attribute", Name: "manual_url", Description: "Notice fictive", SubjectKinds: []string{"device"}, ValueType: "string"})

	// Incomplete and contradictory records for the quality page, apart from the family.
	nadia := s.person("Nadia", "Voisine")
	s.attribute("birth_date", nadia, "1970")
	s.attribute("birth_date", nadia, "1971-02")
	s.relation("POSSEDE", nadia, s.entity("Voiture fictive", "vehicle"), "", "", nil)
	s.relation("POSSEDE", nadia, s.entity("Moto fictive", "vehicle"), "", "", map[string]any{"statut": "inconnue"})
	s.relation("POSSEDE", nadia, s.entity("Scooter fictif", "vehicle"), "", "", map[string]any{"statut": "en_cours"})

	// Three generations of the fictional Exemple family.
	bernard := s.person("Bernard", "Exemple")
	claire := s.person("Claire", "Exemple")
	alice := s.person("Alice", "Exemple", "Alice E.")
	gaston := s.person("Gaston", "Exemple")
	david := s.person("David", "Fictif")
	emma := s.person("Emma", "Exemple")
	felix := s.person("Félix", "Exemple")
	hugo := s.person("Hugo", "Imaginaire")
	ines := s.person("Inès", "Imaginaire")
	jules := s.person("Jules", "Collègue")
	karim := s.person("Karim", "Collègue")
	nantes := s.entity("Nantes fictive", "place")
	brest := s.entity("Brest fictive", "place")
	laptop := s.entity("Ordinateur fictif", "device")
	s.attribute("manual_url", laptop, "https://example.test/notice.pdf")
	household := s.entity("Foyer Exemple fictif", "foyer")

	for _, child := range []memory.Entity{alice, gaston} {
		s.relation("EST_PARENT_DE", bernard, child, "", "", nil)
		s.relation("EST_PARENT_DE", claire, child, "", "", nil)
	}
	for _, child := range []memory.Entity{emma, felix} {
		s.relation("EST_PARENT_DE", alice, child, "", "", nil)
		s.relation("EST_PARENT_DE", david, child, "", "", nil)
	}
	s.relation("EST_PARENT_DE", emma, ines, "", "", nil)
	s.relation("EST_PARENT_DE", hugo, ines, "", "", nil)
	s.relation("EST_FRERE_OU_SOEUR_DE", alice, gaston, "", "", nil)
	s.relation("EST_MARIE_AVEC", bernard, claire, "1955", "", nil)
	s.relation("EST_MARIE_AVEC", alice, david, "1985-06-01", "", nil)
	s.relation("EST_EN_COUPLE_AVEC", emma, hugo, "2015", "", nil)
	for _, p := range []struct {
		who   memory.Entity
		sex   string
		birth string
	}{{bernard, "male", "1930-02-03"}, {claire, "female", "1932"}, {alice, "female", "1960-04-12"}, {gaston, "male", "1963"}, {david, "male", "1958-11"}, {emma, "female", "1988-01-20"}, {felix, "male", "1991"}, {hugo, "male", "1987"}, {ines, "female", "2018-05-05"}} {
		s.attribute("sex", p.who, p.sex)
		s.attribute("birth_date", p.who, p.birth)
	}
	s.attribute("death_date", bernard, "2010-09")
	s.attribute("birth_name", claire, "Durand")
	s.relation("EST_NE_DANS_COMMUNE", alice, nantes, "", "", nil)
	s.relation("HABITE_A", alice, brest, "2000", "", nil)
	s.relation("HABITE_A", alice, nantes, "1960", "1999", nil)
	s.relation("UTILISE", alice, laptop, "2022", "", nil)
	s.relation("TRAVAILLE_AVEC", alice, jules, "2015", "", map[string]any{"anciennete": 10, "equipe": "Produit"})
	s.relation("TRAVAILLE_AVEC", alice, karim, "2021", "", map[string]any{"anciennete": 3, "equipe": "Support"})

	s.relation("A_PRIS_CADEAU_POUR", alice, emma, "", "", map[string]any{"cadeau": "Livre de contes fictif", "occasion": "Noël", "annee": 2025, "prix_eur": 25})
	s.relation("A_PRIS_CADEAU_POUR", household, felix, "", "", map[string]any{"cadeau": "Vélo fictif", "occasion": "Anniversaire", "annee": 2025, "prix_eur": 300})
	s.relation("A_PRIS_CADEAU_POUR", alice, ines, "", "", map[string]any{"cadeau": "Puzzle fictif", "occasion": "Noël", "annee": 2024})

	// Journal: day, month, year precision, undated memories, tags and enough items to paginate.
	s.memory("event", "2026-11-14", "Balade au bord de la Loire avec Emma.", []string{"famille", "sortie"}, alice, emma)
	s.memory("decision", "2026-11-14", "Nous avons choisi de passer les prochaines vacances à la montagne.", []string{"vacances"}, alice, david)
	s.memory("fact", "2026-11-12", "Le nouveau trajet à vélo est plus agréable en passant par le parc.", nil, alice)
	s.memory("fact", "2026-11", "Félix a repris ses cours de piano.", []string{"musique"}, felix)
	s.memory("decision", "2026", "Une décision dont seule l’année est connue.", nil, alice)
	s.memory("fact", "", "Souvenir sans date connue au sujet de Gaston.", nil, gaston)
	s.memory("event", "1985-06-01", "Mariage d’Alice et David à Nantes fictive.", []string{"famille"}, alice, david, nantes)
	s.memory("fact", "2026-11-13", "Acte fictif de 1845 retrouvé aux archives.", []string{"documentaire"})
	for i := 1; i <= 40; i++ {
		s.memory("event", fmt.Sprintf("2026-10-%02d", (i-1)%28+1), fmt.Sprintf("Souvenir ancien entièrement fictif numéro %d.", i), nil)
	}
	fmt.Println("Fictional web fixture created.")
}
