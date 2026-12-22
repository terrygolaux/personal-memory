package memory

import (
	"context"
	"database/sql"
	"encoding/json"
	"maps"
	"slices"
	"sort"
	"strings"
)

var sqliteFamilyRelationTypes = slices.Sorted(maps.Keys(familyRelationTypes))

// The type names come from the same classification used by shared views.
var sqliteFamilyQuery = `SELECT payload FROM graph_assertions
WHERE owner=? AND id>? AND (
 (kind='relation' AND (subject_id=? OR object_id=?) AND type_name IN (` + strings.Repeat("?,", len(sqliteFamilyRelationTypes)-1) + `?))
 OR (kind='relation' AND subject_id=? AND type_name IN ('EST_NE_DANS_COMMUNE','EST_DECEDE_DANS_COMMUNE'))
 OR (kind='attribute' AND subject_id=? AND type_name IN ('birth_date','death_date','birth_name','name_at_birth','sex')))
ORDER BY id LIMIT 51`

func (s *SQLite) FamilyPage(ctx context.Context, owner, id, after string) (FamilyPage, error) {
	if !ValidID(id) || (after != "" && !ValidID(after)) {
		return FamilyPage{}, Fail("INVALID_QUERY", "Invalid identity or family cursor.")
	}
	return sqliteTransaction(s, ctx, false, func(ctx context.Context, tx *sql.Tx) (FamilyPage, error) {
		out := FamilyPage{Assertions: []Assertion{}, RelatedEntities: []Entity{}}
		var err error
		out.Entity, err = sqliteEntity(ctx, tx, owner, id)
		if err != nil {
			return out, err
		}
		if out.Entity.Kind != "person" || out.Entity.MergedInto != "" {
			return out, Fail("INVALID_QUERY", "Choose a canonical person for the family tree.")
		}
		// Context mentions and household membership never become kinship. Historical
		// unions stay readable, with their original types, dates and sources.
		args := make([]any, 0, len(sqliteFamilyRelationTypes)+6)
		args = append(args, owner, after, id, id)
		for _, kind := range sqliteFamilyRelationTypes {
			args = append(args, kind)
		}
		args = append(args, id, id)
		rows, err := tx.QueryContext(ctx, sqliteFamilyQuery, args...)
		if err != nil {
			return out, err
		}
		ids := map[string]bool{}
		for rows.Next() {
			var raw string
			var a Assertion
			if err = rows.Scan(&raw); err == nil {
				err = json.Unmarshal([]byte(raw), &a)
			}
			if err != nil {
				rows.Close()
				return out, err
			}
			if len(out.Assertions) == 50 {
				out.NextCursor = out.Assertions[49].ID
				break
			}
			out.Assertions = append(out.Assertions, a)
			if a.Kind == "relation" {
				ids[a.SubjectID], ids[a.ObjectID] = true, true
			}
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return out, err
		}
		delete(ids, id)
		keys := make([]string, 0, len(ids))
		for key := range ids {
			keys = append(keys, key)
		}
		sort.Strings(keys)
		for _, key := range keys {
			e, err := sqliteEntity(ctx, tx, owner, key)
			if err != nil {
				return out, err
			}
			if (e.Kind == "person" || e.Kind == "place") && e.MergedInto == "" {
				out.RelatedEntities = append(out.RelatedEntities, e)
			}
		}
		return out, nil
	})
}
