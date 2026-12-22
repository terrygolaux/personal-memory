package memory

import "context"

var familyRelationTypes = map[string]string{
	"EST_PARENT_DE": "children", "PARENT_OF": "children",
	"EST_FRERE_OU_SOEUR_DE": "siblings", "SIBLING_OF": "siblings",
	"EST_MARIE_AVEC": "partners", "MARRIED_TO": "partners", "EST_EN_COUPLE_AVEC": "partners",
	"EST_DIVORCE_DE": "partners", "A_CONCLU_PACS_AVEC": "partners",
}

// FamilyRelationGroup classifies the explicit relationships read by the family tree.
func FamilyRelationGroup(kind string) string {
	return familyRelationTypes[kind]
}

// FamilyReader reads explicit family links, biographical attributes and vital places.
// It is independent of the general graph's display and profile budgets.
type FamilyReader interface {
	FamilyPage(context.Context, string, string, string) (FamilyPage, error)
}

type FamilyPage struct {
	Entity          Entity      `json:"entity"`
	Assertions      []Assertion `json:"assertions"`
	RelatedEntities []Entity    `json:"related_entities"`
	NextCursor      string      `json:"next_cursor,omitempty"`
}
