package memory

import (
	"context"
	"database/sql"
	"encoding/json"
	"strings"
)

func migrateFactLifecycle(ctx context.Context, tx *sql.Tx) error {
	_, err := tx.ExecContext(ctx, `
CREATE TEMP TABLE erased_fact_versions(owner TEXT NOT NULL,category TEXT NOT NULL,id TEXT NOT NULL,version INTEGER NOT NULL,
 PRIMARY KEY(owner,category,id,version)) WITHOUT ROWID;
INSERT INTO erased_fact_versions
 SELECT owner,'memory',id,0 FROM memories WHERE status='retracted'
 UNION ALL SELECT owner,'assertion',id,0 FROM graph_assertions WHERE status='retracted'
 UNION ALL SELECT owner,'memory',memory_id,version FROM revisions WHERE json_extract(payload,'$.status')='retracted'
 UNION ALL SELECT owner,'assertion',assertion_id,version FROM graph_revisions WHERE json_extract(payload,'$.status')='retracted';
INSERT OR IGNORE INTO graph_tombstones(owner,category,id)
 SELECT owner,CASE WHEN version=0 THEN category ELSE category||'_history' END,
 CASE WHEN version=0 THEN id ELSE id||':'||version END FROM erased_fact_versions;
UPDATE operations AS o SET hash='',receipt='',purged=1 WHERE purged=0 AND (
 EXISTS(SELECT 1 FROM erased_fact_versions v WHERE v.owner=o.owner AND v.version=0 AND v.id=o.target_id)
 OR EXISTS(SELECT 1 FROM json_tree(CASE WHEN json_valid(o.receipt) THEN o.receipt ELSE '{}' END) j
   JOIN erased_fact_versions v ON v.owner=o.owner AND (j.value=v.id OR j.value=v.category||':'||v.id) WHERE v.version=0)
 OR EXISTS(SELECT 1 FROM erased_fact_versions v WHERE v.owner=o.owner AND v.id=o.target_id AND v.version>0
   AND iif(json_valid(o.receipt),json_extract(o.receipt,'$.version'),NULL)=v.version)
);
UPDATE graph_audit AS g SET source=NULL WHERE source IS NOT NULL AND (
 EXISTS(SELECT 1 FROM erased_fact_versions v WHERE v.owner=g.owner AND v.id=g.target_id AND v.version IN (0,g.version))
 OR EXISTS(SELECT 1 FROM operations o WHERE o.owner=g.owner AND o.key=g.request_key AND o.purged=1)
);
DELETE FROM memories WHERE status='retracted';
DELETE FROM graph_assertions WHERE status='retracted';
DELETE FROM revisions WHERE json_extract(payload,'$.status')='retracted';
DELETE FROM graph_revisions WHERE json_extract(payload,'$.status')='retracted';
DROP TABLE erased_fact_versions;

DROP INDEX IF EXISTS memory_metadata;
ALTER TABLE memories DROP COLUMN status;
ALTER TABLE graph_assertions DROP COLUMN status;
UPDATE memories SET payload=json_remove(payload,'$.status') WHERE json_type(payload,'$.status') IS NOT NULL;
UPDATE graph_assertions SET payload=json_remove(payload,'$.status') WHERE json_type(payload,'$.status') IS NOT NULL;
UPDATE revisions SET payload=json_remove(payload,'$.status') WHERE json_type(payload,'$.status') IS NOT NULL;
UPDATE graph_revisions SET payload=json_remove(payload,'$.status') WHERE json_type(payload,'$.status') IS NOT NULL;
UPDATE operations SET receipt=json_remove(receipt,'$.status') WHERE json_valid(receipt)
 AND json_extract(receipt,'$.kind') IN ('event','fact','decision','relation','attribute')
 AND json_type(receipt,'$.status') IS NOT NULL;
DELETE FROM graph_plans;
DELETE FROM graph_exports;
DELETE FROM graph_imports;
`)
	if err != nil {
		return err
	}
	if err = migratePossessionStatus(ctx, tx); err != nil {
		return err
	}
	_, err = tx.ExecContext(ctx, "INSERT INTO graph_migrations VALUES(9,strftime('%Y-%m-%dT%H:%M:%fZ','now'))")
	return err
}

func migratePossessionStatus(ctx context.Context, tx *sql.Tx) error {
	for _, target := range []struct {
		table, column, predicate string
	}{
		{"graph_types", "payload", "category='relation' AND name='POSSEDE'"},
		{"admin_revisions", "payload", "category='type' AND id='relation:POSSEDE'"},
		{"graph_assertions", "payload", "kind='relation' AND type_name='POSSEDE'"},
		{"graph_revisions", "payload", "json_extract(payload,'$.kind')='relation' AND json_extract(payload,'$.type')='POSSEDE'"},
		{"operations", "receipt", "iif(json_valid(receipt),json_extract(receipt,'$.kind')='relation' AND json_extract(receipt,'$.type')='POSSEDE',0)"},
	} {
		query := "SELECT DISTINCT " + target.column + " FROM " + target.table + " WHERE CASE WHEN " + target.predicate +
			" THEN json_type(" + target.column + ",'$.properties.validity_status') IS NOT NULL ELSE 0 END"
		rows, err := tx.QueryContext(ctx, query)
		if err != nil {
			return err
		}
		type rewrite struct{ before, after string }
		var rewrites []rewrite
		for rows.Next() {
			var before string
			if err = rows.Scan(&before); err != nil {
				break
			}
			var payload map[string]json.RawMessage
			if err = json.Unmarshal([]byte(before), &payload); err == nil {
				err = normalizeLegacyPossession(payload)
			}
			if err != nil {
				break
			}
			rewrites = append(rewrites, rewrite{before, JSON(payload)})
		}
		if err == nil {
			err = rows.Err()
		}
		rows.Close()
		if err != nil {
			return err
		}
		for _, r := range rewrites {
			if _, err = tx.ExecContext(ctx, "UPDATE "+target.table+" SET "+target.column+"=? WHERE "+target.column+"=?", r.after, r.before); err != nil {
				return err
			}
		}
	}
	return nil
}

// normalizeLegacyPossession also handles format-v1 transfers from older servers.
func normalizeLegacyPossession(payload map[string]json.RawMessage) error {
	var kind, typ, category, name string
	_ = json.Unmarshal(payload["kind"], &kind)
	_ = json.Unmarshal(payload["type"], &typ)
	_ = json.Unmarshal(payload["category"], &category)
	_ = json.Unmarshal(payload["name"], &name)
	definition := category == "relation" && name == "POSSEDE"
	if !definition && !(kind == "relation" && typ == "POSSEDE") {
		return nil
	}
	var properties map[string]json.RawMessage
	if len(payload["properties"]) == 0 {
		return nil
	}
	if err := json.Unmarshal(payload["properties"], &properties); err != nil {
		return Fail("INVALID_PROPERTY", "Invalid POSSEDE properties.")
	}
	old, exists := properties["validity_status"]
	if !exists {
		return nil
	}
	if definition {
		properties["statut"] = json.RawMessage(JSON(AssertionPropertyDefinition{
			Label: "Situation", ValueType: "string", Enum: []any{"en_cours", "terminee", "inconnue"},
			Description: "en_cours = possession actuelle attestée ; terminee = possession terminée, même si la date de fin est inconnue ; inconnue = situation actuelle non établie.",
		}))
		var description string
		if err := json.Unmarshal(payload["description"], &description); err == nil {
			payload["description"] = json.RawMessage(JSON(strings.ReplaceAll(description, "validity_status", "statut")))
		}
	} else {
		var legacy string
		_ = json.Unmarshal(old, &legacy)
		status := map[string]string{"ongoing": "en_cours", "former": "terminee", "unknown": "inconnue"}[legacy]
		if status == "" {
			return Fail("INVALID_PROPERTY", "Unknown legacy POSSEDE validity status.")
		}
		if current, ok := properties["statut"]; ok && string(current) != JSON(status) {
			return Fail("INVALID_PROPERTY", "Conflicting POSSEDE statuses.")
		}
		properties["statut"] = json.RawMessage(JSON(status))
	}
	delete(properties, "validity_status")
	payload["properties"] = json.RawMessage(JSON(properties))
	return nil
}
