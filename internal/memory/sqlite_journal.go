package memory

import (
	"context"
	"database/sql"
	"sort"
	"strings"
)

const sqliteMemoryTagCondition = "EXISTS(SELECT 1 FROM json_each(m.payload,'$.tags') t WHERE memory_tag_key(t.value)=?)"

func (s *SQLite) JournalTags(ctx context.Context, owner, prefix string) ([]string, error) {
	key, err := memoryTagFilter(prefix)
	if err != nil {
		return nil, err
	}
	return sqliteTransaction(s, ctx, false, func(ctx context.Context, tx *sql.Tx) ([]string, error) {
		rows, err := tx.QueryContext(ctx, `SELECT min(t.value) FROM memories m, json_each(m.payload,'$.tags') t
WHERE m.owner=? AND (?='' OR instr(memory_tag_key(t.value),?)=1)
GROUP BY memory_tag_key(t.value) ORDER BY memory_tag_key(t.value) LIMIT 20`, owner, key, key)
		if err != nil {
			return nil, err
		}
		defer rows.Close()
		tags := []string{}
		for rows.Next() {
			var tag string
			if err := rows.Scan(&tag); err != nil {
				return nil, err
			}
			tags = append(tags, tag)
		}
		return tags, rows.Err()
	})
}

func (s *SQLite) Journal(ctx context.Context, owner string, q JournalQuery) (JournalPage, error) {
	q, err := validateJournal(q)
	if err != nil {
		return JournalPage{}, err
	}
	return sqliteTransaction(s, ctx, false, func(ctx context.Context, tx *sql.Tx) (JournalPage, error) {
		return sqliteJournal(ctx, tx, owner, q)
	})
}

func sqliteJournal(ctx context.Context, tx *sql.Tx, owner string, q JournalQuery) (JournalPage, error) {
	raw := q.Cursor
	q.Cursor = ""
	filter := Hash(struct {
		Owner string
		Query JournalQuery
	}{owner, q})
	after, err := sqliteCursor(raw, filter)
	if err != nil {
		return JournalPage{}, err
	}
	// Summaries span the filtered corpus, not just the displayed page. Read only
	// small metadata; hydrate the bounded page afterwards in the same snapshot.
	query := "SELECT m.id,COALESCE(json_extract(m.payload,'$.occurred_at'),'')," + sqliteMemoryTagCondition + " FROM memories m"
	conditions := []string{"m.owner=?"}
	args := []any{memoryTagKey(DocumentaryTag), owner}
	if q.Text != "" {
		query += " JOIN memory_fts ON memory_fts.rowid=m.rowid"
		conditions = append(conditions, "memory_fts MATCH ?")
		args = append(args, sqliteFTS(q.Text, owner, "", true))
	}
	if q.EntityID != "" {
		conditions = append(conditions, "EXISTS(SELECT 1 FROM memory_entities me WHERE me.owner=m.owner AND me.memory_id=m.id AND me.entity_id=?)")
		args = append(args, q.EntityID)
	}
	if q.Tag != "" {
		conditions = append(conditions, sqliteMemoryTagCondition)
		args = append(args, q.Tag)
	}
	if q.Kind != "" {
		conditions = append(conditions, "m.kind=?")
		args = append(args, q.Kind)
	}
	rows, err := tx.QueryContext(ctx, query+" WHERE "+strings.Join(conditions, " AND "), args...)
	if err != nil {
		return JournalPage{}, err
	}
	defer rows.Close()
	type entry struct{ id, date, order string }
	entries := []entry{}
	buckets := map[string]int{}
	out := JournalPage{Items: []JournalItem{}, Buckets: []JournalBucket{}, Days: map[string]int{}}
	from, _, _, _ := Period(q.From)
	_, to, _, _ := Period(q.To)
	for rows.Next() {
		if err := ctx.Err(); err != nil {
			return out, err
		}
		var id, rawDate string
		var documentary bool
		if err := rows.Scan(&id, &rawDate, &documentary); err != nil {
			return out, err
		}
		if q.Content == "documentary" && !documentary {
			continue
		}
		hidden := q.Content == "lived" && documentary
		date, start, end, err := journalDate(rawDate)
		if err != nil {
			return out, err
		}
		if date == "" {
			if from == "" && to == "" && !hidden {
				out.UndatedCount++
			}
			// An undated memory cannot establish membership of a date range.
			if from != "" || to != "" || q.Period != "undated" {
				continue
			}
		} else {
			if (from != "" && end <= from) || (to != "" && start >= to) {
				continue
			}
			bucket := date
			if len(bucket) > 7 {
				bucket = bucket[:7]
			}
			if !hidden {
				buckets[bucket]++
				if len(date) == 10 {
					out.Days[date]++
				}
			}
			if q.Period == "undated" || (len(q.Period) == 4 && date != q.Period) || (len(q.Period) == 7 && !strings.HasPrefix(date, q.Period)) {
				continue
			}
		}
		if hidden {
			out.HiddenCount++
			continue
		}
		// Civil grouping sorts partial dates after the precise dates of their
		// month/year, without pretending that November means November 1st.
		civil := date
		if len(civil) == 4 {
			civil += "-00-00"
		} else if len(civil) == 7 {
			civil += "-00"
		}
		order := civil + "|" + start
		entries = append(entries, entry{id, date, order})
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	if err := rows.Close(); err != nil {
		return out, err
	}
	if q.EntityID != "" {
		entity, err := sqliteEntity(ctx, tx, owner, q.EntityID)
		if err != nil && Code(err) != "NOT_FOUND" {
			return out, err
		}
		if entity.Kind == "person" {
			out.PersonName = entity.Name
		}
	}
	for date, count := range buckets {
		out.Buckets = append(out.Buckets, JournalBucket{Date: date, Count: count})
	}
	sort.Slice(out.Buckets, func(i, j int) bool { return out.Buckets[i].Date > out.Buckets[j].Date })
	sort.Slice(entries, func(i, j int) bool {
		if entries[i].order == entries[j].order {
			return entries[i].id > entries[j].id
		}
		return entries[i].order > entries[j].order
	})
	out.Total = len(entries)
	index := 0
	if raw != "" {
		// Both directions use stable keys, rather than an offset which changes
		// when a memory is inserted. The key is the first item of that page.
		index = sort.Search(len(entries), func(i int) bool {
			return entries[i].order < after.Sort || entries[i].order == after.Sort && entries[i].id <= after.ID
		})
	} else if q.Focus != "" {
		index = sort.Search(len(entries), func(i int) bool { return entries[i].date <= q.Focus })
	}
	if index > 0 && len(entries) > 0 {
		previous := entries[max(0, index-q.Limit)]
		out.PreviousCursor = makeCursor(filter, previous.order, previous.id)
	}
	used := 0
	for index < len(entries) && len(out.Items) < q.Limit {
		e := entries[index]
		record, err := sqliteRecord(ctx, tx, owner, e.id)
		if err != nil {
			return out, err
		}
		// Use current canonical labels even when the original narrative keeps
		// the historical spelling. All labels are read under this owner.
		for i, link := range record.Entities {
			entity, err := sqliteEntity(ctx, tx, owner, link.ID)
			if err != nil {
				return out, err
			}
			record.Entities[i].Name, record.Entities[i].Kind = entity.Name, entity.Kind
		}
		size := len(JSON(record))
		if len(out.Items) > 0 && used+size > 64000 {
			break
		}
		out.Items = append(out.Items, JournalItem{Record: record, JournalDate: e.date})
		used += size
		index++
	}
	if index < len(entries) {
		next := entries[index]
		out.NextCursor = makeCursor(filter, next.order, next.id)
	}
	// A calendar needs at most 31 day markers, independent of corpus size.
	month := q.CalendarMonth
	if month == "" {
		if len(q.Period) == 7 && q.Period != "undated" {
			month = q.Period
		} else if len(q.Period) == 4 {
			month = q.Period + "-01"
		} else if len(out.Items) > 0 && len(out.Items[0].JournalDate) >= 7 {
			month = out.Items[0].JournalDate[:7]
		} else if len(out.Buckets) > 0 {
			month = out.Buckets[0].Date
			if len(month) == 4 {
				month += "-01"
			}
		}
	}
	out.CalendarMonth = month
	for day := range out.Days {
		if !strings.HasPrefix(day, month+"-") {
			delete(out.Days, day)
		}
	}
	return out, nil
}
