package memory

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"strings"
)

// Missing information first, then signals that need a human comparison.
var qualityCategories = []string{"birth", "undated", "possession", "conflicts", "isolated", "source", "duplicates"}

type QualityQuery struct {
	Category string
	Cursor   string
	Limit    int
}
type QualityItem struct {
	Category string `json:"category"`
	ID       string `json:"id"`
	EntityID string `json:"entity_id,omitempty"`
	Label    string `json:"label"`
	Kind     string `json:"kind"`
	// Detail qualifies the signal: estimated birth year, conflicting birth dates
	// or the recorded possession status. Empty when there is nothing to add.
	Detail string `json:"detail,omitempty"`
}
type QualityPage struct {
	Items      []QualityItem  `json:"items"`
	Counts     map[string]int `json:"counts"`
	NextCursor string         `json:"next_cursor,omitempty"`
	Revision   int64          `json:"revision"`
}
type qualityCursor struct {
	Filter   string
	After    string
	Revision int64
}

// Explicit family links decide which missing birth dates are listed first.
var qualityFamilyTypes = "'" + strings.Join(sqliteFamilyRelationTypes, "','") + "'"

// Birth dates of different precision agree when one is a prefix of the other.
var qualityCandidates = `WITH owned_entities AS (
 SELECT id,name,kind,name_normalized,source FROM entities WHERE owner=:owner AND merged_into=''
), births AS MATERIALIZED (
 SELECT DISTINCT subject_id,CAST(json_extract(payload,'$.value') AS TEXT) AS value FROM graph_assertions
 WHERE owner=:owner AND kind='attribute' AND type_name='birth_date'
), estimates AS MATERIALIZED (
 SELECT subject_id,CAST(json_extract(payload,'$.value') AS TEXT) AS value,max(created_at) FROM graph_assertions
 WHERE owner=:owner AND kind='attribute' AND type_name='birth_year_estimate' GROUP BY subject_id
), relatives AS MATERIALIZED (
 SELECT subject_id AS id FROM graph_assertions WHERE owner=:owner AND kind='relation' AND type_name IN (` + qualityFamilyTypes + `)
 UNION SELECT object_id FROM graph_assertions WHERE owner=:owner AND kind='relation' AND type_name IN (` + qualityFamilyTypes + `)
), used AS MATERIALIZED (
 SELECT subject_id AS id FROM graph_assertions WHERE owner=:owner
 UNION SELECT object_id FROM graph_assertions WHERE owner=:owner AND object_id IS NOT NULL
 UNION SELECT context_id FROM graph_assertions WHERE owner=:owner AND context_id IS NOT NULL
 UNION SELECT me.entity_id FROM memory_entities me JOIN memories m ON m.owner=me.owner AND m.id=me.memory_id WHERE me.owner=:owner
), candidates(issue,position,category,id,entity_id,label,kind,detail) AS (
 SELECT 'birth',CASE WHEN e.id IN (SELECT id FROM relatives) THEN '0' ELSE '1' END,
  'entity',e.id,e.id,e.name,e.kind,
  coalesce((SELECT value FROM estimates WHERE subject_id=e.id),'')
 FROM owned_entities e WHERE e.kind='person' AND e.id NOT IN (SELECT subject_id FROM births)
 UNION ALL SELECT 'conflicts','0','entity',e.id,e.id,e.name,e.kind,(SELECT group_concat(value,' · ') FROM (SELECT value FROM births WHERE subject_id=e.id ORDER BY value))
 FROM owned_entities e WHERE e.id IN (SELECT a.subject_id FROM births a JOIN births b ON b.subject_id=a.subject_id
  WHERE a.value<b.value AND substr(b.value,1,length(a.value))<>a.value)
 UNION ALL SELECT 'undated','0','memory',m.id,coalesce((SELECT min(entity_id) FROM memory_entities WHERE owner=m.owner AND memory_id=m.id),''),CASE WHEN length(m.text)>160 THEN substr(m.text,1,160)||'…' ELSE m.text END,m.kind,''
 FROM memories m WHERE m.owner=:owner AND coalesce(json_extract(m.payload,'$.occurred_at'),'')='' AND coalesce(json_extract(m.payload,'$.valid_from'),'')='' AND coalesce(json_extract(m.payload,'$.valid_to'),'')=''
 UNION ALL SELECT 'possession','0','assertion',a.id,a.subject_id,s.name||' → '||o.name,a.kind,coalesce(json_extract(a.payload,'$.properties.statut'),'')
 FROM graph_assertions a JOIN entities s ON s.owner=a.owner AND s.id=a.subject_id JOIN entities o ON o.owner=a.owner AND o.id=a.object_id
 WHERE a.owner=:owner AND a.kind='relation' AND a.type_name='POSSEDE' AND coalesce(json_extract(a.payload,'$.properties.statut'),'') IN ('','inconnue')
 UNION ALL SELECT 'isolated','0','entity',e.id,e.id,e.name,e.kind,'' FROM owned_entities e
 WHERE e.id NOT IN (SELECT id FROM used)
 UNION ALL SELECT 'source','0','entity',id,id,name,kind,'' FROM owned_entities WHERE trim(coalesce(json_extract(source,'$.original_text'),''))=''
 UNION ALL SELECT 'source','0','assertion',id,subject_id,type_name,kind,'' FROM graph_assertions WHERE owner=:owner AND trim(coalesce(json_extract(payload,'$.source.original_text'),''))=''
 UNION ALL SELECT 'source','0','memory',m.id,coalesce((SELECT min(entity_id) FROM memory_entities WHERE owner=m.owner AND memory_id=m.id),''),CASE WHEN length(m.text)>160 THEN substr(m.text,1,160)||'…' ELSE m.text END,m.kind,''
 FROM memories m WHERE m.owner=:owner AND trim(coalesce(json_extract(m.payload,'$.source.original_text'),''))=''
 UNION ALL SELECT 'duplicates','0','entity',e.id,e.id,e.name,e.kind,'' FROM owned_entities e
 WHERE (e.kind,e.name_normalized) IN (SELECT kind,name_normalized FROM owned_entities GROUP BY kind,name_normalized HAVING count(*)>1)
) `

// GraphQuality only reports current structural signals. It never proposes or
// performs deletion, and counts all validity periods including past facts.
func (s *SQLite) GraphQuality(ctx context.Context, owner string, q QualityQuery) (QualityPage, error) {
	if q.Category == "" {
		q.Category = "isolated"
	}
	if q.Limit == 0 {
		q.Limit = 20
	}
	if !oneOf(q.Category, qualityCategories...) || q.Limit < 1 || q.Limit > 50 || len(q.Cursor) > 2048 {
		return QualityPage{}, Fail("INVALID_QUERY", "Choose a quality category and limit 1–50.")
	}
	filter := canonicalHash(struct{ Owner, Category string }{owner, q.Category})
	var cursor qualityCursor
	if q.Cursor != "" {
		raw, err := base64.RawURLEncoding.DecodeString(q.Cursor)
		if err != nil || json.Unmarshal(raw, &cursor) != nil || cursor.Filter != filter || len(cursor.After) > 80 {
			return QualityPage{}, Fail("INVALID_CURSOR", "Cursor does not match the review.")
		}
	}
	return sqliteTransaction(s, ctx, false, func(ctx context.Context, tx *sql.Tx) (QualityPage, error) {
		out := QualityPage{Items: []QualityItem{}, Counts: make(map[string]int, len(qualityCategories))}
		for _, category := range qualityCategories {
			out.Counts[category] = 0
		}
		if err := tx.QueryRowContext(ctx, "SELECT coalesce((SELECT version FROM graph_clock WHERE owner=?),0)", owner).Scan(&out.Revision); err != nil {
			return out, err
		}
		if q.Cursor != "" && cursor.Revision != out.Revision {
			return out, Fail("VERSION_CONFLICT", "The graph changed; restart the review.")
		}
		rows, err := tx.QueryContext(ctx, qualityCandidates+"SELECT issue,count(*) FROM candidates GROUP BY issue", sql.Named("owner", owner))
		if err != nil {
			return out, err
		}
		for rows.Next() {
			var issue string
			var count int
			if err = rows.Scan(&issue, &count); err != nil {
				rows.Close()
				return out, err
			}
			out.Counts[issue] = count
		}
		err = rows.Err()
		rows.Close()
		if err != nil {
			return out, err
		}
		rows, err = tx.QueryContext(ctx, qualityCandidates+"SELECT position,category,id,entity_id,label,kind,detail FROM candidates WHERE issue=:issue AND position||':'||category||':'||id>:after ORDER BY position||':'||category||':'||id LIMIT :limit", sql.Named("owner", owner), sql.Named("issue", q.Category), sql.Named("after", cursor.After), sql.Named("limit", q.Limit+1))
		if err != nil {
			return out, err
		}
		defer rows.Close()
		var position, last string
		for rows.Next() {
			var item QualityItem
			if err = rows.Scan(&position, &item.Category, &item.ID, &item.EntityID, &item.Label, &item.Kind, &item.Detail); err != nil {
				return out, err
			}
			if len(out.Items) == q.Limit {
				out.NextCursor = base64.RawURLEncoding.EncodeToString([]byte(JSON(qualityCursor{Filter: filter, After: last, Revision: out.Revision})))
				break
			}
			out.Items = append(out.Items, item)
			last = position + ":" + item.Category + ":" + item.ID
		}
		return out, rows.Err()
	})
}
