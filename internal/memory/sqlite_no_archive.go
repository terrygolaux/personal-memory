package memory

import (
	"context"
	"database/sql"
	"encoding/json"
)

// Status is no longer stored on identities. A nonempty merged_into is a
// technical redirection, never a statement about the truth or age of facts.
func migrateRemoveArchive(ctx context.Context, tx *sql.Tx) error {
	var incompatible int
	if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM entities e
 WHERE e.status='archived' AND e.merged_into='' AND e.kind NOT IN ('person','place','project','device','organization')
 AND NOT EXISTS(SELECT 1 FROM graph_types t WHERE t.owner=e.owner AND t.category='entity' AND t.name=e.kind AND t.status='active')`).Scan(&incompatible); err != nil {
		return err
	}
	if incompatible != 0 {
		return Fail("MIGRATION_REQUIRES_TYPE_RESTORE", "Archived identities use retired kinds. Restore those kinds and their schema dependencies with the previous server before upgrading; the database was not changed.")
	}
	if err := snapshotArchivedIdentities(ctx, tx); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `
UPDATE entities SET version=version+1,managed=1 WHERE status='archived';
DROP TRIGGER admin_keep_entities;
ALTER TABLE entities DROP COLUMN status;
CREATE TRIGGER admin_keep_entities BEFORE DELETE ON entities
 WHEN old.managed=1 OR old.merged_into!=''
 OR EXISTS(SELECT 1 FROM revisions r, json_each(r.payload,'$.entities') e
 WHERE r.owner=old.owner AND json_extract(e.value,'$.id')=old.id)
 OR EXISTS(SELECT 1 FROM graph_revisions r WHERE r.owner=old.owner AND
 (json_extract(r.payload,'$.subject_id')=old.id OR json_extract(r.payload,'$.object_id')=old.id OR json_extract(r.payload,'$.context_id')=old.id))
 BEGIN SELECT RAISE(IGNORE); END;
DELETE FROM graph_plans;
DELETE FROM graph_exports;
DELETE FROM graph_imports;
INSERT INTO graph_migrations VALUES(4,strftime('%Y-%m-%dT%H:%M:%fZ','now'));
`)
	return err
}

func snapshotArchivedIdentities(ctx context.Context, tx *sql.Tx) error {
	rows, err := tx.QueryContext(ctx, "SELECT owner,id,name,kind,version,aliases,merged_into,source FROM entities WHERE status='archived'")
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		e := Entity{Role: "subject", Status: "archived"}
		var owner, aliases, source string
		if err = rows.Scan(&owner, &e.ID, &e.Name, &e.Kind, &e.Version, &aliases, &e.MergedInto, &source); err != nil {
			return err
		}
		if err = json.Unmarshal([]byte(aliases), &e.Aliases); err != nil {
			return err
		}
		if err = json.Unmarshal([]byte(source), &e.Source); err != nil {
			return err
		}
		if _, err = tx.ExecContext(ctx, "INSERT INTO admin_revisions(owner,category,id,version,payload) VALUES(?,'entity',?,?,?)", owner, e.ID, e.Version, JSON(e)); err != nil {
			return err
		}
	}
	return rows.Err()
}
