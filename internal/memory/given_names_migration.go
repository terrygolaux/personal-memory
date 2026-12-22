package memory

import (
	"context"
	"database/sql"
	"strings"
)

// Unknown boundaries are preserved: a legacy string stays a single entry.
func migrateGivenNames(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, "SELECT owner,id FROM entities ORDER BY owner,id")
	if err != nil {
		return err
	}
	type key struct{ owner, id string }
	var keys []key
	for rows.Next() {
		var k key
		if err = rows.Scan(&k.owner, &k.id); err != nil {
			rows.Close()
			return err
		}
		keys = append(keys, k)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return err
	}
	source := Source{OriginalText: "Évolution approuvée des prénoms : liste ordonnée, premier prénom pour le nom quotidien. Les frontières ambiguës sont conservées.", Client: "migration-given-names-v6"}
	for _, k := range keys {
		e, err := sqliteEntityNames(ctx, tx, k.owner, k.id, "CASE WHEN given_names='' THEN '[]' ELSE json_array(given_names) END")
		if err != nil {
			return err
		}
		if e.Kind == "person" {
			a := adminBatch{ctx: ctx, tx: tx, owner: k.owner, source: source, key: "migration-given-names-v6", unbounded: true}
			if err = a.saveHistory("entity", e.ID, e.Version, e); err != nil {
				return err
			}
		}
	}
	_, err = tx.ExecContext(ctx, `DROP TRIGGER person_names_insert; DROP TRIGGER person_names_update;
 ALTER TABLE entities DROP COLUMN name;
 ALTER TABLE entities RENAME COLUMN given_names TO legacy_given_names;
 ALTER TABLE entities ADD COLUMN given_names TEXT NOT NULL DEFAULT '[]';
 UPDATE entities SET given_names=CASE WHEN legacy_given_names='' THEN '[]' ELSE json_array(legacy_given_names) END;
 ALTER TABLE entities DROP COLUMN legacy_given_names;
 ALTER TABLE entities ADD COLUMN name TEXT GENERATED ALWAYS AS (
 CASE WHEN kind='person' THEN COALESCE(NULLIF(trim(COALESCE(json_extract(given_names,'$[0]'),'')||' '||family_name),''),json_extract(aliases,'$[0]'),'') ELSE label END) VIRTUAL;`)
	if err != nil {
		return err
	}
	for _, k := range keys {
		e, err := sqliteEntity(ctx, tx, k.owner, k.id)
		if err != nil {
			return err
		}
		if e.Kind == "person" {
			e.Name = personName(e.GivenNames, e.FamilyName, e.Aliases)
			if _, err = tx.ExecContext(ctx, "UPDATE entities SET given_names=?,name_normalized=?,version=version+1 WHERE owner=? AND id=?", e.GivenNames, strings.ToLower(e.Name), k.owner, e.ID); err != nil {
				return err
			}
			if err = refreshPersonMemoryLabels(ctx, tx, k.owner, e); err != nil {
				return err
			}
			a := adminBatch{ctx: ctx, tx: tx, owner: k.owner, source: source, key: "migration-given-names-v6", unbounded: true}
			if err = a.audit("migrate_given_names", e.ID, e.Version+1); err != nil {
				return err
			}
		}
		if err = saveEntityAliases(ctx, tx, k.owner, e.ID, e.Aliases); err != nil {
			return err
		}
	}
	_, err = tx.ExecContext(ctx, `CREATE TRIGGER person_names_insert BEFORE INSERT ON entities WHEN
 NOT json_valid(new.given_names) OR json_type(new.given_names)!='array' OR
 EXISTS(SELECT 1 FROM json_each(new.given_names) WHERE type!='text' OR trim(value)='') OR
 (new.kind='person' AND (new.label!='' OR (json_array_length(new.given_names)=0 AND new.family_name='' AND COALESCE(json_extract(new.aliases,'$[0]'),'')=''))) OR
 (new.kind!='person' AND (json_array_length(new.given_names)!=0 OR new.family_name!='' OR trim(new.label)=''))
 BEGIN SELECT RAISE(ABORT,'invalid identity name'); END;
 CREATE TRIGGER person_names_update BEFORE UPDATE ON entities WHEN
 NOT json_valid(new.given_names) OR json_type(new.given_names)!='array' OR
 EXISTS(SELECT 1 FROM json_each(new.given_names) WHERE type!='text' OR trim(value)='') OR
 (new.kind='person' AND (new.label!='' OR (json_array_length(new.given_names)=0 AND new.family_name='' AND COALESCE(json_extract(new.aliases,'$[0]'),'')=''))) OR
 (new.kind!='person' AND (json_array_length(new.given_names)!=0 OR new.family_name!='' OR trim(new.label)=''))
 BEGIN SELECT RAISE(ABORT,'invalid identity name'); END;
 INSERT INTO graph_migrations VALUES(6,strftime('%Y-%m-%dT%H:%M:%fZ','now'));`)
	return err
}
