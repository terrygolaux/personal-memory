package memory

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strconv"
	"strings"
)

type knowledgeCursor struct {
	Filter   string `json:"filter"`
	Revision int64  `json:"revision"`
	Offset   int    `json:"offset,omitempty"`
	After    string `json:"after,omitempty"`
}

func parseKnowledgeCursor(raw, filter string, revision int64) (knowledgeCursor, error) {
	c := knowledgeCursor{Filter: filter, Revision: revision}
	if raw == "" {
		return c, nil
	}
	if len(raw) > 8192 {
		return c, Fail("INVALID_CURSOR", "Invalid knowledge cursor.")
	}
	b, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil || json.Unmarshal(b, &c) != nil || c.Filter != filter || c.Offset < 0 || c.Offset > 100000 || len(c.After) > 2048 {
		return c, Fail("INVALID_CURSOR", "Continue this subquery with unchanged filters, identity bindings and owner.")
	}
	if c.Revision != revision {
		return c, Fail("STALE_PLAN", "The graph changed between pages. Restart this query; do not combine different revisions.")
	}
	return c, nil
}

func encodeKnowledgeCursor(c knowledgeCursor) string {
	return base64.RawURLEncoding.EncodeToString([]byte(JSON(c)))
}

func (s *SQLite) QueryKnowledge(ctx context.Context, owner string, request KnowledgeRequest) (KnowledgeResponse, error) {
	if len(request.Queries) < 1 || len(request.Queries) > 10 || len(JSON(request)) > 24000 {
		return KnowledgeResponse{}, Fail("INVALID_QUERY", "Use 1–10 subqueries within 24000 bytes.")
	}
	if err := validateKnowledgeEntities(request.Entities, false); err != nil {
		return KnowledgeResponse{}, err
	}
	keys := map[string]bool{}
	for _, q := range request.Queries {
		if !validGraphName(q.Key) || keys[q.Key] {
			return KnowledgeResponse{}, Fail("INVALID_QUERY", "Use distinct ASCII subquery keys.")
		}
		keys[q.Key] = true
	}
	return sqliteTransaction(s, ctx, false, func(ctx context.Context, tx *sql.Tx) (KnowledgeResponse, error) {
		revision, err := graphClock(ctx, tx, owner)
		if err != nil {
			return KnowledgeResponse{}, err
		}
		resolutions, ids, _, err := resolveKnowledgeEntities(ctx, tx, owner, request.Entities)
		if err != nil {
			return KnowledgeResponse{}, err
		}
		out := KnowledgeResponse{Revision: revision, Resolutions: resolutions, Results: []KnowledgeResult{}}
		budget := (48000 - len(JSON(resolutions)) - 1000) / len(request.Queries)
		for _, q := range request.Queries {
			result, e := queryKnowledge(ctx, tx, owner, request.Entities, resolutions, ids, q, revision, budget)
			if e != nil {
				var app *Error
				if !errors.As(e, &app) {
					return KnowledgeResponse{}, e
				}
				result = KnowledgeResult{Key: q.Key, Error: app.Code, Message: app.Message, Complete: false}
			}
			out.Results = append(out.Results, result)
		}
		return out, nil
	})
}

func queryKnowledge(ctx context.Context, tx *sql.Tx, owner string, bindings []KnowledgeEntity, resolutions []KnowledgeResolution, ids map[string]string, q KnowledgeQuery, revision int64, budget int) (KnowledgeResult, error) {
	out := KnowledgeResult{Key: q.Key, Scope: "filtered_stored_assertions"}
	if (len(q.Match) == 0) == (q.Memory == nil) || len(q.Match) > 4 || q.Limit < 0 || q.Limit > 50 || !oneOf(q.Aggregate, "", "count", "min", "max") || !oneOf(q.OrderBy, "", "created_at", "value") || len(q.GroupBy) > 3 {
		return out, Fail("INVALID_QUERY", "Select graph matches OR memory, a supported aggregate/order and limit 1–50.")
	}
	if q.Limit == 0 {
		q.Limit = 10
	}
	filterQuery := q
	filterQuery.Cursor = ""
	filter := canonicalHash(struct {
		Owner    string
		Bindings []KnowledgeEntity
		Query    KnowledgeQuery
	}{owner, bindings, filterQuery})
	cursor, err := parseKnowledgeCursor(q.Cursor, filter, revision)
	if err != nil {
		return out, err
	}
	if q.Memory != nil {
		out.Scope = "filtered_stored_memories"
		if q.Aggregate != "" || len(q.GroupBy) > 0 || q.OrderBy != "" || q.Descending || cursor.Offset != 0 {
			return out, Fail("INVALID_QUERY", "Narrative subqueries use existing literal search order, without graph aggregation.")
		}
		m := q.Memory
		entity := ""
		if m.Entity != "" {
			entity, err = knowledgeReference(m.Entity, resolutions, ids)
			if err != nil {
				return out, err
			}
		}
		page, err := sqliteSearchBudget(ctx, tx, owner, Query{EntityID: entity, Text: m.Text, Kind: m.Kind, From: m.From, To: m.To, Limit: q.Limit, Cursor: cursor.After}, false, budget-1000)
		if err != nil {
			return out, err
		}
		out.Memories = page.Items
		out.Complete = page.NextCursor == ""
		if page.NextCursor != "" {
			cursor.After = page.NextCursor
			out.NextCursor = encodeKnowledgeCursor(cursor)
		}
		if len(JSON(out)) > budget {
			return KnowledgeResult{}, Fail("RESPONSE_TOO_LARGE", "A complete narrative page exceeds this subquery's budget; reduce limit or request fewer subqueries.")
		}
		return out, nil
	}
	if cursor.After != "" {
		return out, Fail("INVALID_CURSOR", "Graph query received a narrative cursor.")
	}
	plan, err := planKnowledge(ctx, tx, owner, q, resolutions, ids)
	if err != nil {
		return out, err
	}
	if oneOf(q.Aggregate, "min", "max") || q.OrderBy == "value" {
		var unsafe int
		if err = tx.QueryRowContext(ctx, "WITH matched AS ("+plan.primary+") SELECT EXISTS(SELECT 1 FROM matched WHERE value < -9007199254740991 OR value > 9007199254740991)", plan.args...).Scan(&unsafe); err != nil {
			return out, err
		}
		if unsafe != 0 {
			return out, Fail("INVALID_VALUE", "Numeric order/min/max would exceed the exact interoperable range +/- (2^53-1); fetch the raw facts instead.")
		}
	}
	if q.Aggregate != "" {
		return aggregateKnowledge(ctx, tx, owner, q, plan, cursor, budget)
	}
	if len(q.GroupBy) > 0 {
		return out, Fail("INVALID_QUERY", "group_by requires an aggregate.")
	}
	order := "created_at"
	if q.OrderBy == "value" {
		order = "value"
	}
	direction := "ASC"
	if q.Descending {
		direction = "DESC"
	}
	query := "WITH matched AS (" + plan.primary + ") SELECT id FROM matched ORDER BY " + order + " " + direction + ",id " + direction + " LIMIT ? OFFSET ?"
	args := append(append([]any{}, plan.args...), q.Limit+1, cursor.Offset)
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return out, err
	}
	matched := []string{}
	for rows.Next() {
		var id string
		if err = rows.Scan(&id); err != nil {
			break
		}
		matched = append(matched, id)
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if err != nil {
		return out, err
	}
	more := len(matched) > q.Limit
	if more {
		matched = matched[:q.Limit]
	}
	for _, id := range matched {
		fact, e := knowledgeFact(ctx, tx, owner, plan, id)
		if e != nil {
			return out, e
		}
		candidate := out
		candidate.Facts = append(append([]KnowledgeFact{}, out.Facts...), fact)
		candidate.Entities, e = knowledgeFactLabels(ctx, tx, owner, candidate.Facts, nil)
		if e != nil {
			return out, e
		}
		if len(JSON(candidate))+512 > budget {
			if len(out.Facts) == 0 {
				return out, Fail("RESPONSE_TOO_LARGE", "One complete proof exceeds the budget; use fewer subqueries or joins.")
			}
			more = true
			break
		}
		out = candidate
	}
	out.Complete = !more
	if more {
		cursor.Offset += len(out.Facts)
		out.NextCursor = encodeKnowledgeCursor(cursor)
	}
	return out, nil
}

type knowledgePlan struct {
	fromWhere, primary string
	args               []any
	matches            int
}

func planKnowledge(ctx context.Context, tx *sql.Tx, owner string, q KnowledgeQuery, resolutions []KnowledgeResolution, ids map[string]string) (knowledgePlan, error) {
	p := knowledgePlan{matches: len(q.Match)}
	from := "graph_assertions a0"
	conditions := []string{}
	variables := map[string]string{}
	numericPrimary := false
	for i, m := range q.Match {
		if len(m.Types) < 1 || len(m.Types) > 8 || !oneOf(m.Kind, "", "relation", "attribute") || len(m.Values) > 4 || (m.PeriodLabel != "" && !textValid(m.PeriodLabel, 128)) {
			return p, Fail("INVALID_QUERY", "Each match needs 1–8 registered types, a valid kind and at most four scalar comparisons.")
		}
		a := fmt.Sprintf("a%d", i)
		if i > 0 {
			from += " JOIN graph_assertions " + a + " ON " + a + ".owner=a0.owner"
		}
		conditions = append(conditions, a+".owner=?")
		p.args = append(p.args, owner)
		types := []string{}
		seenTypes := map[string]bool{}
		propertyTypes := []GraphType{}
		numeric := true
		for _, name := range m.Types {
			if !validGraphName(name) || seenTypes[name] {
				return p, Fail("INVALID_TYPE", "Use distinct registered type identifiers.")
			}
			seenTypes[name] = true
			definitions := []GraphType{}
			for _, kind := range []string{"relation", "attribute"} {
				if m.Kind != "" && m.Kind != kind {
					continue
				}
				d, e := sqliteGraphType(ctx, tx, owner, kind, name)
				if e == nil {
					definitions = append(definitions, d)
				} else if Code(e) != "UNKNOWN_TYPE" {
					return p, e
				}
			}
			if len(definitions) == 0 {
				return p, Fail("UNKNOWN_TYPE", "Inspect get_schema: a requested exact type does not exist.")
			}
			if len(definitions) != 1 {
				return p, Fail("INVALID_TYPE", "This identifier has multiple categories; specify kind.")
			}
			d := definitions[0]
			propertyTypes = append(propertyTypes, d)
			numeric = numeric && d.Category == "attribute" && d.ValueType == "number"
			for _, comparison := range m.Values {
				if d.Category != "attribute" {
					return p, Fail("INVALID_VALUE", "Value filters require attributes.")
				}
				if e := validateGraphValue(comparison.Value, d.ValueType); e != nil {
					return p, e
				}
			}
			types = append(types, "("+a+".kind=? AND "+a+".type_name=?)")
			p.args = append(p.args, d.Category, name)
		}
		conditions = append(conditions, "("+strings.Join(types, " OR ")+")")
		propertyClauses, propertyArgs, err := propertyConditions(a+".payload", m.Properties, propertyTypes)
		if err != nil {
			return p, err
		}
		conditions = append(conditions, propertyClauses...)
		p.args = append(p.args, propertyArgs...)
		if i == 0 {
			numericPrimary = numeric && len(m.Types) == 1
		}
		previous := map[string]bool{}
		for name := range variables {
			previous[name] = true
		}
		connected := i == 0
		for _, endpoint := range []struct{ column, value string }{{"subject_id", m.Subject}, {"object_id", m.Object}, {"context_id", m.Context}} {
			if endpoint.value == "" {
				continue
			}
			column := a + "." + endpoint.column
			if strings.HasPrefix(endpoint.value, "?") {
				name := strings.TrimPrefix(endpoint.value, "?")
				if !validGraphName(name) {
					return p, Fail("INVALID_REFERENCE", "Use ASCII variable names after ?.")
				}
				if previous[name] {
					connected = true
				}
				if bound := variables[name]; bound != "" {
					conditions = append(conditions, column+"="+bound)
				} else {
					variables[name] = column
					conditions = append(conditions, column+" IS NOT NULL")
				}
			} else {
				id, e := knowledgeReference(endpoint.value, resolutions, ids)
				if e != nil {
					return p, e
				}
				conditions = append(conditions, column+"=?")
				p.args = append(p.args, id)
			}
		}
		if !connected {
			return p, Fail("INVALID_QUERY", "Each additional match must share a ?variable with an earlier match; use separate subqueries for independent questions.")
		}
		if m.At != "" {
			start, end, _, e := Period(m.At)
			if e != nil {
				return p, e
			}
			conditions = append(conditions, "("+a+".time_start='' OR "+a+".time_start<?) AND ("+a+".time_end='' OR "+a+".time_end>?)")
			p.args = append(p.args, end, start)
		}
		if m.PeriodLabel != "" {
			conditions = append(conditions, a+".period_label=?")
			p.args = append(p.args, m.PeriodLabel)
		}
		for _, comparison := range m.Values {
			op := map[string]string{"eq": "=", "ne": "!=", "lt": "<", "lte": "<=", "gt": ">", "gte": ">="}[comparison.Op]
			if op == "" || (!oneOf(comparison.Op, "eq", "ne") && !numeric) {
				return p, Fail("INVALID_VALUE", "Use supported comparisons; ordered comparisons need numeric attributes.")
			}
			value, kind, e := knowledgeScalar(comparison.Value)
			if e != nil {
				return p, e
			}
			conditions = append(conditions, "json_type("+a+".payload,'$.value') IN ("+kind+") AND json_extract("+a+".payload,'$.value')"+op+"?")
			p.args = append(p.args, value)
		}
	}
	if (oneOf(q.Aggregate, "min", "max") || q.OrderBy == "value") && !numericPrimary {
		return p, Fail("INVALID_QUERY", "Numeric order/min/max require exactly one first-clause numeric attribute type. Group comparable contexts explicitly.")
	}
	p.fromWhere = " FROM " + from + " WHERE " + strings.Join(conditions, " AND ")
	p.primary = "SELECT DISTINCT a0.id,a0.created_at,a0.subject_id,a0.object_id,a0.context_id,a0.type_name,a0.period_label,json_extract(a0.payload,'$.value') AS value" + p.fromWhere
	return p, nil
}

func knowledgeScalar(value any) (any, string, error) {
	switch v := value.(type) {
	case string:
		return v, "'text'", nil
	case bool:
		return v, "'true','false'", nil
	default:
		b, e := json.Marshal(v)
		if e != nil {
			return nil, "", Fail("INVALID_VALUE", "Use a scalar value.")
		}
		n, e := strconv.ParseFloat(string(b), 64)
		if e != nil || math.IsInf(n, 0) || math.IsNaN(n) {
			return nil, "", Fail("INVALID_VALUE", "Use a finite numeric value.")
		}
		// SQLite numbers cannot compare arbitrarily large JSON integers exactly.
		if math.Abs(n) > 9007199254740991 {
			return nil, "", Fail("INVALID_VALUE", "Numeric comparisons are limited to the exact interoperable range +/- (2^53-1).")
		}
		return n, "'integer','real'", nil
	}
}

func knowledgeFact(ctx context.Context, tx *sql.Tx, owner string, p knowledgePlan, id string) (KnowledgeFact, error) {
	columns, order := []string{}, []string{}
	for i := 0; i < p.matches; i++ {
		a := fmt.Sprintf("a%d.id", i)
		columns = append(columns, a)
		order = append(order, a)
	}
	args := append(append([]any{}, p.args...), id)
	values := make([]string, p.matches)
	dest := make([]any, p.matches)
	for i := range values {
		dest[i] = &values[i]
	}
	err := tx.QueryRowContext(ctx, "SELECT "+strings.Join(columns, ",")+p.fromWhere+" AND a0.id=? ORDER BY "+strings.Join(order, ",")+" LIMIT 1", args...).Scan(dest...)
	if err != nil {
		return KnowledgeFact{}, err
	}
	out := KnowledgeFact{}
	for i, id := range values {
		assertion, e := sqliteAssertion(ctx, tx, owner, id)
		if e != nil {
			return out, e
		}
		if i == 0 {
			out.Assertion = assertion
		} else {
			out.Evidence = append(out.Evidence, assertion)
		}
	}
	return out, nil
}

func knowledgeFactLabels(ctx context.Context, tx *sql.Tx, owner string, facts []KnowledgeFact, groups []KnowledgeGroup) ([]EntityLabel, error) {
	all := append([]KnowledgeFact{}, facts...)
	for _, g := range groups {
		if g.Witness != nil {
			all = append(all, *g.Witness)
		}
	}
	labels := []EntityLabel{}
	seen := map[string]bool{}
	for _, fact := range all {
		for _, a := range append([]Assertion{fact.Assertion}, fact.Evidence...) {
			for _, id := range []string{a.SubjectID, a.ObjectID, a.ContextID} {
				if id == "" || seen[id] {
					continue
				}
				e, err := sqliteEntity(ctx, tx, owner, id)
				if err != nil {
					return nil, err
				}
				labels = append(labels, knowledgeLabel(e))
				seen[id] = true
			}
		}
	}
	return labels, nil
}

func aggregateKnowledge(ctx context.Context, tx *sql.Tx, owner string, q KnowledgeQuery, p knowledgePlan, cursor knowledgeCursor, budget int) (KnowledgeResult, error) {
	out := KnowledgeResult{Key: q.Key, Scope: "filtered_stored_assertions"}
	fields := map[string]string{"subject": "subject_id", "object": "object_id", "context": "context_id", "type": "type_name", "period_label": "period_label"}
	columns := []string{}
	seen := map[string]bool{}
	for _, field := range q.GroupBy {
		column := fields[field]
		if column == "" || seen[field] {
			return out, Fail("INVALID_QUERY", "Use distinct supported grouping fields.")
		}
		seen[field] = true
		columns = append(columns, column)
	}
	if q.OrderBy != "" || q.Descending {
		return out, Fail("INVALID_QUERY", "Aggregate groups use stable group order; omit order_by and descending.")
	}
	prefix, suffix := "", ""
	if len(columns) > 0 {
		prefix = strings.Join(columns, ",") + ","
		suffix = " GROUP BY " + strings.Join(columns, ",") + " ORDER BY " + strings.Join(columns, ",")
	}
	valueExpr := "NULL"
	if q.Aggregate != "count" {
		valueExpr = strings.ToUpper(q.Aggregate) + "(value)"
	}
	query := "WITH matched AS (" + p.primary + ") SELECT " + prefix + "COUNT(*)," + valueExpr + " FROM matched" + suffix + " LIMIT ? OFFSET ?"
	args := append(append([]any{}, p.args...), q.Limit+1, cursor.Offset)
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return out, err
	}
	groups := []KnowledgeGroup{}
	for rows.Next() {
		parts := make([]sql.NullString, len(columns))
		dest := []any{}
		for i := range parts {
			dest = append(dest, &parts[i])
		}
		var count int64
		var value any
		dest = append(dest, &count, &value)
		if err = rows.Scan(dest...); err != nil {
			break
		}
		g := KnowledgeGroup{By: map[string]string{}, Count: count, Value: value}
		for i, field := range q.GroupBy {
			g.By[field] = parts[i].String
		}
		groups = append(groups, g)
	}
	if err == nil {
		err = rows.Err()
	}
	rows.Close()
	if err != nil {
		return out, err
	}
	more := len(groups) > q.Limit
	if more {
		groups = groups[:q.Limit]
	}
	for _, g := range groups {
		if q.Aggregate != "count" && g.Count > 0 {
			conditions := []string{"value=?"}
			args := append(append([]any{}, p.args...), g.Value)
			for i, field := range q.GroupBy {
				conditions = append(conditions, columns[i]+" IS ?")
				if g.By[field] == "" && (field == "object" || field == "context") {
					args = append(args, nil)
				} else {
					args = append(args, g.By[field])
				}
			}
			where := strings.Join(conditions, " AND ")
			var id string
			if err = tx.QueryRowContext(ctx, "WITH matched AS ("+p.primary+") SELECT id FROM matched WHERE "+where+" ORDER BY created_at,id LIMIT 1", args...).Scan(&id); err != nil {
				return out, err
			}
			if err = tx.QueryRowContext(ctx, "WITH matched AS ("+p.primary+") SELECT COUNT(*) FROM matched WHERE "+where, args...).Scan(&g.Ties); err != nil {
				return out, err
			}
			fact, e := knowledgeFact(ctx, tx, owner, p, id)
			if e != nil {
				return out, e
			}
			g.Witness = &fact
		}
		candidate := out
		candidate.Groups = append(append([]KnowledgeGroup{}, out.Groups...), g)
		candidate.Entities, err = knowledgeFactLabels(ctx, tx, owner, nil, candidate.Groups)
		if err != nil {
			return out, err
		}
		// Count groups still need labels for endpoint-valued grouping keys.
		known := map[string]bool{}
		for _, e := range candidate.Entities {
			known[e.ID] = true
		}
		for _, group := range candidate.Groups {
			for _, field := range []string{"subject", "object", "context"} {
				id := group.By[field]
				if id == "" || known[id] {
					continue
				}
				e, eerr := sqliteEntity(ctx, tx, owner, id)
				if eerr != nil {
					return out, eerr
				}
				candidate.Entities = append(candidate.Entities, knowledgeLabel(e))
				known[id] = true
			}
		}
		if len(JSON(candidate))+512 > budget {
			if len(out.Groups) == 0 {
				return out, Fail("RESPONSE_TOO_LARGE", "One aggregate proof exceeds the budget; use fewer subqueries or joins.")
			}
			more = true
			break
		}
		out = candidate
	}
	out.Complete = !more
	if more {
		cursor.Offset += len(out.Groups)
		out.NextCursor = encodeKnowledgeCursor(cursor)
	}
	return out, nil
}
