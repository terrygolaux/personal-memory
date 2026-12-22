package memory

import (
	"context"
	"database/sql"
)

// Neighborhood describes all active direct connections, independently of the
// profile pages already loaded by a browser. Counts never imply temporal validity.
type NeighborhoodGroup struct {
	Key         string `json:"key"`
	Type        string `json:"type,omitempty"`
	Neighbors   int    `json:"neighbors"`
	Connections int    `json:"connections"`
}
type Neighborhood struct {
	Groups  []NeighborhoodGroup `json:"groups"`
	Partial bool                `json:"partial"`
	Total   int                 `json:"total_neighbors"`
}

func (s *SQLite) EntityNeighborhood(ctx context.Context, owner, id string) (Neighborhood, error) {
	if !ValidID(id) {
		return Neighborhood{}, Fail("INVALID_QUERY", "Invalid identity.")
	}
	return sqliteTransaction(s, ctx, false, func(ctx context.Context, tx *sql.Tx) (Neighborhood, error) {
		if _, err := sqliteEntity(ctx, tx, owner, id); err != nil {
			return Neighborhood{}, err
		}
		out := Neighborhood{Groups: []NeighborhoodGroup{}}
		rows, err := tx.QueryContext(ctx, `SELECT type_name,count(DISTINCT CASE WHEN subject_id=? THEN object_id ELSE subject_id END),count(*)
FROM graph_assertions WHERE owner=? AND kind='relation' AND (subject_id=? OR object_id=?)
GROUP BY type_name ORDER BY type_name LIMIT 201`, id, owner, id, id)
		if err != nil {
			return out, err
		}
		for rows.Next() {
			var g NeighborhoodGroup
			if err := rows.Scan(&g.Type, &g.Neighbors, &g.Connections); err != nil {
				rows.Close()
				return out, err
			}
			g.Key = "relation:" + g.Type
			if len(out.Groups) < 200 {
				out.Groups = append(out.Groups, g)
			} else {
				out.Partial = true
			}
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return out, err
		}
		shared := NeighborhoodGroup{Key: "shared"}
		err = tx.QueryRowContext(ctx, `SELECT count(DISTINCT other.entity_id),count(DISTINCT m.id)
FROM memory_entities self JOIN memories m ON m.owner=self.owner AND m.id=self.memory_id
JOIN memory_entities other ON other.owner=self.owner AND other.memory_id=self.memory_id AND other.entity_id<>self.entity_id
WHERE self.owner=? AND self.entity_id=?`, owner, id).Scan(&shared.Neighbors, &shared.Connections)
		if err != nil {
			return out, err
		}
		if shared.Neighbors > 0 {
			out.Groups = append(out.Groups, shared)
		}
		err = tx.QueryRowContext(ctx, `SELECT count(*) FROM (
SELECT CASE WHEN subject_id=? THEN object_id ELSE subject_id END AS neighbor
FROM graph_assertions WHERE owner=? AND kind='relation' AND (subject_id=? OR object_id=?)
UNION SELECT other.entity_id FROM memory_entities self JOIN memories m ON m.owner=self.owner AND m.id=self.memory_id
JOIN memory_entities other ON other.owner=self.owner AND other.memory_id=self.memory_id AND other.entity_id<>self.entity_id
WHERE self.owner=? AND self.entity_id=?)`, id, owner, id, id, owner, id).Scan(&out.Total)
		if err != nil {
			return out, err
		}
		return out, nil
	})
}
