package memory

import (
	"context"
	"database/sql"
	"strings"
)

func (s *SQLite) EntityProfile(ctx context.Context, owner string, q EntityProfileQuery) (EntityDetail, error) {
	q.Name = strings.TrimSpace(q.Name)
	if (q.ID == "") == (q.Name == "") || (q.ID != "" && (!ValidID(q.ID) || q.Kind != "")) ||
		(q.Name != "" && !textValid(q.Name, 160)) || (q.Kind != "" && !validGraphName(q.Kind)) ||
		q.Limit < 0 || q.Limit > 50 || q.GraphLimit < 0 || q.GraphLimit > 50 || len(q.Cursor) > 2048 || len(q.GraphCursor) > 2048 {
		return EntityDetail{}, Fail("INVALID_QUERY", "Supply either a verified id or an exact name/alias (with optional kind), and page sizes 1–50. Use search_entities for prefixes.")
	}
	if q.Limit == 0 {
		q.Limit = 20
	}
	if q.GraphLimit == 0 {
		q.GraphLimit = 20
	}
	memoriesEnabled, assertionsEnabled := q.Sections == nil, q.Sections == nil
	if q.Sections != nil {
		if len(q.Sections) == 0 || len(q.Sections) > 3 {
			return EntityDetail{}, Fail("INVALID_QUERY", "sections must be a nonempty selection of identity, memories and assertions.")
		}
		seen := map[string]bool{}
		for _, section := range q.Sections {
			if !oneOf(section, "identity", "memories", "assertions") || seen[section] {
				return EntityDetail{}, Fail("INVALID_QUERY", "Unknown or repeated profile section.")
			}
			seen[section] = true
		}
		memoriesEnabled, assertionsEnabled = seen["memories"], seen["assertions"]
	}
	if (!memoriesEnabled && q.Cursor != "") || (!assertionsEnabled && (q.GraphCursor != "" || q.GraphType != "" || q.At != "" || q.PeriodLabel != "")) {
		return EntityDetail{}, Fail("INVALID_QUERY", "Cursors and graph filters require their corresponding profile section.")
	}
	return sqliteTransaction(s, ctx, false, func(ctx context.Context, tx *sql.Tx) (EntityDetail, error) {
		id := q.ID
		if id == "" {
			var err error
			id, err = resolveProfileEntity(ctx, tx, owner, q)
			if err != nil {
				return EntityDetail{}, err
			}
		}
		entity, err := sqliteEntity(ctx, tx, owner, id)
		if err != nil {
			return EntityDetail{}, err
		}
		// All sections and canonical endpoint labels share one read snapshot.
		out := EntityDetail{Entity: entity, Memories: Page{Items: []Record{}}}
		if q.Sections != nil || q.GraphType != "" || q.At != "" || q.PeriodLabel != "" {
			out.Scope = &EntityProfileScope{Sections: []string{"identity"}, GraphType: q.GraphType, At: q.At, PeriodLabel: q.PeriodLabel}
			if memoriesEnabled {
				out.Scope.Sections = append(out.Scope.Sections, "memories")
			}
			if assertionsEnabled {
				out.Scope.Sections = append(out.Scope.Sections, "assertions")
			}
		}
		if memoriesEnabled {
			out.Memories, err = sqliteSearchBudget(ctx, tx, owner, Query{EntityID: id, Limit: q.Limit, Cursor: q.Cursor}, false, 24000)
			if err != nil {
				return EntityDetail{}, err
			}
		}
		if !assertionsEnabled {
			return out, nil
		}
		gq := GraphQuery{EntityID: id, Type: q.GraphType, At: q.At, PeriodLabel: q.PeriodLabel, Limit: q.GraphLimit, Cursor: q.GraphCursor}
		graph, err := sqliteSearchGraphViewBudget(ctx, tx, owner, gq, 24000, q.Exploration)
		if err != nil {
			return EntityDetail{}, err
		}
		out.Assertions = &GraphPage{Items: []Assertion{}, NextCursor: graph.NextCursor}
		labels := map[string]bool{id: true}
		used := 0
		for _, assertion := range graph.Items {
			added := []EntityLabel{}
			pending := map[string]bool{}
			for _, endpoint := range []string{assertion.SubjectID, assertion.ObjectID, assertion.ContextID} {
				if endpoint == "" || labels[endpoint] || pending[endpoint] {
					continue
				}
				e, err := sqliteEntity(ctx, tx, owner, endpoint)
				if err != nil {
					return EntityDetail{}, err
				}
				added = append(added, EntityLabel{ID: e.ID, Name: e.Name, Kind: e.Kind, Status: e.Status})
				pending[endpoint] = true
			}
			size := len(JSON(assertion)) + len(JSON(added))
			if len(out.Assertions.Items) > 0 && used+size > 24000 {
				// Resume after the last included item, not after discarded rows.
				last := out.Assertions.Items[len(out.Assertions.Items)-1]
				gq.Cursor = ""
				filter := graphViewHash(owner, gq, q.Exploration)
				out.Assertions.NextCursor = makeCursor(filter, last.CreatedAt, last.ID)
				break
			}
			used += size
			out.Assertions.Items = append(out.Assertions.Items, assertion)
			out.RelatedEntities = append(out.RelatedEntities, added...)
			for _, e := range added {
				labels[e.ID] = true
			}
		}
		return out, nil
	})
}

func resolveProfileEntity(ctx context.Context, tx *sql.Tx, owner string, q EntityProfileQuery) (string, error) {
	name := strings.ToLower(q.Name)
	query := `SELECT id FROM entities WHERE owner=? AND (name_normalized=? OR EXISTS(
 SELECT 1 FROM entity_aliases a WHERE a.owner=entities.owner AND a.entity_id=entities.id AND a.name_normalized=?))`
	args := []any{owner, name, name}
	if q.Kind != "" {
		query += " AND kind=?"
		args = append(args, q.Kind)
	}
	query += " ORDER BY id LIMIT 2"
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return "", err
	}
	ids := []string{}
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			rows.Close()
			return "", err
		}
		ids = append(ids, id)
	}
	err = rows.Err()
	rows.Close()
	if err != nil {
		return "", err
	}
	if len(ids) == 0 {
		return "", Fail("NOT_FOUND", "No identity has this exact name or alias. Search by the beginning of the name, then choose the identity by its ID.")
	}
	if len(ids) > 1 {
		return "", &Error{Code: "AMBIGUOUS_ENTITY", Message: "Several identities have this name or alias. Search for them, compare the candidates, then choose one by its ID.", Details: map[string]any{"next_tool": "search_entities", "arguments": EntityQuery{Name: q.Name, Kind: q.Kind}}}
	}
	return ids[0], nil
}
