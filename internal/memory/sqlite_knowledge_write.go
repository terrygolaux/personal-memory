package memory

import (
	"context"
	"database/sql"
	"strings"
)

var _ KnowledgeStore = (*SQLite)(nil)

func knowledgeLabel(e Entity) EntityLabel {
	return EntityLabel{ID: e.ID, Name: e.Name, Kind: e.Kind, Status: e.Status}
}

func validateKnowledgeEntities(bindings []KnowledgeEntity, writing bool) error {
	if len(bindings) > 20 {
		return Fail("INVALID_INPUT", "Use at most 20 identity bindings.")
	}
	seen := map[string]bool{}
	for _, b := range bindings {
		if b.Create && b.Name == "" {
			b.Name = personName(b.GivenNames, b.FamilyName, nil)
		}
		if (!b.Create && (len(b.GivenNames) != 0 || b.FamilyName != "")) || !validGraphName(b.Ref) || seen[b.Ref] || (b.ID == "") == (b.Name == "") ||
			(b.ID != "" && (!ValidID(b.ID) || b.Kind != "" || b.Create)) ||
			(b.Name != "" && !textValid(b.Name, 160)) || (b.Kind != "" && !validGraphName(b.Kind)) ||
			(b.Create && (!writing || b.Kind == "")) {
			return Fail("INVALID_INPUT", "Use distinct refs with either a verified UUID or exact name and optional kind. Explicit creation requires a name/kind and is forbidden in reads.")
		}
		seen[b.Ref] = true
	}
	return nil
}

// Both reads and writes resolve within their transaction. No fuzzy match or
// prefix ever chooses an identity, and creation never silently reuses a homonym.
func resolveKnowledgeEntities(ctx context.Context, tx *sql.Tx, owner string, bindings []KnowledgeEntity) ([]KnowledgeResolution, map[string]string, []GraphChange, error) {
	out := []KnowledgeResolution{}
	ids := map[string]string{}
	creates := []GraphChange{}
	newNames := map[string]bool{}
	for _, b := range bindings {
		if b.Create && b.Name == "" {
			b.Name = personName(b.GivenNames, b.FamilyName, nil)
		}
		r := KnowledgeResolution{Ref: b.Ref}
		id := b.ID
		var err error
		if id == "" && !b.allowHomonym {
			id, err = resolveProfileEntity(ctx, tx, owner, EntityProfileQuery{Name: strings.TrimSpace(b.Name), Kind: b.Kind})
		}
		if b.Create {
			if b.allowHomonym || Code(err) == "NOT_FOUND" {
				if !b.allowHomonym {
					nameKey := b.Kind + ":" + strings.ToLower(strings.TrimSpace(b.Name))
					if newNames[nameKey] {
						return nil, nil, nil, Fail("ENTITY_CONFLICT", "Two new bindings name the same identity; use one shared ref.")
					}
					newNames[nameKey] = true
				}
				id, err = UUID(), nil
				creates = append(creates, GraphChange{Action: "create_entity", Ref: b.Ref, ID: id, Kind: b.Kind, Name: strings.TrimSpace(b.Name), GivenNames: &b.GivenNames, FamilyName: &b.FamilyName})
				r.Entity = &EntityLabel{ID: id, Name: strings.TrimSpace(b.Name), Kind: b.Kind, Status: "active"}
			} else if err == nil {
				r.Error = "ENTITY_CONFLICT"
			}
		}
		if err != nil {
			if Code(err) != "NOT_FOUND" && Code(err) != "AMBIGUOUS_ENTITY" {
				return nil, nil, nil, err
			}
			r.Error = Code(err)
		}
		if r.Entity == nil && id != "" && err == nil {
			e, eerr := sqliteEntity(ctx, tx, owner, id)
			if eerr != nil {
				if Code(eerr) != "NOT_FOUND" {
					return nil, nil, nil, eerr
				}
				r.Error = "NOT_FOUND"
			} else {
				label := knowledgeLabel(e)
				r.Entity = &label
				if e.MergedInto != "" {
					r.Error = "ENTITY_MERGED"
				}
			}
		}
		if r.Error == "AMBIGUOUS_ENTITY" {
			query := `SELECT id FROM entities WHERE owner=? AND (name_normalized=? OR EXISTS(SELECT 1 FROM entity_aliases a WHERE a.owner=entities.owner AND a.entity_id=entities.id AND a.name_normalized=?))`
			args := []any{owner, strings.ToLower(strings.TrimSpace(b.Name)), strings.ToLower(strings.TrimSpace(b.Name))}
			if b.Kind != "" {
				query += " AND kind=?"
				args = append(args, b.Kind)
			}
			rows, e := tx.QueryContext(ctx, query+" ORDER BY id LIMIT 6", args...)
			if e != nil {
				return nil, nil, nil, e
			}
			candidates := []string{}
			for rows.Next() {
				var candidate string
				if e = rows.Scan(&candidate); e != nil {
					break
				}
				candidates = append(candidates, candidate)
			}
			if e == nil {
				e = rows.Err()
			}
			rows.Close()
			if e != nil {
				return nil, nil, nil, e
			}
			r.HasMore = len(candidates) > 5
			for i, candidate := range candidates {
				if i == 5 {
					break
				}
				e, eerr := sqliteEntity(ctx, tx, owner, candidate)
				if eerr != nil {
					return nil, nil, nil, eerr
				}
				r.Candidates = append(r.Candidates, knowledgeLabel(e))
			}
		}
		if r.Error == "" {
			ids[b.Ref] = id
		}
		// Bound the entire resolution section even for many homonyms with long
		// Unicode names; omitted candidates remain explicitly discoverable.
		for len(r.Candidates) > 0 && len(JSON(r)) > 20000/max(1, len(bindings)) {
			r.Candidates = r.Candidates[:len(r.Candidates)-1]
			r.HasMore = true
		}
		out = append(out, r)
	}
	return out, ids, creates, nil
}

func knowledgeReference(value string, resolutions []KnowledgeResolution, ids map[string]string) (string, error) {
	if strings.HasPrefix(value, "$") {
		ref := strings.TrimPrefix(value, "$")
		if id := ids[ref]; id != "" {
			return id, nil
		}
		for _, r := range resolutions {
			if r.Ref == ref {
				return "", Fail(r.Error, "Resolve the identity binding before using it; inspect resolutions and candidates.")
			}
		}
		return "", Fail("INVALID_REFERENCE", "Unknown identity binding.")
	}
	if !ValidID(value) {
		return "", Fail("INVALID_REFERENCE", "Use a verified UUID or $entity binding.")
	}
	return value, nil
}

// checkRecordedReferences resolves assertion types and all endpoints before
// SQLite foreign keys run, so a rejected recording stays actionable
// (UNKNOWN_TYPE, NOT_FOUND…). Types and identities created in the same batch
// are valid dependencies; the final graph is still validated on execution.
func checkRecordedReferences(ctx context.Context, tx *sql.Tx, owner string, changes []GraphChange) error {
	defined, created := map[string]bool{}, map[string]bool{}
	for _, c := range changes {
		switch c.Action {
		case "define_type":
			defined[c.Category+":"+c.Name] = true
		case "create_entity":
			created[c.ID] = true
		}
	}
	for _, c := range changes {
		endpoints := []string{}
		if a := c.Assertion; a != nil {
			if !defined[a.Kind+":"+a.Type] {
				if _, err := activeGraphType(ctx, tx, owner, a.Kind, a.Type); err != nil {
					return err
				}
			}
			endpoints = append(endpoints, a.SubjectID, a.ObjectID, a.ContextID)
		}
		if c.Memory != nil {
			for _, link := range c.Memory.Entities {
				endpoints = append(endpoints, link.ID)
			}
		}
		for _, id := range endpoints {
			if id == "" || created[id] {
				continue
			}
			if _, err := activeEntity(ctx, tx, owner, id); err != nil {
				return err
			}
		}
	}
	return nil
}
