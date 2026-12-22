package memory

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

var _ DomainStore = (*SQLite)(nil)

const domainBudget = 42000

type domainCursor struct {
	Filter   string `json:"filter"`
	Revision int64  `json:"revision"`
	After    string `json:"after,omitempty"`
	Stamp    string `json:"stamp,omitempty"`
	Category string `json:"category,omitempty"`
	Index    int    `json:"index,omitempty"`
	Before   int64  `json:"before,omitempty"`
	Offset   int    `json:"offset,omitempty"`
}

func domainContinuation(raw string, filter any, owner string, revision int64) (domainCursor, error) {
	hash := canonicalHash(struct {
		Owner  string
		Filter any
	}{owner, filter})
	c := domainCursor{Filter: hash, Revision: revision}
	if raw == "" {
		return c, nil
	}
	b, err := base64.RawURLEncoding.DecodeString(raw)
	if len(raw) > 8192 || err != nil || json.Unmarshal(b, &c) != nil || c.Filter != hash || c.Index < 0 || c.Offset < 0 || c.Before < 0 || len(c.After) > 200 || len(c.Stamp) > 100 || len(c.Category) > 30 {
		return c, Fail("INVALID_CURSOR", "Reuse this cursor with unchanged arguments and owner.")
	}
	if c.Revision != revision {
		return c, Fail("STALE_PLAN", "Stored data changed. Restart the search/read instead of mixing versions.")
	}
	return c, nil
}
func domainEncode(c domainCursor) string {
	return base64.RawURLEncoding.EncodeToString([]byte(JSON(c)))
}
func domainLimit(n int) (int, error) {
	if n == 0 {
		return 10, nil
	}
	if n < 1 || n > 50 {
		return 0, Fail("INVALID_QUERY", "limit must be between 1 and 50.")
	}
	return n, nil
}
func domainFold(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Mn, r) {
			return -1
		}
		return unicode.ToLower(r)
	}, norm.NFD.String(s))
}
func domainWords(s string) []string {
	return strings.FieldsFunc(domainFold(s), func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) })
}
func domainContains(text string, words []string) bool {
	tokens := map[string]bool{}
	for _, word := range domainWords(text) {
		tokens[word] = true
	}
	for _, w := range words {
		if !tokens[w] {
			return false
		}
	}
	return true
}

func domainResolve(ctx context.Context, tx *sql.Tx, owner string, q *DomainSelector) (string, error) {
	if q == nil {
		return "", nil
	}
	bindings := []KnowledgeEntity{{Ref: "entity", ID: q.ID, Name: q.Name, Kind: q.Kind}}
	if err := validateKnowledgeEntities(bindings, false); err != nil {
		return "", err
	}
	r, ids, _, err := resolveKnowledgeEntities(ctx, tx, owner, bindings)
	if err != nil {
		return "", err
	}
	if r[0].Error != "" {
		details := map[string]any{"resolutions": r}
		if r[0].Error == "ENTITY_MERGED" && r[0].Entity != nil {
			e, eerr := sqliteEntity(ctx, tx, owner, r[0].Entity.ID)
			if eerr != nil {
				return "", eerr
			}
			details["merged_into"] = e.MergedInto
		}
		return "", &Error{Code: r[0].Error, Message: "Resolve the identity with search_entities/read_objects; no approximate candidate was selected.", Details: details}
	}
	return ids["entity"], nil
}

func domainObject(category, id string, v any, labels []EntityLabel) DomainObject {
	o := DomainObject{Category: category, ID: id, Version: summary(v).Version, Data: v, Entities: labels}
	if len(JSON(o)) > 20000 {
		o.Data = summary(v)
		o.Omitted = []string{"full"}
	}
	return o
}

func (s *SQLite) DomainEntities(ctx context.Context, owner string, q DomainEntityQuery) (DomainPage, error) {
	limit, err := domainLimit(q.Limit)
	if err != nil {
		return DomainPage{}, err
	}
	q.Limit = limit
	if len(q.Query) > 512 || (q.Kind != "" && !validGraphName(q.Kind)) {
		return DomainPage{}, Fail("INVALID_QUERY", "Use a query of at most 512 bytes and a valid kind.")
	}
	return sqliteTransaction(s, ctx, false, func(ctx context.Context, tx *sql.Tx) (DomainPage, error) {
		revision, err := graphClock(ctx, tx, owner)
		if err != nil {
			return DomainPage{}, err
		}
		filter := q
		filter.Cursor = ""
		c, err := domainContinuation(q.Cursor, filter, owner, revision)
		if err != nil {
			return DomainPage{}, err
		}
		rows, err := tx.QueryContext(ctx, "SELECT id,name,aliases,given_names,family_name FROM entities WHERE owner=? AND (?='' OR kind=?) ORDER BY id", owner, q.Kind, q.Kind)
		if err != nil {
			return DomainPage{}, err
		}
		type hit struct {
			id    string
			exact bool
		}
		hits := []hit{}
		needle := domainFold(strings.TrimSpace(q.Query))
		for rows.Next() {
			var id, name, raw, family string
			var given GivenNames
			if err = rows.Scan(&id, &name, &raw, &given, &family); err != nil {
				break
			}
			var aliases []string
			if err = json.Unmarshal([]byte(raw), &aliases); err != nil {
				break
			}
			match, exact := needle == "", false
			for _, v := range entitySearchNames(name, aliases, given, family) {
				f := domainFold(v)
				match = match || strings.Contains(f, needle)
				exact = exact || f == needle
			}
			if match {
				hits = append(hits, hit{id, exact})
			}
		}
		if err == nil {
			err = rows.Err()
		}
		rows.Close()
		if err != nil {
			return DomainPage{}, err
		}
		sort.SliceStable(hits, func(i, j int) bool { return hits[i].exact && !hits[j].exact })
		if c.Index > len(hits) {
			return DomainPage{}, Fail("INVALID_CURSOR", "Candidate cursor is outside this result set.")
		}
		out := DomainPage{Items: []DomainObject{}, Revision: revision, Scope: filter, Complete: true}
		for c.Index < len(hits) {
			e, err := sqliteEntity(ctx, tx, owner, hits[c.Index].id)
			if err != nil {
				return DomainPage{}, err
			}
			item := domainObject("entity", e.ID, e, nil)
			if len(out.Items) >= limit || len(JSON(out))+len(JSON(item)) > domainBudget {
				out.Complete = false
				out.NextCursor = domainEncode(c)
				break
			}
			out.Items = append(out.Items, item)
			c.Index++
		}
		return out, nil
	})
}

func domainSearchValidate(q *DomainSearch) error {
	if q.Corpus == "" {
		q.Corpus = "all"
	}
	if !oneOf(q.Corpus, "all", "memories", "assertions") || len(q.Text) > 512 || len(q.PeriodLabel) > 128 {
		return Fail("INVALID_QUERY", "Choose all/memories/assertions and bounded text/period filters.")
	}
	if strings.TrimSpace(q.Text) != "" && len(domainWords(q.Text)) == 0 {
		return Fail("INVALID_QUERY", "Text must contain at least one literal word or number.")
	}
	if q.Corpus != "assertions" && (q.Type != "" || q.Role != "" || q.ContextID != "" || q.At != "" || q.PeriodLabel != "" || len(q.Properties) > 0) {
		return Fail("INVALID_QUERY", "Assertion filters require corpus=assertions.")
	}
	if q.Corpus != "memories" && (q.From != "" || q.To != "") {
		return Fail("INVALID_QUERY", "Narrative date filters require corpus=memories.")
	}
	if q.Corpus != "memories" && q.Tag != "" {
		return Fail("INVALID_QUERY", "Tag filters require corpus=memories.")
	}
	var err error
	if q.Tag, err = memoryTagFilter(q.Tag); err != nil {
		return err
	}
	if q.Kind != "" && ((q.Corpus == "all") || (q.Corpus == "memories" && !oneOf(q.Kind, "event", "fact", "decision")) || (q.Corpus == "assertions" && !oneOf(q.Kind, "relation", "attribute"))) {
		return Fail("INVALID_QUERY", "kind must match the explicitly selected corpus.")
	}
	if q.Role != "" && (!oneOf(q.Role, "subject", "object", "context") || q.Entity == nil) {
		return Fail("INVALID_QUERY", "An assertion role requires an entity and subject/object/context.")
	}
	if q.ContextID != "" && !ValidID(q.ContextID) {
		return Fail("INVALID_QUERY", "context_id must be a verified UUID.")
	}
	if q.Type != "" && !validGraphName(q.Type) {
		return Fail("INVALID_QUERY", "type must be a registered identifier.")
	}
	if len(q.Properties) > 4 || (len(q.Properties) > 0 && q.Type == "") {
		return Fail("INVALID_QUERY", "Use at most four property comparisons and an exact assertion type.")
	}
	for _, v := range []string{q.At, q.From, q.To} {
		if v != "" {
			if _, _, _, err := Period(v); err != nil {
				return err
			}
		}
	}
	if q.From != "" && q.To != "" {
		start, _, _, _ := Period(q.From)
		_, end, _, _ := Period(q.To)
		if start >= end {
			return Fail("INVALID_DATE", "from must not follow to.")
		}
	}
	return nil
}

func (s *SQLite) DomainSearch(ctx context.Context, owner string, q DomainSearch) (DomainPage, error) {
	limit, err := domainLimit(q.Limit)
	if err != nil {
		return DomainPage{}, err
	}
	q.Limit = limit
	if err = domainSearchValidate(&q); err != nil {
		return DomainPage{}, err
	}
	return sqliteTransaction(s, ctx, false, func(ctx context.Context, tx *sql.Tx) (DomainPage, error) {
		revision, err := graphClock(ctx, tx, owner)
		if err != nil {
			return DomainPage{}, err
		}
		filter := q
		filter.Cursor = ""
		c, err := domainContinuation(q.Cursor, filter, owner, revision)
		if err != nil {
			return DomainPage{}, err
		}
		entity, err := domainResolve(ctx, tx, owner, q.Entity)
		if err != nil {
			return DomainPage{}, err
		}
		if q.ContextID != "" {
			if _, err = activeEntity(ctx, tx, owner, q.ContextID); err != nil {
				return DomainPage{}, err
			}
		}
		if q.Type != "" {
			found := false
			for _, kind := range []string{"relation", "attribute"} {
				if q.Kind != "" && q.Kind != kind {
					continue
				}
				_, e := sqliteGraphType(ctx, tx, owner, kind, q.Type)
				if e == nil {
					found = true
				} else if Code(e) != "UNKNOWN_TYPE" {
					return DomainPage{}, e
				}
			}
			if !found {
				return DomainPage{}, Fail("UNKNOWN_TYPE", "Inspect get_schema for the registered type.")
			}
		}
		queries := []string{}
		args := []any{}
		if q.Corpus != "assertions" {
			query := "SELECT 'memory' AS category,id,created_at AS stamp FROM memories m WHERE owner=?"
			args = append(args, owner)
			if q.Kind != "" {
				query += " AND kind=?"
				args = append(args, q.Kind)
			}
			if entity != "" {
				query += " AND EXISTS(SELECT 1 FROM memory_entities e WHERE e.owner=m.owner AND e.memory_id=m.id AND e.entity_id=?)"
				args = append(args, entity)
			}
			if q.Tag != "" {
				query += " AND " + sqliteMemoryTagCondition
				args = append(args, q.Tag)
			}
			if q.From != "" {
				start, _, _, _ := Period(q.From)
				query += " AND (time_end='' OR time_end>?)"
				args = append(args, start)
			}
			if q.To != "" {
				_, end, _, _ := Period(q.To)
				query += " AND (time_start='' OR time_start<?)"
				args = append(args, end)
			}
			queries = append(queries, query)
		}
		if q.Corpus != "memories" {
			query := "SELECT 'assertion' AS category,id,created_at AS stamp FROM graph_assertions WHERE owner=?"
			args = append(args, owner)
			if len(q.Properties) > 0 {
				definitions, err := propertySearchTypes(ctx, tx, owner, q.Kind, q.Type)
				if err != nil {
					return DomainPage{}, err
				}
				clauses, values, err := propertyConditions("payload", q.Properties, definitions)
				if err != nil {
					return DomainPage{}, err
				}
				appendPropertyConditions(&query, &args, clauses, values)
			}
			if q.Kind != "" {
				query += " AND kind=?"
				args = append(args, q.Kind)
			}
			if entity != "" {
				if q.Role != "" {
					query += " AND " + q.Role + "_id=?"
					args = append(args, entity)
				} else {
					query += " AND (subject_id=? OR object_id=? OR context_id=?)"
					args = append(args, entity, entity, entity)
				}
			}
			for _, f := range []struct{ col, value string }{{"type_name", q.Type}, {"context_id", q.ContextID}, {"period_label", q.PeriodLabel}} {
				if f.value != "" {
					query += " AND " + f.col + "=?"
					args = append(args, f.value)
				}
			}
			if q.At != "" {
				start, end, _, _ := Period(q.At)
				query += " AND (time_end='' OR time_end>?) AND (time_start='' OR time_start<?)"
				args = append(args, start, end)
			}
			queries = append(queries, query)
		}
		query := "SELECT category,id,stamp FROM (" + strings.Join(queries, " UNION ALL ") + ") WHERE (?='' OR stamp<? OR (stamp=? AND (id,category)>(?,?))) ORDER BY stamp DESC,id,category LIMIT 501"
		args = append(args, c.Stamp, c.Stamp, c.Stamp, c.After, c.Category)
		rows, err := tx.QueryContext(ctx, query, args...)
		if err != nil {
			return DomainPage{}, err
		}
		type candidate struct{ category, id, stamp string }
		candidates := []candidate{}
		for rows.Next() {
			var v candidate
			if err = rows.Scan(&v.category, &v.id, &v.stamp); err != nil {
				break
			}
			candidates = append(candidates, v)
		}
		if err == nil {
			err = rows.Err()
		}
		rows.Close()
		if err != nil {
			return DomainPage{}, err
		}
		out := DomainPage{Items: []DomainObject{}, Revision: revision, Scope: map[string]any{"filters": filter, "entity_id": entity, "corpus": q.Corpus, "text_match": "literal_words_and"}, Complete: true}
		words := domainWords(q.Text)
		cache := map[string]Entity{}
		for i, candidate := range candidates {
			if i == 500 {
				out.Complete = false
				break
			}
			v, err := graphObject(ctx, tx, owner, candidate.category, candidate.id)
			if err != nil {
				return DomainPage{}, err
			}
			text := ""
			ids := []string{}
			switch r := v.(type) {
			case Record:
				text = r.Text
				for _, e := range r.Entities {
					ids = append(ids, e.ID)
				}
			case Assertion:
				d, err := sqliteGraphType(ctx, tx, owner, r.Kind, r.Type)
				if err != nil {
					return DomainPage{}, err
				}
				text = r.Type + " " + d.Description + " " + r.PeriodLabel
				if value, ok := r.Value.(string); ok {
					text += " " + value
				}
				for name, value := range r.Properties {
					literal := JSON(value)
					if s, ok := value.(string); ok {
						literal = s
					}
					text += " " + name + " " + literal
				}
				ids = []string{r.SubjectID, r.ObjectID, r.ContextID}
			}
			labels := []EntityLabel{}
			seen := map[string]bool{}
			for _, id := range ids {
				if id == "" || seen[id] {
					continue
				}
				seen[id] = true
				e, ok := cache[id]
				if !ok {
					e, err = sqliteEntity(ctx, tx, owner, id)
					if err != nil {
						return DomainPage{}, err
					}
					cache[id] = e
				}
				labels = append(labels, knowledgeLabel(e))
				if candidate.category == "assertion" {
					text += " " + e.Name + " " + strings.Join(e.Aliases, " ")
				}
			}
			if domainContains(text, words) {
				item := domainObject(candidate.category, candidate.id, v, labels)
				if len(out.Items) >= limit || len(JSON(out))+len(JSON(item)) > domainBudget {
					out.Complete = false
					break
				}
				out.Items = append(out.Items, item)
			}
			c.Stamp, c.After, c.Category = candidate.stamp, candidate.id, candidate.category
		}
		if !out.Complete {
			out.NextCursor = domainEncode(c)
		}
		return out, nil
	})
}

func domainHistory(ctx context.Context, tx *sql.Tx, owner string, r DomainRef, before int64, current any) (int64, any, error) {
	query := ""
	args := []any{owner, r.ID}
	switch r.Category {
	case "memory":
		query = "SELECT version,payload FROM revisions WHERE owner=? AND memory_id=?"
	case "assertion":
		query = "SELECT version,payload FROM graph_revisions WHERE owner=? AND assertion_id=?"
	case "entity":
		query = "SELECT version,payload FROM admin_revisions WHERE owner=? AND id=? AND category='entity'"
	}
	if before > 0 {
		query += " AND version<?"
		args = append(args, before)
	}
	var version int64
	var raw string
	err := tx.QueryRowContext(ctx, query+" ORDER BY version DESC LIMIT 1", args...).Scan(&version, &raw)
	if err != nil {
		return 0, nil, err
	}
	var data any
	err = decodeGraphJSON([]byte(raw), &data)
	if err != nil {
		return 0, nil, err
	}
	entry := HistoryEntry{Version: version, Payload: data}
	// Match the legacy GraphHistory provenance precedence in the same snapshot:
	// the following version's correction evidence, then historical local audit.
	var following any
	if summary(current).Version == version+1 {
		following = current
	} else {
		var nextRaw string
		nextQuery := ""
		nextArgs := []any{owner, r.ID, version + 1}
		switch r.Category {
		case "memory":
			nextQuery = "SELECT payload FROM revisions WHERE owner=? AND memory_id=? AND version=?"
		case "assertion":
			nextQuery = "SELECT payload FROM graph_revisions WHERE owner=? AND assertion_id=? AND version=?"
		case "entity":
			nextQuery = "SELECT payload FROM admin_revisions WHERE owner=? AND id=? AND version=? AND category='entity'"
		}
		err = tx.QueryRowContext(ctx, nextQuery, nextArgs...).Scan(&nextRaw)
		if err == nil {
			following = json.RawMessage(nextRaw)
		} else if !errors.Is(err, sql.ErrNoRows) {
			return 0, nil, err
		}
	}
	if following != nil {
		var evidence struct {
			Source       *Source `json:"source"`
			ChangeSource *Source `json:"change_source"`
		}
		if err = json.Unmarshal([]byte(JSON(following)), &evidence); err != nil {
			return 0, nil, err
		}
		entry.CorrectionSource = evidence.ChangeSource
		if r.Category == "entity" {
			entry.CorrectionSource = evidence.Source
		}
	}
	if entry.CorrectionSource == nil {
		var source string
		err = tx.QueryRowContext(ctx, "SELECT source FROM graph_audit WHERE owner=? AND target_id=? AND version=? AND source IS NOT NULL AND action NOT LIKE 'import_%' ORDER BY sequence DESC LIMIT 1", owner, r.ID, version+1).Scan(&source)
		if err == nil {
			if err = json.Unmarshal([]byte(source), &entry.CorrectionSource); err != nil {
				return 0, nil, err
			}
		} else if !errors.Is(err, sql.ErrNoRows) {
			return 0, nil, err
		}
	}
	if entry.CorrectionSource != nil {
		err = tx.QueryRowContext(ctx, "SELECT created_at FROM graph_audit WHERE owner=? AND target_id=? AND version=? AND source=? AND action NOT LIKE 'import_%' AND action NOT LIKE 'purge_%' ORDER BY sequence DESC LIMIT 1", owner, r.ID, version+1, JSON(entry.CorrectionSource)).Scan(&entry.ChangedAt)
		if err != nil && !errors.Is(err, sql.ErrNoRows) {
			return 0, nil, err
		}
	}
	return version, entry, nil
}

func (s *SQLite) DomainRead(ctx context.Context, owner string, q DomainRead) (DomainReadPage, error) {
	limit, err := domainLimit(q.Limit)
	if err != nil {
		return DomainReadPage{}, err
	}
	q.Limit = limit
	if q.View == "" {
		q.View = "full"
	}
	if !oneOf(q.View, "full", "content", "evidence", "history") || len(q.Objects) < 1 || len(q.Objects) > 20 {
		return DomainReadPage{}, Fail("INVALID_QUERY", "Read 1–20 objects with full/content/evidence/history view.")
	}
	seen := map[string]bool{}
	for _, r := range q.Objects {
		key := r.Category + ":" + r.ID
		if !oneOf(r.Category, "entity", "memory", "assertion") || !ValidID(r.ID) || seen[key] {
			return DomainReadPage{}, Fail("INVALID_QUERY", "Use distinct entity/memory/assertion references.")
		}
		seen[key] = true
	}
	return sqliteTransaction(s, ctx, false, func(ctx context.Context, tx *sql.Tx) (DomainReadPage, error) {
		revision, err := graphClock(ctx, tx, owner)
		if err != nil {
			return DomainReadPage{}, err
		}
		filter := q
		filter.Cursor = ""
		c, err := domainContinuation(q.Cursor, filter, owner, revision)
		if err != nil {
			return DomainReadPage{}, err
		}
		if c.Index > len(q.Objects) {
			return DomainReadPage{}, Fail("INVALID_CURSOR", "Object cursor is outside the request.")
		}
		out := DomainReadPage{Items: []DomainReadItem{}, Revision: revision, Complete: true}
		for c.Index < len(q.Objects) {
			r := q.Objects[c.Index]
			v, err := graphObject(ctx, tx, owner, r.Category, r.ID)
			if err != nil {
				return DomainReadPage{}, err
			}
			version := summary(v).Version
			if q.View == "history" {
				version, v, err = domainHistory(ctx, tx, owner, r, c.Before, v)
				if errors.Is(err, sql.ErrNoRows) {
					c.Index++
					c.Before = 0
					c.Offset = 0
					continue
				}
				if err != nil {
					return DomainReadPage{}, err
				}
			}
			var data map[string]any
			if err = decodeGraphJSON([]byte(JSON(v)), &data); err != nil {
				return DomainReadPage{}, err
			}
			if q.View == "evidence" {
				data = map[string]any{"source": data["source"], "change_source": data["change_source"]}
			} else if q.View == "content" {
				delete(data, "source")
				delete(data, "change_source")
			}
			item := DomainReadItem{Category: r.Category, ID: r.ID, Version: version, View: q.View, Data: data}
			raw := []byte(JSON(data))
			nextOffset := 0
			if len(JSON(item)) > 20000 || c.Offset > 0 {
				if c.Offset >= len(raw) || !utf8.Valid(raw[c.Offset:]) {
					return DomainReadPage{}, Fail("INVALID_CURSOR", "Invalid JSON fragment boundary.")
				}
				end := min(len(raw), c.Offset+4000)
				for end < len(raw) && !utf8.RuneStart(raw[end]) {
					end--
				}
				item.Data = nil
				item.Fragment = &DomainFragment{Encoding: "json-text", Offset: c.Offset, TotalBytes: len(raw), Text: string(raw[c.Offset:end]), Complete: end == len(raw)}
				if end < len(raw) {
					nextOffset = end
				}
			}
			if len(out.Items) >= limit || len(JSON(out))+len(JSON(item)) > domainBudget {
				out.Complete = false
				out.NextCursor = domainEncode(c)
				break
			}
			out.Items = append(out.Items, item)
			c.Offset = nextOffset
			if nextOffset == 0 {
				if q.View == "history" {
					c.Before = version
				} else {
					c.Index++
					c.Before = 0
				}
			}
		}
		return out, nil
	})
}
