package memory

import (
	"context"
	"database/sql"
	"time"
)

// ProfileUpdate groups the changes made in one identity form. Attribute patches
// carry only the new value: type, subject, context, period, properties and
// original evidence always come from the stored assertion.
type ProfileUpdate struct {
	RequestKey string              `json:"request_key"`
	ID         string              `json:"id"`
	Identity   *ProfileIdentity    `json:"identity,omitempty"`
	Create     []ProfileCreation   `json:"create,omitempty"`
	Update     []ProfileCorrection `json:"update,omitempty"`
	Delete     []ProfileDeletion   `json:"delete,omitempty"`
	Source     Source              `json:"source"`
}
type ProfileIdentity struct {
	ExpectedVersion int64       `json:"expected_version"`
	Name            string      `json:"name,omitempty"`
	GivenNames      *GivenNames `json:"given_names,omitempty"`
	FamilyName      *string     `json:"family_name,omitempty"`
	Aliases         *[]string   `json:"aliases,omitempty"`
}
type ProfileCreation struct {
	Type  string `json:"type"`
	Value any    `json:"value"`
}
type ProfileCorrection struct {
	ID              string `json:"id"`
	ExpectedVersion int64  `json:"expected_version"`
	Value           any    `json:"value"`
}
type ProfileDeletion struct {
	ID              string `json:"id"`
	ExpectedVersion int64  `json:"expected_version"`
}

// UpdateProfile applies every change of an identity form, or none of them.
func (s *SQLite) UpdateProfile(ctx context.Context, owner string, w ProfileUpdate) (DomainReceipt, error) {
	return domainWrite(s, ctx, owner, "web/profile", w.RequestKey, w, w.Source, func(ctx context.Context, tx *sql.Tx) ([]GraphChange, error) {
		if _, err := activeEntity(ctx, tx, owner, w.ID); err != nil {
			return nil, err
		}
		out := []GraphChange{}
		if i := w.Identity; i != nil {
			if i.ExpectedVersion < 1 || (i.Name == "" && i.GivenNames == nil && i.FamilyName == nil && i.Aliases == nil) {
				return nil, Fail("INVALID_INPUT", "Supply expected_version and an identity change.")
			}
			out = append(out, GraphChange{Action: "update_entity", ID: w.ID, ExpectedVersion: i.ExpectedVersion, Name: i.Name, GivenNames: i.GivenNames, FamilyName: i.FamilyName, Aliases: i.Aliases})
		}
		// Validate here to report the precise cause; the batch only reports an
		// incompatible graph.
		check := func(id string, content AssertionContent) error {
			a, err := prepareAssertion(content.write(id, w.Source), time.Now())
			if err != nil {
				return err
			}
			return validateAssertionEntities(ctx, tx, owner, a)
		}
		seen := map[string]bool{}
		stored := func(id string, version int64) (Assertion, error) {
			if err := domainTarget("assertion", id, version, seen, "assertion"); err != nil {
				return Assertion{}, err
			}
			a, err := sqliteAssertion(ctx, tx, owner, id)
			if err != nil {
				return Assertion{}, err
			}
			if a.Kind != "attribute" || a.SubjectID != w.ID {
				return Assertion{}, Fail("INVALID_INPUT", "Only attributes of this identity can be changed here.")
			}
			if a.Version != version {
				return Assertion{}, Conflict()
			}
			return a, nil
		}
		for _, v := range w.Update {
			a, err := stored(v.ID, v.ExpectedVersion)
			if err != nil {
				return nil, err
			}
			content := AssertionContent{Kind: a.Kind, Type: a.Type, SubjectID: a.SubjectID, Value: v.Value, Properties: a.Properties, ContextID: a.ContextID, PeriodLabel: a.PeriodLabel, ValidFrom: a.ValidFrom, ValidTo: a.ValidTo}
			if err = check(v.ID, content); err != nil {
				return nil, err
			}
			out = append(out, GraphChange{Action: "update_assertion", ID: v.ID, ExpectedVersion: v.ExpectedVersion, Assertion: &content})
		}
		for _, v := range w.Create {
			id, content := UUID(), AssertionContent{Kind: "attribute", Type: v.Type, SubjectID: w.ID, Value: v.Value}
			if err := check(id, content); err != nil {
				return nil, err
			}
			out = append(out, GraphChange{Action: "create_assertion", ID: id, Assertion: &content})
		}
		// Purges come last: the audit stops recording sources once one has run.
		for _, v := range w.Delete {
			if _, err := stored(v.ID, v.ExpectedVersion); err != nil {
				return nil, err
			}
			out = append(out, GraphChange{Action: "purge_assertion", ID: v.ID, ExpectedVersion: v.ExpectedVersion})
		}
		return out, nil
	})
}
