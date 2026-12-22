package memory

import (
	"context"
	"database/sql"
	"encoding/json"
	"math"
	"strings"
	"time"
	"unicode/utf8"
)

const giftContributionType = "CONTRIBUE_AU_CADEAU"

type CommonGiftRevision struct {
	RequestKey      string                     `json:"request_key"`
	ID              string                     `json:"id"`
	ExpectedVersion int64                      `json:"expected_version"`
	RecipientID     string                     `json:"recipient_id"`
	PropertyChanges map[string]any             `json:"property_changes,omitempty"`
	Contributions   *GiftContributionsRevision `json:"contributions,omitempty"`
	Source          Source                     `json:"source"`
}

type GiftContributionsRevision struct {
	ExpectedVersions map[string]int64         `json:"expected_versions"`
	Changes          []GiftContributionChange `json:"changes"`
}

type GiftContributionChange struct {
	ID      string          `json:"id,omitempty"`
	DonorID string          `json:"donor_id,omitempty"`
	Part    json.RawMessage `json:"part,omitempty"` // omitted preserves the amount, null clears it
	Remove  bool            `json:"remove,omitempty"`
}

// ValidGiftPeriod checks a gift's occasion and year. Both are optional.
func ValidGiftPeriod(properties map[string]any) bool {
	if value, ok := properties["occasion"]; ok {
		occasion, text := value.(string)
		if !text || strings.TrimSpace(occasion) == "" || utf8.RuneCountInString(occasion) > 160 {
			return false
		}
	}
	if value, ok := properties["annee"]; ok {
		number, numeric := value.(json.Number)
		year, err := number.Float64()
		return numeric && err == nil && year >= 1 && year <= 9999 && year == math.Trunc(year)
	}
	return true
}

func (s *SQLite) ReviseCommonGift(ctx context.Context, owner string, w CommonGiftRevision) (DomainReceipt, error) {
	if !ValidID(w.ID) || !ValidID(w.RecipientID) || w.ExpectedVersion < 1 {
		return DomainReceipt{}, invalidGiftRevision()
	}
	return domainWrite(s, ctx, owner, "graph-web/gift/revise", w.RequestKey, w, w.Source, func(ctx context.Context, tx *sql.Tx) ([]GraphChange, error) {
		gift, err := sqliteAssertion(ctx, tx, owner, w.ID)
		if err != nil {
			return nil, err
		}
		if gift.Version != w.ExpectedVersion {
			return nil, Conflict()
		}
		if gift.Kind != "relation" || gift.Type != "A_PRIS_CADEAU_POUR" || gift.ContextID == "" {
			return nil, invalidGiftRevision()
		}
		common, err := activeEntity(ctx, tx, owner, gift.ContextID)
		if err != nil {
			return nil, err
		}
		if common.Kind != "cadeau_commun" {
			return nil, invalidGiftRevision()
		}

		var changes []GraphChange
		if gift.ObjectID != w.RecipientID || len(w.PropertyChanges) != 0 {
			content := giftAssertionContent(gift)
			content.ObjectID = w.RecipientID
			if len(w.PropertyChanges) != 0 {
				raw, err := patchAssertionProperties(json.RawMessage(JSON(gift.Properties)), json.RawMessage(JSON(w.PropertyChanges)))
				if err != nil {
					return nil, err
				}
				content.Properties = nil
				if err = decodeGraphJSON(raw, &content.Properties); err != nil {
					return nil, err
				}
			}
			name, _ := content.Properties["cadeau"].(string)
			if strings.TrimSpace(name) == "" || !ValidGiftPeriod(content.Properties) {
				return nil, invalidGiftRevision()
			}
			changes = append(changes, giftAssertionUpdate(gift, content))
		}
		if w.Contributions != nil {
			contributions, err := reviseGiftContributions(ctx, tx, owner, gift, *w.Contributions)
			if err != nil {
				return nil, err
			}
			changes = append(changes, contributions...)
		}
		return changes, nil
	})
}

func reviseGiftContributions(ctx context.Context, tx *sql.Tx, owner string, gift Assertion, w GiftContributionsRevision) ([]GraphChange, error) {
	if len(w.Changes) == 0 || len(w.Changes) > 50 || w.ExpectedVersions == nil {
		return nil, invalidGiftRevision()
	}
	now := time.Now().UTC().Truncate(time.Second)
	query := GraphQuery{Kind: "relation", Type: giftContributionType, ObjectID: gift.ContextID, At: now.Format(time.RFC3339), Limit: 50}
	current := map[string]Assertion{}
	counts := map[string]int{}
	for {
		page, err := sqliteSearchGraph(ctx, tx, owner, query)
		if err != nil {
			return nil, err
		}
		for _, contribution := range page.Items {
			if contribution.SubjectID == gift.SubjectID {
				continue
			}
			if w.ExpectedVersions[contribution.ID] != contribution.Version {
				return nil, Conflict()
			}
			current[contribution.ID] = contribution
			counts[contribution.SubjectID]++
		}
		if page.NextCursor == "" {
			break
		}
		query.Cursor = page.NextCursor
	}
	if len(current) != len(w.ExpectedVersions) {
		return nil, Conflict()
	}

	changes := make([]GraphChange, 0, len(w.Changes))
	seen := map[string]bool{}
	newDonors := map[string]bool{}
	total := len(current)
	for _, change := range w.Changes {
		old, exists := current[change.ID]
		if change.ID != "" && (!exists || seen[change.ID]) {
			return nil, invalidGiftRevision()
		}
		if exists {
			seen[change.ID] = true
		}
		if change.Remove {
			if !exists || change.DonorID != "" || change.Part != nil {
				return nil, invalidGiftRevision()
			}
			content := giftAssertionContent(old)
			// ValidTo is inclusive to the second. Preserve a period even if
			// the contribution started during this same second.
			content.ValidTo = max(now.Add(-time.Second).Format(time.RFC3339), old.TimeStart)
			changes = append(changes, giftAssertionUpdate(old, content))
			counts[old.SubjectID]--
			total--
			continue
		}
		content := AssertionContent{Kind: "relation", Type: giftContributionType, ObjectID: gift.ContextID}
		if exists {
			content = giftAssertionContent(old)
		}
		if change.DonorID != "" && change.DonorID != old.SubjectID {
			if !ValidID(change.DonorID) || change.DonorID == gift.SubjectID {
				return nil, invalidGiftRevision()
			}
			donor, err := activeEntity(ctx, tx, owner, change.DonorID)
			if err != nil {
				return nil, err
			}
			if !oneOf(donor.Kind, "person", "foyer") {
				return nil, invalidGiftRevision()
			}
			content.SubjectID = donor.ID
			if exists {
				counts[old.SubjectID]--
			}
			counts[donor.ID]++
			newDonors[donor.ID] = true
		}
		if content.SubjectID == "" || exists && content.SubjectID == old.SubjectID && change.Part == nil {
			return nil, invalidGiftRevision()
		}
		if change.Part != nil {
			if err := setGiftContributionPart(&content, change.Part); err != nil {
				return nil, err
			}
		}
		if exists {
			changes = append(changes, giftAssertionUpdate(old, content))
		} else {
			changes = append(changes, GraphChange{Action: "create_assertion", Assertion: &content})
			total++
		}
	}
	for donor := range newDonors {
		if counts[donor] > 1 {
			return nil, invalidGiftRevision()
		}
	}
	if total > max(16, len(current)) {
		return nil, invalidGiftRevision()
	}
	return changes, nil
}

func setGiftContributionPart(content *AssertionContent, part json.RawMessage) error {
	if string(part) == "null" {
		delete(content.Properties, "part_eur")
		return nil
	}
	var value any
	if err := decodeGraphJSON(part, &value); err != nil {
		return err
	}
	number, ok := value.(json.Number)
	if !ok {
		return Fail("INVALID_PROPERTY", "Invalid contribution amount.")
	}
	if amount, err := number.Float64(); err != nil || amount < 0 {
		return Fail("INVALID_PROPERTY", "Invalid contribution amount.")
	}
	if content.Properties == nil {
		content.Properties = make(map[string]any)
	}
	content.Properties["part_eur"] = number
	return nil
}

func giftAssertionContent(a Assertion) AssertionContent {
	return AssertionContent{Kind: a.Kind, Type: a.Type, SubjectID: a.SubjectID, ObjectID: a.ObjectID,
		ContextID: a.ContextID, Properties: a.Properties, PeriodLabel: a.PeriodLabel, ValidFrom: a.ValidFrom, ValidTo: a.ValidTo}
}

func giftAssertionUpdate(a Assertion, content AssertionContent) GraphChange {
	return GraphChange{Action: "update_assertion", ID: a.ID, ExpectedVersion: a.Version, Assertion: &content}
}

func invalidGiftRevision() error {
	return Fail("INVALID_GIFT", "Invalid shared gift or contributors.")
}
