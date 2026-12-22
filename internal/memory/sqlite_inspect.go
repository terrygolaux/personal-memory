package memory

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"sort"
	"strings"
)

var _ GraphService = (*SQLite)(nil)

func (s *SQLite) UpdateEntity(ctx context.Context, owner string, w EntityUpdate) (Entity, error) {
	if w.Name == "" && w.Aliases == nil && w.GivenNames == nil && w.FamilyName == nil {
		return Entity{}, Fail("INVALID_INPUT", "Supply a name or replacement aliases.")
	}
	return s.entityCommand(ctx, owner, w.RequestKey, w.Source, GraphChange{Action: "update_entity", ID: w.ID, ExpectedVersion: w.ExpectedVersion, Name: w.Name, GivenNames: w.GivenNames, FamilyName: w.FamilyName, Aliases: w.Aliases}, w)
}
func (s *SQLite) entityCommand(ctx context.Context, owner, key string, source Source, change GraphChange, input any) (Entity, error) {
	if !ValidID(key) {
		return Entity{}, Fail("INVALID_INPUT", "Supply a stable request UUID.")
	}
	if err := ValidateSource(source); err != nil {
		return Entity{}, err
	}
	hash := canonicalHash(struct {
		Action string
		Input  any
	}{change.Action, input})
	return sqliteTransaction(s, ctx, true, func(ctx context.Context, tx *sql.Tx) (Entity, error) {
		cached, err := sqliteReceipt(ctx, tx, owner, key, hash)
		if err != nil {
			return Entity{}, err
		}
		if cached != "" {
			var out Entity
			err = json.Unmarshal([]byte(cached), &out)
			return out, err
		}
		if change.Action == "create_entity" {
			change.ID = UUID()
		}
		if _, err = executeChanges(ctx, tx, owner, ChangeSet{Source: source, Changes: []GraphChange{change}}, key); err != nil {
			return Entity{}, err
		}
		out, err := sqliteEntity(ctx, tx, owner, change.ID)
		if err != nil {
			return Entity{}, err
		}
		if err = sqliteSaveReceipt(ctx, tx, owner, key, hash, change.ID, out); err != nil {
			return Entity{}, err
		}
		return out, nil
	})
}
func (s *SQLite) GraphOverview(ctx context.Context, owner string) (GraphOverview, error) {
	return sqliteTransaction(s, ctx, false, func(ctx context.Context, tx *sql.Tx) (GraphOverview, error) {
		out := GraphOverview{SchemaVersion: GraphStorageSchemaVersion, Counts: []StateCount{}, MaxBatchActions: 50, MaxAffectedObjects: 300}
		for name := range ActionFields {
			out.Actions = append(out.Actions, name)
		}
		sort.Strings(out.Actions)
		rows, err := tx.QueryContext(ctx, `SELECT 'entity',CASE WHEN merged_into='' THEN 'active' ELSE 'merged' END AS state,count(*) FROM entities WHERE owner=? GROUP BY state
 UNION ALL SELECT 'type',status,count(*) FROM graph_types WHERE owner=? GROUP BY status
 UNION ALL SELECT 'memory','',count(*) FROM memories WHERE owner=? HAVING count(*)>0
 UNION ALL SELECT 'assertion','',count(*) FROM graph_assertions WHERE owner=? HAVING count(*)>0 ORDER BY 1,2`, owner, owner, owner, owner)
		if err != nil {
			return out, err
		}
		defer rows.Close()
		for rows.Next() {
			var v StateCount
			if err = rows.Scan(&v.Category, &v.Status, &v.Count); err != nil {
				return out, err
			}
			out.Counts = append(out.Counts, v)
		}
		return out, rows.Err()
	})
}

type dependencyCursor struct {
	Filter string `json:"filter"`
	After  string `json:"after"`
}

func (s *SQLite) GraphDependencies(ctx context.Context, owner string, q DependencyQuery) (DependencyPage, error) {
	if q.Limit == 0 {
		q.Limit = 20
	}
	if q.Limit < 1 || q.Limit > 50 || len(q.Cursor) > 2048 || !oneOf(q.Category, "entity", "type") {
		return DependencyPage{}, Fail("INVALID_QUERY", "Choose entity/type and limit 1–50.")
	}
	filter := canonicalHash(struct{ Owner, Category, ID string }{owner, q.Category, q.ID})
	var cursor dependencyCursor
	if q.Cursor != "" {
		b, err := base64.RawURLEncoding.DecodeString(q.Cursor)
		if err != nil || json.Unmarshal(b, &cursor) != nil || cursor.Filter != filter {
			return DependencyPage{}, Fail("INVALID_CURSOR", "Cursor does not match dependency filters.")
		}
	}
	return sqliteTransaction(s, ctx, false, func(ctx context.Context, tx *sql.Tx) (DependencyPage, error) {
		if _, err := graphObject(ctx, tx, owner, q.Category, q.ID); err != nil {
			return DependencyPage{}, err
		}
		// Current references and historical snapshots are deliberately distinguished.
		cte := `WITH refs(category,id,version,payload,usage) AS (
 SELECT 'entity',id,version,json_object('kind',kind,'merged_into',merged_into,'name',name,'status',CASE WHEN merged_into='' THEN 'active' ELSE 'merged' END),'current' FROM entities WHERE owner=?
 UNION ALL SELECT 'type',category||':'||name,version,payload,'current' FROM graph_types WHERE owner=?
 UNION ALL SELECT 'memory',id,version,payload,'current' FROM memories WHERE owner=?
 UNION ALL SELECT 'assertion',id,version,payload,'current' FROM graph_assertions WHERE owner=?
 UNION ALL SELECT category,id,version,payload,'history' FROM admin_revisions WHERE owner=?
 UNION ALL SELECT 'memory',memory_id,version,payload,'history' FROM revisions WHERE owner=?
 UNION ALL SELECT 'assertion',assertion_id,version,payload,'history' FROM graph_revisions WHERE owner=?
 ), matching AS (SELECT *,category||':'||id||':'||printf('%020d',version)||':'||usage AS key FROM refs WHERE `
		args := []any{owner, owner, owner, owner, owner, owner, owner}
		condition := ""
		if q.Category == "entity" {
			condition = `(category='assertion' AND (json_extract(payload,'$.subject_id')=? OR json_extract(payload,'$.object_id')=? OR json_extract(payload,'$.context_id')=?))
 OR (category='memory' AND EXISTS(SELECT 1 FROM json_each(payload,'$.entities') e WHERE json_extract(e.value,'$.id')=?))
 OR (category='entity' AND json_extract(payload,'$.merged_into')=?)`
			for i := 0; i < 5; i++ {
				args = append(args, q.ID)
			}
		} else {
			p := strings.SplitN(q.ID, ":", 2)
			if len(p) != 2 {
				return DependencyPage{}, Fail("INVALID_QUERY", "Type ID is category:name.")
			}
			if p[0] == "entity" {
				condition = `(category='entity' AND json_extract(payload,'$.kind')=?) OR
 (category='memory' AND EXISTS(SELECT 1 FROM json_each(payload,'$.entities') e WHERE json_extract(e.value,'$.kind')=?)) OR
 (category='type' AND (EXISTS(SELECT 1 FROM json_each(payload,'$.subject_kinds') k WHERE k.value=?) OR EXISTS(SELECT 1 FROM json_each(payload,'$.object_kinds') k WHERE k.value=?)))`
				for i := 0; i < 4; i++ {
					args = append(args, p[1])
				}
			} else {
				condition = `category='assertion' AND json_extract(payload,'$.kind')=? AND json_extract(payload,'$.type')=?`
				args = append(args, p[0], p[1])
			}
		}
		query := cte + "(" + condition + ")) SELECT category,id,version,payload,usage,key FROM matching WHERE key>? ORDER BY key LIMIT ?"
		args = append(args, cursor.After, q.Limit+1)
		rows, err := tx.QueryContext(ctx, query, args...)
		if err != nil {
			return DependencyPage{}, err
		}
		defer rows.Close()
		out := DependencyPage{Items: []GraphDependency{}}
		last := ""
		used := 0
		for rows.Next() {
			var v GraphDependency
			var raw, key string
			if err = rows.Scan(&v.Category, &v.ID, &v.Version, &raw, &v.Usage, &key); err != nil {
				return out, err
			}
			if len(out.Items) >= q.Limit || used > 36000 {
				out.NextCursor = base64.RawURLEncoding.EncodeToString([]byte(JSON(dependencyCursor{Filter: filter, After: last})))
				break
			}
			switch v.Category {
			case "entity":
				var r Entity
				if err = decodeGraphJSON([]byte(raw), &r); err == nil {
					v.Summary = summary(r)
				}
			case "type":
				var r GraphType
				if err = decodeGraphJSON([]byte(raw), &r); err == nil {
					v.Summary = summary(r)
				}
			case "memory":
				var r Record
				if err = decodeGraphJSON([]byte(raw), &r); err == nil {
					v.Summary = summary(r)
				}
			case "assertion":
				var r Assertion
				if err = decodeGraphJSON([]byte(raw), &r); err == nil {
					v.Summary = summary(r)
				}
			}
			if err != nil {
				return out, err
			}
			if v.Summary != nil {
				v.Summary.Version = v.Version
			}
			used += len(JSON(v))
			out.Items = append(out.Items, v)
			last = key
		}
		return out, rows.Err()
	})
}

// GraphSchemaVersion reads only the migration registry, without personal graph data.
func (s *SQLite) GraphSchemaVersion(ctx context.Context) (int, error) {
	defer trackStorage(ctx, false)()
	var version int
	err := s.reader.QueryRowContext(ctx, "SELECT max(version) FROM graph_migrations").Scan(&version)
	return version, err
}
