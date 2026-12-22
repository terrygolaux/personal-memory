package server

import (
	"context"
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"unicode/utf8"

	"personal-memory/internal/memory"
)

type graphGiftWrite struct {
	RequestKey string `json:"request_key"`
	// Keep the original JSON field names for compatibility with existing clients.
	DonorID      string         `json:"household_id"`
	RecipientID  string         `json:"recipient_id"`
	ContextName  string         `json:"context_name,omitempty"`
	Properties   map[string]any `json:"properties"`
	DonorPart    *json.Number   `json:"household_part,omitempty"`
	Contributors []struct {
		ID   string       `json:"id"`
		Part *json.Number `json:"part,omitempty"`
	} `json:"contributors,omitempty"`
	Source memory.Source `json:"source"`
}

func isGiftDonor(kind string) bool {
	return kind == "foyer" || kind == "person"
}

func giftContextName(name string) string {
	name = strings.TrimSpace(name)
	if len(name) <= 160 {
		return name
	}
	end := 157
	for !utf8.RuneStart(name[end]) {
		end--
	}
	return strings.TrimSpace(name[:end]) + "…"
}

func contributionPart(part *json.Number) (map[string]any, error) {
	if part == nil {
		return nil, nil
	}
	value, err := part.Float64()
	if err != nil || value < 0 {
		return nil, memory.Fail("INVALID_PROPERTY", "Invalid contribution amount.")
	}
	return map[string]any{"part_eur": *part}, nil
}

func (b *graphWeb) reviseGift(ctx context.Context, w http.ResponseWriter, r *http.Request) {
	var input memory.CommonGiftRevision
	if !decodeGraphWrite(w, r, &input) {
		return
	}
	store, ok := b.store.(interface {
		ReviseCommonGift(context.Context, string, memory.CommonGiftRevision) (memory.DomainReceipt, error)
	})
	if !ok {
		graphError(w, 501, "UNSUPPORTED")
		return
	}
	input.Source.Client = "graph-web"
	_, err := store.ReviseCommonGift(ctx, b.c.Subject, input)
	graphWriteResult(w, map[string]string{"id": input.ID}, err)
}

func (b *graphWeb) writeGift(ctx context.Context, w http.ResponseWriter, r *http.Request) {
	var input graphGiftWrite
	if !decodeGraphWrite(w, r, &input) {
		return
	}
	name, _ := input.Properties["cadeau"].(string)
	occasion, _ := input.Properties["occasion"].(string)
	number, _ := input.Properties["annee"].(json.Number)
	year, yearErr := strconv.Atoi(number.String())
	shared := len(input.Contributors) != 0
	contextName := giftContextName(input.ContextName)
	if !memory.ValidID(input.RequestKey) || !memory.ValidID(input.DonorID) || !memory.ValidID(input.RecipientID) ||
		strings.TrimSpace(name) == "" || strings.TrimSpace(occasion) == "" || yearErr != nil || year < 1 || year > 9999 ||
		len(input.Contributors) > 16 || shared != (contextName != "") || !shared && input.DonorPart != nil {
		graphError(w, 400, "INVALID_GIFT")
		return
	}
	store, ok := b.store.(interface {
		memory.EntityProfileReader
		DomainRecord(context.Context, string, memory.DomainRecord) (memory.DomainReceipt, error)
	})
	if !ok {
		graphError(w, 501, "UNSUPPORTED")
		return
	}
	donor, err := store.EntityProfile(ctx, b.c.Subject, memory.EntityProfileQuery{ID: input.DonorID, Sections: []string{"identity"}})
	if err != nil {
		graphWriteResult(w, nil, err)
		return
	}
	if !isGiftDonor(donor.Entity.Kind) || donor.Entity.MergedInto != "" {
		graphError(w, 400, "INVALID_GIFT")
		return
	}
	input.Source.Client = "graph-web"
	record := memory.DomainRecord{RequestKey: input.RequestKey, Source: input.Source}
	gift := memory.DomainNewAssertion{Ref: "gift", AssertionContent: memory.AssertionContent{
		Kind: "relation", Type: "A_PRIS_CADEAU_POUR", SubjectID: input.DonorID,
		ObjectID: input.RecipientID, Properties: input.Properties,
	}}
	if shared {
		record.Entities = []memory.DomainBinding{{Ref: "common_gift", Create: &memory.DomainNewEntity{Kind: "cadeau_commun", Name: contextName}}}
		gift.ContextID = "$common_gift"
	}
	record.Assertions = append(record.Assertions, gift)
	if shared {
		add := func(id string, part *json.Number) error {
			properties, err := contributionPart(part)
			if err != nil {
				return err
			}
			record.Assertions = append(record.Assertions, memory.DomainNewAssertion{AssertionContent: memory.AssertionContent{
				Kind: "relation", Type: "CONTRIBUE_AU_CADEAU", SubjectID: id, ObjectID: "$common_gift", Properties: properties,
			}})
			return nil
		}
		if err := add(input.DonorID, input.DonorPart); err != nil {
			graphWriteResult(w, nil, err)
			return
		}
		seen := map[string]bool{input.DonorID: true}
		for _, donor := range input.Contributors {
			if !memory.ValidID(donor.ID) || seen[donor.ID] {
				graphError(w, 400, "INVALID_GIFT")
				return
			}
			seen[donor.ID] = true
			if err := add(donor.ID, donor.Part); err != nil {
				graphWriteResult(w, nil, err)
				return
			}
		}
	}
	receipt, err := store.DomainRecord(ctx, b.c.Subject, record)
	if err != nil {
		graphWriteResult(w, nil, err)
		return
	}
	result := map[string]string{}
	for _, object := range receipt.Objects {
		switch object.Ref {
		case "gift":
			result["id"] = object.ID
		case "common_gift":
			result["context_id"] = object.ID
		}
	}
	if result["id"] == "" || shared && result["context_id"] == "" {
		graphError(w, 503, "UNAVAILABLE")
		return
	}
	graphWriteResult(w, result, nil)
}
