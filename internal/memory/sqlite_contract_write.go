package memory

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"strings"
)

// Read/modify/write and receipt lookup share the writer transaction. In
// particular, retry hashing uses the original patch, never a hydrated object.
func domainWrite(s *SQLite, ctx context.Context, owner, operation, key string, input any, source Source, build func(context.Context, *sql.Tx) ([]GraphChange, error)) (DomainReceipt, error) {
	if !ValidID(key) || len(JSON(input)) > 24000 {
		return DomainReceipt{}, Fail("INVALID_INPUT", "Supply a request_key UUID and at most 24000 input bytes.")
	}
	if err := ValidateSource(source); err != nil {
		return DomainReceipt{}, err
	}
	hash := canonicalHash(struct {
		Operation string
		Input     any
	}{operation, input})
	return sqliteTransaction(s, ctx, true, func(ctx context.Context, tx *sql.Tx) (DomainReceipt, error) {
		cached, err := sqliteReceipt(ctx, tx, owner, key, hash)
		if err != nil {
			return DomainReceipt{}, err
		}
		if cached != "" {
			var out DomainReceipt
			err = decodeGraphJSON([]byte(cached), &out)
			return out, err
		}
		changes, err := build(ctx, tx)
		if err != nil {
			return DomainReceipt{}, err
		}
		if len(changes) < 1 || len(changes) > 50 {
			return DomainReceipt{}, Fail("INVALID_INPUT", "Create or change 1–50 objects per transaction.")
		}
		// Hydrated patches may be larger than their input. Do not apply the legacy
		// input budget to existing content; the input and object count are bounded.
		set, err := resolveChanges(ChangeSet{Source: source, Changes: changes})
		if err != nil {
			return DomainReceipt{}, err
		}
		if _, err = executeChanges(ctx, tx, owner, set, key); err != nil {
			return DomainReceipt{}, err
		}
		revision, err := graphClock(ctx, tx, owner)
		if err != nil {
			return DomainReceipt{}, err
		}
		out := DomainReceipt{Revision: revision, Objects: []KnowledgeObject{}, Deleted: operation == "domain-v1/delete"}
		for _, c := range set.Changes {
			category := strings.TrimPrefix(strings.TrimPrefix(strings.TrimPrefix(c.Action, "create_"), "update_"), "purge_")
			id, version := c.ID, c.ExpectedVersion+1
			if out.Deleted {
				version = c.ExpectedVersion
			}
			if c.Action == "define_type" {
				category, id, version = "type", c.Category+":"+c.Name, 1
			}
			out.Objects = append(out.Objects, KnowledgeObject{Ref: c.Ref, Category: category, ID: id, Version: version})
		}
		if err = sqliteSaveReceipt(ctx, tx, owner, key, hash, "domain:"+key, out); err != nil {
			return DomainReceipt{}, err
		}
		return out, nil
	})
}

func (s *SQLite) DomainRecord(ctx context.Context, owner string, w DomainRecord) (DomainReceipt, error) {
	return domainWrite(s, ctx, owner, "domain-v1/record", w.RequestKey, w, w.Source, func(ctx context.Context, tx *sql.Tx) ([]GraphChange, error) {
		bindings := make([]KnowledgeEntity, 0, len(w.Entities))
		for _, b := range w.Entities {
			k := KnowledgeEntity{Ref: b.Ref, ID: b.ID, Name: b.Name, Kind: b.Kind}
			if b.Create != nil {
				if b.ID != "" || b.Name != "" || b.Kind != "" {
					return nil, Fail("INVALID_INPUT", "A creation cannot also select an existing identity.")
				}
				if b.Create.AllowHomonym && b.Create.Kind != "person" {
					return nil, Fail("INVALID_INPUT", "allow_homonym is only supported when creating a person.")
				}
				k.Name, k.Kind, k.Create = b.Create.Name, b.Create.Kind, true
				k.GivenNames, k.FamilyName = b.Create.GivenNames, b.Create.FamilyName
				k.allowHomonym = b.Create.AllowHomonym
				if k.Name == "" {
					k.Name = personName(k.GivenNames, k.FamilyName, nil)
					if k.Name == "" && len(b.Create.Aliases) > 0 {
						k.Name = b.Create.Aliases[0]
					}
				}
			}
			bindings = append(bindings, k)
		}
		if err := validateKnowledgeEntities(bindings, true); err != nil {
			return nil, err
		}
		resolutions, ids, creates, err := resolveKnowledgeEntities(ctx, tx, owner, bindings)
		if err != nil {
			return nil, err
		}
		for i, r := range resolutions {
			if r.Error != "" {
				message := "No changes saved. Resolve the identity using search_entities or read_objects."
				if bindings[i].Create && bindings[i].Kind == "person" && (r.Error == "ENTITY_CONFLICT" || r.Error == "AMBIGUOUS_ENTITY") {
					message = "The proposed person name already matches an existing name or alias. No changes saved. Inspect matches with search_entities. Use create.allow_homonym only if the evidence establishes a distinct new person."
				}
				return nil, &Error{Code: r.Error, Message: message, Details: resolutions}
			}
		}
		changes := []GraphChange{}
		// Entity kinds precede relation/attribute definitions, irrespective of input order.
		for _, entityTypes := range []bool{true, false} {
			for _, d := range w.Definitions {
				if (d.Category == "entity") == entityTypes {
					copy := d
					changes = append(changes, GraphChange{Action: "define_type", Category: d.Category, Name: d.Name, Definition: &copy})
				}
			}
		}
		for i := range creates {
			for _, b := range w.Entities {
				if b.Ref == creates[i].Ref && b.Create != nil {
					aliases := slices.Clone(b.Create.Aliases)
					creates[i].Aliases = &aliases
				}
			}
		}
		changes = append(changes, creates...)
		refs := map[string]bool{}
		for _, b := range w.Entities {
			refs[b.Ref] = true
		}
		claim := func(ref string) error {
			if ref == "" {
				return nil
			}
			if !validGraphName(ref) || refs[ref] {
				return Fail("INVALID_REFERENCE", "Use distinct local refs for entities and created objects.")
			}
			refs[ref] = true
			return nil
		}
		resolve := func(id string) (string, error) {
			if id == "" {
				return "", nil
			}
			return knowledgeReference(id, resolutions, ids)
		}
		for _, m := range w.Memories {
			if err = claim(m.Ref); err != nil {
				return nil, err
			}
			content := m.MemoryContent
			content.Entities = slices.Clone(content.Entities)
			for i := range content.Entities {
				content.Entities[i].ID, err = resolve(content.Entities[i].ID)
				if err != nil {
					return nil, err
				}
			}
			changes = append(changes, GraphChange{Action: "create_memory", Ref: m.Ref, Kind: m.Kind, Memory: &content})
		}
		for _, a := range w.Assertions {
			if err = claim(a.Ref); err != nil {
				return nil, err
			}
			content := a.AssertionContent
			for _, id := range []*string{&content.SubjectID, &content.ObjectID, &content.ContextID} {
				*id, err = resolve(*id)
				if err != nil {
					return nil, err
				}
			}
			changes = append(changes, GraphChange{Action: "create_assertion", Ref: a.Ref, Assertion: &content})
		}
		return changes, checkRecordedReferences(ctx, tx, owner, changes)
	})
}

func domainTarget(category, id string, version int64, seen map[string]bool, categories ...string) error {
	key := category + ":" + id
	if !slices.Contains(categories, category) || !ValidID(id) || version < 1 || seen[key] {
		return Fail("INVALID_INPUT", "Use supported categories, distinct IDs and positive expected_version values.")
	}
	seen[key] = true
	return nil
}

// Patch fields are deliberately closed; source, kind, type and status are never
// accepted here. Null clears optional strings or assertion properties.
func domainPatch(content any, patch map[string]json.RawMessage, category string) error {
	allowed := map[string]bool{"valid_from": true, "valid_to": true}
	if category == "memory" {
		allowed["text"] = false
		allowed["entities"] = false
		allowed["tags"] = false
		allowed["occurred_at"] = true
	} else {
		allowed["subject_id"] = false
		allowed["object_id"] = false
		allowed["value"] = false
		allowed["context_id"] = true
		allowed["period_label"] = true
		allowed["properties"] = true
	}
	if len(patch) == 0 {
		return Fail("INVALID_INPUT", "Supply at least one patch field.")
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal([]byte(JSON(content)), &raw); err != nil {
		return err
	}
	for field, value := range patch {
		if category == "assertion" && field == "properties" {
			merged, err := patchAssertionProperties(raw[field], value)
			if err != nil {
				return err
			}
			if merged == nil {
				delete(raw, field)
			} else {
				raw[field] = merged
			}
			continue
		}
		nullable, ok := allowed[field]
		if !ok || !json.Valid(value) || (bytes.Equal(bytes.TrimSpace(value), []byte("null")) && !nullable) {
			return &Error{Code: "INVALID_INPUT", Message: "Unsupported patch field or null value. Only optional dates/context/period may be cleared.", Details: map[string]any{"field": field}}
		}
		if bytes.Equal(bytes.TrimSpace(value), []byte("null")) {
			delete(raw, field)
		} else {
			raw[field] = value
		}
	}
	data, err := json.Marshal(raw)
	if err != nil {
		return err
	}
	// Decode into a fresh value supplied by the caller after clearing it, so
	// deleted optional fields really become empty.
	switch p := content.(type) {
	case *MemoryContent:
		*p = MemoryContent{}
	case *AssertionContent:
		*p = AssertionContent{}
	}
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.UseNumber()
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(content); err != nil {
		return Fail("INVALID_INPUT", "Patch values do not match their field types.")
	}
	return nil
}

func (s *SQLite) DomainCorrect(ctx context.Context, owner string, w DomainCorrection) (DomainReceipt, error) {
	return domainWrite(s, ctx, owner, "domain-v1/correct", w.RequestKey, w, w.ChangeSource, func(ctx context.Context, tx *sql.Tx) ([]GraphChange, error) {
		out := []GraphChange{}
		seen := map[string]bool{}
		for _, p := range w.Changes {
			if err := domainTarget(p.Category, p.ID, p.ExpectedVersion, seen, "memory", "assertion"); err != nil {
				return nil, err
			}
			c := GraphChange{Action: "update_" + p.Category, ID: p.ID, ExpectedVersion: p.ExpectedVersion}
			if p.Category == "memory" {
				r, err := sqliteRecord(ctx, tx, owner, p.ID)
				if err != nil {
					return nil, err
				}
				if r.Version != p.ExpectedVersion {
					return nil, Conflict()
				}
				v := MemoryContent{Text: r.Text, OccurredAt: r.OccurredAt, ValidFrom: r.ValidFrom, ValidTo: r.ValidTo}
				for _, e := range r.Entities {
					v.Entities = append(v.Entities, EntityReference{ID: e.ID, Role: e.Role})
				}
				if err = domainPatch(&v, p.Patch, p.Category); err != nil {
					return nil, err
				}
				c.Memory = &v
			} else {
				r, err := sqliteAssertion(ctx, tx, owner, p.ID)
				if err != nil {
					return nil, err
				}
				if r.Version != p.ExpectedVersion {
					return nil, Conflict()
				}
				v := AssertionContent{Kind: r.Kind, Type: r.Type, SubjectID: r.SubjectID, ObjectID: r.ObjectID, Value: r.Value, Properties: r.Properties, ContextID: r.ContextID, PeriodLabel: r.PeriodLabel, ValidFrom: r.ValidFrom, ValidTo: r.ValidTo}
				if err = domainPatch(&v, p.Patch, p.Category); err != nil {
					return nil, err
				}
				c.Assertion = &v
			}
			out = append(out, c)
		}
		return out, nil
	})
}

func (s *SQLite) DomainUpdateEntity(ctx context.Context, owner string, w DomainEntityUpdate) (DomainReceipt, error) {
	return domainWrite(s, ctx, owner, "domain-v1/entity", w.RequestKey, w, w.Source, func(ctx context.Context, tx *sql.Tx) ([]GraphChange, error) {
		if !ValidID(w.ID) || w.ExpectedVersion < 1 || (w.Name == "" && w.GivenNames == nil && w.FamilyName == nil && len(w.AddAliases) == 0 && len(w.RemoveAliases) == 0) {
			return nil, Fail("INVALID_INPUT", "Supply an entity ID, expected_version and a name or alias change.")
		}
		e, err := activeEntity(ctx, tx, owner, w.ID)
		if err != nil {
			return nil, err
		}
		if e.Version != w.ExpectedVersion {
			return nil, Conflict()
		}
		add, err := adminAliases(&w.AddAliases)
		if err != nil {
			return nil, err
		}
		remove, err := adminAliases(&w.RemoveAliases)
		if err != nil {
			return nil, err
		}
		key := func(v string) string { return strings.ToLower(strings.TrimSpace(v)) }
		removed := map[string]bool{}
		for _, v := range remove {
			removed[key(v)] = true
		}
		aliases := []string{}
		seen := map[string]bool{}
		for _, v := range e.Aliases {
			if !removed[key(v)] {
				aliases = append(aliases, v)
				seen[key(v)] = true
			}
		}
		for _, v := range add {
			if removed[key(v)] {
				return nil, Fail("INVALID_INPUT", "An alias cannot be added and removed together.")
			}
			if !seen[key(v)] {
				aliases = append(aliases, v)
				seen[key(v)] = true
			}
		}
		return []GraphChange{{Action: "update_entity", ID: w.ID, ExpectedVersion: w.ExpectedVersion, Name: w.Name, GivenNames: w.GivenNames, FamilyName: w.FamilyName, Aliases: &aliases}}, nil
	})
}

func (s *SQLite) DomainDelete(ctx context.Context, owner string, w DomainDelete) (DomainReceipt, error) {
	return domainWrite(s, ctx, owner, "domain-v1/delete", w.RequestKey, w, Source{OriginalText: "Explicit deletion of selected objects."}, func(ctx context.Context, tx *sql.Tx) ([]GraphChange, error) {
		out := []GraphChange{}
		seen := map[string]bool{}
		for _, r := range w.Objects {
			if err := domainTarget(r.Category, r.ID, r.ExpectedVersion, seen, "memory", "assertion", "entity"); err != nil {
				return nil, err
			}
			out = append(out, GraphChange{Action: "purge_" + r.Category, ID: r.ID, ExpectedVersion: r.ExpectedVersion})
		}
		return out, nil
	})
}
