package server

import (
	"context"
	"encoding/json"
	"personal-memory/internal/memory"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

const shareGiftType = "A_PRIS_CADEAU_POUR"
const shareContributionType = "CONTRIBUE_AU_CADEAU"

var shareFieldName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

type giftShareSettings struct {
	Root            string   `json:"root,omitempty"`
	AdditionalRoots []string `json:"additional_roots,omitempty"`
	Occasion        string   `json:"occasion"`
	Year            int      `json:"year"`
	Included        []string `json:"included,omitempty"`
	Excluded        []string `json:"excluded,omitempty"`
	Fields          []string `json:"fields"`
}

type sharedGifts struct {
	Labels        map[string]shareIdentity `json:"labels"`
	Assignments   []shareFact              `json:"assignments"`
	Contributions map[string][]shareFact   `json:"contributions"`
	FieldLabels   map[string]string        `json:"field_labels,omitempty"`
}

func validShareIDs(ids []string) bool {
	for _, id := range ids {
		if !memory.ValidID(id) {
			return false
		}
	}
	return true
}

func readGiftSharePages(ctx context.Context, reader memory.EntityProfileReader, owner, id, at string, filter memory.ExplorationFilters, consume func(memory.EntityDetail)) error {
	query := memory.EntityProfileQuery{ID: id, Sections: []string{"assertions"}, GraphLimit: 50, Exploration: &filter, At: at}
	seen := map[string]bool{}
	for {
		page, err := reader.EntityProfile(ctx, owner, query)
		if err != nil {
			return err
		}
		if page.Assertions == nil || page.Entity.ID != id {
			return invalidShare()
		}
		consume(page)
		query.GraphCursor = page.Assertions.NextCursor
		if query.GraphCursor == "" {
			return nil
		}
		if seen[query.GraphCursor] {
			return memory.Fail("UNAVAILABLE", "Gift pagination did not advance.")
		}
		seen[query.GraphCursor] = true
	}
}

func shareScalar(value any) bool {
	switch value.(type) {
	case string, bool, json.Number, float64, int, int64:
		return true
	default:
		return false
	}
}

func projectSharedGifts(ctx context.Context, store memory.Store, owner string, share memory.GraphShare) (sharedView, error) {
	var settings giftShareSettings
	if !decodeShareSettings(share.Settings, &settings) || settings.Occasion == "" ||
		settings.Occasion != strings.TrimSpace(settings.Occasion) || utf8.RuneCountInString(settings.Occasion) > 160 ||
		settings.Year < 1 || settings.Year > 9999 || settings.Fields == nil || len(settings.Fields) > 34 || !validShareIDs(settings.Excluded) ||
		len(settings.AdditionalRoots) > 15 || !validShareIDs(settings.AdditionalRoots) || !validShareIDs(settings.Included) {
		return sharedView{}, invalidShare()
	}
	byRecipient := settings.Root == ""
	anchors := settings.Included
	if byRecipient {
		if len(anchors) == 0 || len(settings.AdditionalRoots) != 0 {
			return sharedView{}, invalidShare()
		}
	} else {
		if !memory.ValidID(settings.Root) {
			return sharedView{}, invalidShare()
		}
		anchors = append([]string{settings.Root}, settings.AdditionalRoots...)
	}
	fields := map[string]bool{"cadeau": true}
	for _, field := range settings.Fields {
		if !shareFieldName.MatchString(field) {
			return sharedView{}, invalidShare()
		}
		fields[field] = true
	}
	reader, ok := store.(memory.EntityProfileReader)
	if !ok {
		return sharedView{}, memory.Fail("UNAVAILABLE", "Shared gifts are unavailable.")
	}
	hidden := map[string]bool{}
	for _, id := range settings.Excluded {
		hidden[id] = true
	}
	allowed := map[string]bool{}
	for _, id := range settings.Included {
		allowed[id] = true
	}
	filter := memory.ExplorationFilters{
		Relations: []string{shareGiftType}, Direction: "out",
		Properties: []memory.ExplorationProperty{
			{Type: shareGiftType, Name: "occasion", Op: "eq", Value: settings.Occasion},
			{Type: shareGiftType, Name: "annee", Op: "eq", Value: strconv.Itoa(settings.Year)},
		},
	}
	if byRecipient {
		filter.Direction = "in"
	}
	data := sharedGifts{Labels: map[string]shareIdentity{}, Assignments: []shareFact{}, Contributions: map[string][]shareFact{}}
	privateLabels := map[string]shareIdentity{}
	common := map[string]bool{}
	addLabels := func(page memory.EntityDetail) {
		e := page.Entity
		privateLabels[e.ID] = shareIdentity{ID: e.ID, Name: e.Name, Kind: e.Kind}
		for _, e := range page.RelatedEntities {
			privateLabels[e.ID] = shareIdentity{ID: e.ID, Name: e.Name, Kind: e.Kind}
		}
	}
	var names []string
	seen := map[string]bool{}
	for _, rootID := range anchors {
		if seen[rootID] {
			return sharedView{}, invalidShare()
		}
		seen[rootID] = true
		err := readGiftSharePages(ctx, reader, owner, rootID, "", filter, func(page memory.EntityDetail) {
			addLabels(page)
			for _, a := range page.Assertions.Items {
				endpoint := a.SubjectID
				if byRecipient {
					endpoint = a.ObjectID
				}
				if a.Type != shareGiftType || endpoint != rootID || hidden[a.ObjectID] || len(allowed) != 0 && !allowed[a.ObjectID] {
					continue
				}
				gift := shareFact{ID: a.ID, SubjectID: a.SubjectID, ObjectID: a.ObjectID, Properties: map[string]any{}}
				if privateLabels[a.ContextID].Kind == "cadeau_commun" {
					gift.ContextID = a.ContextID
					common[a.ContextID] = true
				}
				for name, value := range a.Properties {
					if fields[name] && shareScalar(value) {
						gift.Properties[name] = value
					}
				}
				data.Assignments = append(data.Assignments, gift)
			}
		})
		if err != nil {
			return sharedView{}, err
		}
		root := privateLabels[rootID]
		if !isGiftDonor(root.Kind) {
			return sharedView{}, invalidShare()
		}
		if !byRecipient {
			data.Labels[rootID] = root
			names = append(names, root.Name)
		}
	}
	for _, gift := range data.Assignments {
		if donor, ok := privateLabels[gift.SubjectID]; ok {
			data.Labels[donor.ID] = donor
		}
		if recipient, ok := privateLabels[gift.ObjectID]; ok {
			data.Labels[recipient.ID] = recipient
		}
	}
	if byRecipient {
		visible := map[string]bool{}
		for _, gift := range data.Assignments {
			visible[gift.ObjectID] = true
		}
		for _, id := range anchors {
			if recipient, ok := data.Labels[id]; ok && visible[id] {
				names = append(names, recipient.Name)
			}
		}
		if len(names) == 0 {
			names = []string{"Cadeaux"}
		} else {
			names = []string{"Pour " + strings.Join(names, ", ")}
		}
	}
	current := time.Now().UTC().Format(time.RFC3339Nano)
	for id := range common {
		// A context label can contain information from a different assignment.
		// Its public title comes from the included assignments alone.
		data.Labels[id] = shareIdentity{ID: id, Kind: "cadeau_commun", Name: "Cadeau commun"}
		err := readGiftSharePages(ctx, reader, owner, id, current, memory.ExplorationFilters{Relations: []string{shareContributionType}, Direction: "in"}, func(page memory.EntityDetail) {
			addLabels(page)
			for _, a := range page.Assertions.Items {
				donor := privateLabels[a.SubjectID]
				if a.Type != shareContributionType || a.ObjectID != id || donor.ID == "" || hidden[donor.ID] {
					continue
				}
				part := shareFact{SubjectID: donor.ID}
				if value := a.Properties["part_eur"]; fields["part_eur"] && shareScalar(value) {
					part.Properties = map[string]any{"part_eur": value}
				}
				data.Contributions[id] = append(data.Contributions[id], part)
				data.Labels[donor.ID] = donor
			}
		})
		if err != nil {
			return sharedView{}, err
		}
	}
	// The guest uses the same property captions without loading the graph schema.
	if schema, ok := store.(memory.GraphStore); ok {
		page, err := schema.GraphSchema(ctx, owner, memory.SchemaQuery{Category: "relation", Name: shareGiftType, Limit: 1})
		if err != nil {
			return sharedView{}, err
		}
		data.FieldLabels = map[string]string{}
		for _, kind := range page.Items {
			for name, definition := range kind.Properties {
				if fields[name] && definition.Label != "" {
					data.FieldLabels[name] = definition.Label
				}
			}
		}
	}
	settings.Excluded = nil
	settings.Included = nil
	return sharedView{Label: strings.Join(names, ", ") + " · " + settings.Occasion + " " + strconv.Itoa(settings.Year), Settings: settings, Data: data}, nil
}
