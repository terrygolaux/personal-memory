package memory

import (
	"context"
	"database/sql"
	"encoding/json"
	"slices"
	"strings"
	"unicode"
)

func stringValue(v *string) string {
	if v == nil {
		return ""
	}
	return *v
}
func personName(given GivenNames, family string, aliases []string) string {
	first := ""
	if len(given) > 0 {
		first = given[0]
	}
	name := strings.TrimSpace(first + " " + family)
	if name == "" && len(aliases) > 0 {
		return aliases[0]
	}
	return name
}
func entityChangeName(c GraphChange) string {
	if c.Kind == "person" {
		if name := personName(givenNamesValue(c.GivenNames), stringValue(c.FamilyName), nil); name != "" {
			return name
		}
		if c.Name == "" && c.Aliases != nil {
			return personName(nil, "", *c.Aliases)
		}
	}
	return c.Name
}
func entityLabel(e Entity) string {
	if e.Kind == "person" {
		return ""
	}
	return e.Name
}

// Identity components have one authoritative home. Aliases contain only other
// spellings, or an unqualified primary label when civil components are unknown.
// Legacy creation labels remain accepted, without guessing their decomposition.
func normalizeEntityNames(e *Entity, creating bool) error {
	e.GivenNames = slices.Clone(e.GivenNames)
	for i := range e.GivenNames {
		e.GivenNames[i] = strings.TrimSpace(e.GivenNames[i])
		if !textValid(e.GivenNames[i], 160) || strings.ContainsFunc(e.GivenNames[i], unicode.IsControl) {
			return Fail("INVALID_ENTITY", "Each given name must be nonempty and at most 160 bytes.")
		}
	}
	e.FamilyName = strings.TrimSpace(e.FamilyName)
	if e.Kind != "person" {
		if len(e.GivenNames) != 0 || e.FamilyName != "" {
			return Fail("INVALID_ENTITY", "Name components are only supported for person.")
		}
		e.Name = strings.TrimSpace(e.Name)
		if !textValid(e.Name, 160) {
			return Fail("INVALID_ENTITY", "Supply a name of 1–160 bytes.")
		}
		return nil
	}
	for _, v := range []string{strings.Join(e.GivenNames, " "), e.FamilyName} {
		if v != "" && !textValid(v, 160) {
			return Fail("INVALID_ENTITY", "Invalid person name component.")
		}
	}
	computed := personName(e.GivenNames, e.FamilyName, nil)
	if creating && computed != "" && e.Name != "" && e.Name != computed {
		return Fail("READ_ONLY_NAME", "Person name must match its computed components. Use aliases for other labels.")
	}
	if creating && e.Name != "" && e.Name != computed && !slices.Contains(e.Aliases, e.Name) {
		e.Aliases = append([]string{strings.TrimSpace(e.Name)}, e.Aliases...)
	}
	aliases, err := adminAliases(&e.Aliases)
	if err != nil {
		return err
	}
	e.Aliases = aliases
	if computed != "" {
		e.Aliases = slices.DeleteFunc(e.Aliases, func(v string) bool { return strings.EqualFold(v, computed) })
	}
	e.Name = personName(e.GivenNames, e.FamilyName, e.Aliases)
	if !textValid(e.Name, 160) {
		return Fail("INVALID_ENTITY", "A person needs given_names, family_name or a primary alias (including pseudonyms).")
	}
	return nil
}

func insertEntity(ctx context.Context, tx *sql.Tx, owner string, e Entity, source *Source, managed bool) error {
	if e.Version == 0 {
		e.Version = 1
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO entities(owner,id,label,given_names,family_name,name_normalized,kind,version,aliases,merged_into,source,managed)
 VALUES(?,?,?,?,?,?,?,?,?,?,?,?)`, owner, e.ID, entityLabel(e), e.GivenNames, e.FamilyName, strings.ToLower(e.Name), e.Kind, e.Version, JSON(e.Aliases), e.MergedInto, JSON(source), managed)
	if err != nil {
		return err
	}
	return saveEntityAliases(ctx, tx, owner, e.ID, e.Aliases)
}

func personIdentityAttribute(name string) bool {
	return oneOf(name, "given_names", "family_name", "birth_family_name", "former_name", "full_name")
}

// Migration 5 deliberately does not parse labels into first/last words. Existing
// qualified attributes are evidence; unqualified labels become primary aliases.
// A consistent snapshot is created by Migrate before this transaction begins.
func migratePersonNames(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, `SELECT owner,id,name,kind,version,aliases,merged_into,source FROM entities WHERE kind='person' ORDER BY owner,id`)
	if err != nil {
		return err
	}
	type person struct {
		owner  string
		entity Entity
	}
	people := []person{}
	for rows.Next() {
		p := person{entity: Entity{Kind: "person", Role: "subject", Status: "active"}}
		var rawAliases, rawSource string
		if err = rows.Scan(&p.owner, &p.entity.ID, &p.entity.Name, &p.entity.Kind, &p.entity.Version, &rawAliases, &p.entity.MergedInto, &rawSource); err != nil {
			rows.Close()
			return err
		}
		if err = json.Unmarshal([]byte(rawAliases), &p.entity.Aliases); err != nil {
			rows.Close()
			return err
		}
		if err = json.Unmarshal([]byte(rawSource), &p.entity.Source); err != nil {
			rows.Close()
			return err
		}
		if p.entity.MergedInto != "" {
			p.entity.Status = "merged"
		}
		people = append(people, p)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, `ALTER TABLE entities RENAME COLUMN name TO label;
 ALTER TABLE entities ADD COLUMN given_names TEXT NOT NULL DEFAULT '';
 ALTER TABLE entities ADD COLUMN family_name TEXT NOT NULL DEFAULT '';
 ALTER TABLE entities ADD COLUMN name TEXT GENERATED ALWAYS AS (
 CASE WHEN kind='person' THEN COALESCE(NULLIF(trim(given_names||' '||family_name),''),json_extract(aliases,'$[0]'),'') ELSE label END) VIRTUAL;`)
	if err != nil {
		return err
	}
	source := Source{OriginalText: "Migration du nom calculé des personnes : family_name désigne le nom de famille à l'état civil ; conservation des libellés incertains comme alias et des preuves dans l'historique.", Client: "migration-person-names-v5"}
	for _, p := range people {
		e := p.entity
		a := adminBatch{ctx: ctx, tx: tx, owner: p.owner, source: source, key: "migration-person-names-v5", unbounded: true, seen: map[string]bool{}}
		if err = a.saveHistory("entity", e.ID, e.Version, e); err != nil {
			return err
		}
		records, err := tx.QueryContext(ctx, `SELECT payload FROM graph_assertions WHERE owner=? AND subject_id=? AND kind='attribute' AND status='active' AND type_name IN ('given_names','family_name','birth_family_name','former_name','full_name') ORDER BY id`, p.owner, e.ID)
		if err != nil {
			return err
		}
		attrs := []Assertion{}
		values := map[string]string{}
		for records.Next() {
			var raw string
			var attr Assertion
			if err = records.Scan(&raw); err == nil {
				err = decodeGraphJSON([]byte(raw), &attr)
			}
			if err != nil {
				records.Close()
				return err
			}
			value, ok := attr.Value.(string)
			if !ok || !textValid(value, 1024) {
				records.Close()
				return Fail("MIGRATION_NAME_CONFLICT", "A nominal attribute has an invalid value; review before upgrading.")
			}
			if attr.Type != "former_name" && values[attr.Type] != "" && values[attr.Type] != value {
				records.Close()
				return Fail("MIGRATION_NAME_CONFLICT", "Conflicting name components require review; migration rolled back.")
			}
			values[attr.Type] = value
			attrs = append(attrs, attr)
		}
		err = records.Err()
		records.Close()
		if err != nil {
			return err
		}
		e.GivenNames = legacyGivenNames(values["given_names"])
		e.FamilyName = values["birth_family_name"]
		// The old family_name meant usage in some records. Only reuse it when
		// corroborated by the recorded birth/civil family name, never by marriage.
		if e.FamilyName == "" && values["family_name"] != "" {
			e.Aliases = append(e.Aliases, strings.TrimSpace(strings.Join(e.GivenNames, " ")+" "+values["family_name"]))
		}
		// A qualified family name may safely bound an existing label's suffix;
		// this preserves compound and multi-part given names verbatim.
		if len(e.GivenNames) == 0 && e.FamilyName != "" && strings.HasSuffix(e.Name, " "+e.FamilyName) {
			e.GivenNames = legacyGivenNames(strings.TrimSuffix(e.Name, " "+e.FamilyName))
		}
		for _, attr := range attrs {
			if attr.Type == "former_name" || (attr.Type == "full_name" && attr.Value != strings.Join(e.GivenNames, " ")+" "+e.FamilyName) {
				e.Aliases = append(e.Aliases, attr.Value.(string))
			}
			// The lifecycle migration removes these legacy assertions after their identity fields have been migrated.
			if _, err = tx.ExecContext(ctx, "UPDATE graph_assertions SET status='retracted' WHERE owner=? AND id=?", p.owner, attr.ID); err != nil {
				return err
			}
		}
		if e.Name != personName(e.GivenNames, e.FamilyName, nil) {
			e.Aliases = append([]string{e.Name}, e.Aliases...)
		}
		e.Name = ""
		if err = normalizeEntityNames(&e, true); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE entities SET label='',given_names=?,family_name=?,name_normalized=?,aliases=?,version=version+1,managed=1 WHERE owner=? AND id=?`, strings.Join(e.GivenNames, " "), e.FamilyName, strings.ToLower(e.Name), JSON(e.Aliases), p.owner, e.ID); err != nil {
			return err
		}
		if err = saveEntityNameIndex(ctx, tx, p.owner, e); err != nil {
			return err
		}
		if err = refreshPersonMemoryLabels(ctx, tx, p.owner, e); err != nil {
			return err
		}
		if err = a.audit("migrate_person_name", e.ID, e.Version+1); err != nil {
			return err
		}
	}
	// Keep type definitions and their original sources/history readable. They no
	// longer accept new assertions; old assertion UUIDs remain addressable.
	rows, err = tx.QueryContext(ctx, `SELECT owner,category,name,payload,version,status FROM graph_types WHERE category='attribute' AND name IN ('given_names','family_name','birth_family_name','former_name','full_name') AND status='active'`)
	if err != nil {
		return err
	}
	type oldType struct {
		owner, name, raw, status string
		version                  int64
	}
	types := []oldType{}
	for rows.Next() {
		var d oldType
		var category string
		if err = rows.Scan(&d.owner, &category, &d.name, &d.raw, &d.version, &d.status); err != nil {
			rows.Close()
			return err
		}
		types = append(types, d)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	for _, d := range types {
		var definition GraphType
		if err = decodeGraphJSON([]byte(d.raw), &definition); err != nil {
			return err
		}
		definition.Version, definition.Status = d.version, d.status
		if _, err = tx.ExecContext(ctx, `INSERT INTO admin_revisions(owner,category,id,version,payload) VALUES(?,'type',?,?,?)`, d.owner, "attribute:"+d.name, d.version, JSON(definition)); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE graph_types SET status='retired',version=version+1 WHERE owner=? AND category='attribute' AND name=?`, d.owner, d.name); err != nil {
			return err
		}
		audit := adminBatch{ctx: ctx, tx: tx, owner: d.owner, source: source, key: "migration-person-names-v5"}
		if err = audit.audit("retire_nominal_type", "attribute:"+d.name, d.version+1); err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, `CREATE TRIGGER person_names_insert BEFORE INSERT ON entities WHEN
 (new.kind='person' AND new.label!='') OR (new.kind!='person' AND (new.given_names!='' OR new.family_name!='')) OR (new.kind='person' AND trim(new.given_names||' '||new.family_name)='' AND COALESCE(json_extract(new.aliases,'$[0]'),'')='') OR (new.kind!='person' AND trim(new.label)='')
 BEGIN SELECT RAISE(ABORT,'invalid identity name'); END;
 CREATE TRIGGER person_names_update BEFORE UPDATE ON entities WHEN
 (new.kind='person' AND new.label!='') OR (new.kind!='person' AND (new.given_names!='' OR new.family_name!='')) OR (new.kind='person' AND trim(new.given_names||' '||new.family_name)='' AND COALESCE(json_extract(new.aliases,'$[0]'),'')='') OR (new.kind!='person' AND trim(new.label)='')
 BEGIN SELECT RAISE(ABORT,'invalid identity name'); END;
 DELETE FROM graph_plans; DELETE FROM graph_exports; DELETE FROM graph_imports;
 INSERT INTO graph_migrations VALUES(5,strftime('%Y-%m-%dT%H:%M:%fZ','now'));`)
	return err
}

func refreshPersonMemoryLabels(ctx context.Context, tx *sql.Tx, owner string, e Entity) error {
	_, err := tx.ExecContext(ctx, `UPDATE memories SET payload=json_set(payload,'$.entities',json((
 SELECT json_group_array(CASE WHEN json_extract(j.value,'$.id')=? THEN json_set(j.value,'$.name',?,'$.kind',?) ELSE json(j.value) END)
 FROM json_each(memories.payload,'$.entities') j)))
 WHERE owner=? AND id IN (SELECT memory_id FROM memory_entities WHERE owner=? AND entity_id=?)`, e.ID, e.Name, e.Kind, owner, owner, e.ID)
	return err
}
