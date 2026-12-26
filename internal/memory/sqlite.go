package memory

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/mattn/go-sqlite3"
)

// SQLite keeps one serialized writer and a small pool of read-only connections.
type SQLite struct {
	writer, reader *sql.DB
	path           string
}

var _ Store = (*SQLite)(nil)

// Older servers must refuse newer payloads that their writes would truncate.
const GraphStorageSchemaVersion = 10

const sqliteDriver = "personal-memory-sqlite3"

func init() {
	sql.Register(sqliteDriver, &sqlite3.SQLiteDriver{ConnectHook: func(conn *sqlite3.SQLiteConn) error {
		if err := conn.RegisterFunc("memory_tag_key", memoryTagKey, true); err != nil {
			return err
		}
		return conn.RegisterFunc("memory_entity_rank", entitySearchRank, true)
	}})
}

func OpenSQLite(path string) (*SQLite, error) {
	if path == "" || path == ":memory:" {
		return nil, fmt.Errorf("a persistent SQLite file is required")
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	if info, e := os.Lstat(absolute); e == nil {
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("database path must be a regular file")
		}
	} else if errors.Is(e, os.ErrNotExist) {
		f, e := os.OpenFile(absolute, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if e != nil {
			return nil, e
		}
		if e = f.Close(); e != nil {
			return nil, e
		}
	} else {
		return nil, e
	}
	if err = os.Chmod(absolute, 0600); err != nil {
		return nil, err
	}
	uri := (&url.URL{Scheme: "file", Path: absolute}).String()
	opts := url.Values{"_foreign_keys": {"on"}, "_busy_timeout": {"1500"}, "_synchronous": {"FULL"}, "_secure_delete": {"on"}, "_cache_size": {"-4096"}}
	opts.Set("mode", "rw")
	opts.Set("_journal_mode", "WAL")
	opts.Set("_txlock", "immediate")
	writer, err := sql.Open(sqliteDriver, uri+"?"+opts.Encode())
	if err != nil {
		return nil, err
	}
	writer.SetMaxOpenConns(1)
	writer.SetMaxIdleConns(1)
	opts.Del("_journal_mode")
	opts.Set("_txlock", "deferred")
	opts.Set("_query_only", "on")
	reader, err := sql.Open(sqliteDriver, uri+"?"+opts.Encode())
	if err != nil {
		writer.Close()
		return nil, err
	}
	reader.SetMaxOpenConns(2)
	reader.SetMaxIdleConns(2)
	return &SQLite{writer: writer, reader: reader, path: absolute}, nil
}

func (s *SQLite) Close(ctx context.Context) error {
	return errors.Join(s.reader.Close(), s.writer.Close())
}
func (s *SQLite) Ping(ctx context.Context) error {
	defer trackStorage(ctx, false)()
	var version int
	if err := s.reader.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version != 1 {
		return fmt.Errorf("SQLite schema is not ready")
	}
	if err := s.reader.QueryRowContext(ctx, "SELECT max(version) FROM graph_migrations").Scan(&version); err != nil || version != GraphStorageSchemaVersion {
		return fmt.Errorf("SQLite graph schema is not ready")
	}
	return nil
}

const sqliteSchema = `
CREATE TABLE memories (
 rowid INTEGER PRIMARY KEY, owner TEXT NOT NULL, id TEXT NOT NULL,
 kind TEXT NOT NULL CHECK(kind IN ('event','fact','decision')),
 text TEXT NOT NULL, status TEXT NOT NULL DEFAULT 'active' CHECK(status IN ('active','retracted')),
 version INTEGER NOT NULL CHECK(version>0), created_at TEXT NOT NULL,
 time_start TEXT NOT NULL, time_end TEXT NOT NULL, payload TEXT NOT NULL CHECK(json_valid(payload)),
 entity_keys TEXT NOT NULL, owner_key TEXT NOT NULL, UNIQUE(owner,id)
);
CREATE INDEX memory_created ON memories(owner,created_at,id);
CREATE INDEX memory_time ON memories(owner,time_start,id);
CREATE TABLE entities (owner TEXT NOT NULL,id TEXT NOT NULL,name TEXT NOT NULL,name_normalized TEXT NOT NULL,
 kind TEXT NOT NULL,PRIMARY KEY(owner,id)) WITHOUT ROWID;
CREATE INDEX entity_lookup ON entities(owner,name_normalized,id);
CREATE TABLE memory_entities (owner TEXT NOT NULL,memory_id TEXT NOT NULL,entity_id TEXT NOT NULL,role TEXT NOT NULL,
 PRIMARY KEY(owner,memory_id,entity_id),
 FOREIGN KEY(owner,memory_id) REFERENCES memories(owner,id) ON DELETE CASCADE,
 FOREIGN KEY(owner,entity_id) REFERENCES entities(owner,id)) WITHOUT ROWID;
CREATE INDEX entity_memories ON memory_entities(owner,entity_id,memory_id);
CREATE TABLE revisions (owner TEXT NOT NULL,memory_id TEXT NOT NULL,version INTEGER NOT NULL,payload TEXT NOT NULL CHECK(json_valid(payload)),
 PRIMARY KEY(owner,memory_id,version),FOREIGN KEY(owner,memory_id) REFERENCES memories(owner,id) ON DELETE CASCADE) WITHOUT ROWID;
CREATE TABLE operations (owner TEXT NOT NULL,key TEXT NOT NULL,hash TEXT NOT NULL,receipt TEXT NOT NULL,
 target_id TEXT NOT NULL,purged INTEGER NOT NULL DEFAULT 0,PRIMARY KEY(owner,key)) WITHOUT ROWID;
CREATE INDEX operation_target ON operations(owner,target_id);
CREATE VIRTUAL TABLE memory_fts USING fts5(text,entity_keys,owner_key,content='memories',content_rowid='rowid',tokenize='unicode61 remove_diacritics 2');
INSERT INTO memory_fts(memory_fts,rank) VALUES('secure-delete',1);
CREATE TRIGGER memory_insert AFTER INSERT ON memories BEGIN
 INSERT INTO memory_fts(rowid,text,entity_keys,owner_key) VALUES(new.rowid,new.text,new.entity_keys,new.owner_key);
END;
CREATE TRIGGER memory_delete AFTER DELETE ON memories BEGIN
 INSERT INTO memory_fts(memory_fts,rowid,text,entity_keys,owner_key) VALUES('delete',old.rowid,old.text,old.entity_keys,old.owner_key);
END;
CREATE TRIGGER memory_update AFTER UPDATE ON memories BEGIN
 INSERT INTO memory_fts(memory_fts,rowid,text,entity_keys,owner_key) VALUES('delete',old.rowid,old.text,old.entity_keys,old.owner_key);
 INSERT INTO memory_fts(rowid,text,entity_keys,owner_key) VALUES(new.rowid,new.text,new.entity_keys,new.owner_key);
END;
PRAGMA user_version=1;
`

func (s *SQLite) Migrate(ctx context.Context) error {
	var version string
	if err := s.writer.QueryRowContext(ctx, "SELECT sqlite_version()").Scan(&version); err != nil {
		return err
	}
	parts := strings.Split(version, ".")
	if len(parts) < 3 {
		return fmt.Errorf("unknown SQLite version")
	}
	a, _ := strconv.Atoi(parts[0])
	b, _ := strconv.Atoi(parts[1])
	c, _ := strconv.Atoi(parts[2])
	if a*1000000+b*1000+c < 3051003 {
		return fmt.Errorf("SQLite 3.51.3 or later is required")
	}
	var current, graphReady int
	if err := s.writer.QueryRowContext(ctx, "PRAGMA user_version").Scan(&current); err != nil {
		return err
	}
	if err := s.writer.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master WHERE type='table' AND name='graph_migrations'").Scan(&graphReady); err != nil {
		return err
	}
	if graphReady != 0 {
		var graphVersion int
		if err := s.writer.QueryRowContext(ctx, "SELECT max(version) FROM graph_migrations").Scan(&graphVersion); err != nil {
			return err
		}
		if graphVersion >= 1 && graphVersion < GraphStorageSchemaVersion {
			if err := s.Backup(ctx, s.path+".before-graph-admin-"+UUID()+".sqlite"); err != nil {
				return fmt.Errorf("pre-admin backup failed: %w", err)
			}
		}
	}
	// Existing memory files get a private, consistent pre-upgrade snapshot.
	// VACUUM INTO must run outside the migration transaction. Failure aborts startup.
	if current == 1 && graphReady == 0 {
		if err := s.Backup(ctx, graphSnapshotName(s.path)); err != nil {
			return fmt.Errorf("pre-graph migration backup failed: %w", err)
		}
	}
	tx, err := s.writer.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	var schema int
	if err = tx.QueryRowContext(ctx, "PRAGMA user_version").Scan(&schema); err != nil {
		return err
	}
	if schema > 1 {
		return fmt.Errorf("database schema is newer than this server")
	}
	if schema == 0 {
		if _, err = tx.ExecContext(ctx, sqliteSchema); err != nil {
			return err
		}
	}
	if err = tx.QueryRowContext(ctx, "SELECT count(*) FROM sqlite_master WHERE type='table' AND name='graph_migrations'").Scan(&graphReady); err != nil {
		return err
	}
	if graphReady == 0 {
		if _, err = tx.ExecContext(ctx, sqliteGraphSchema); err != nil {
			return err
		}
	} else {
		var graphVersion int
		if err = tx.QueryRowContext(ctx, "SELECT max(version) FROM graph_migrations").Scan(&graphVersion); err != nil {
			return err
		}
		if graphVersion < 1 || graphVersion > GraphStorageSchemaVersion {
			return fmt.Errorf("unsupported graph schema version")
		}
	}
	var graphVersion int
	if err = tx.QueryRowContext(ctx, "SELECT max(version) FROM graph_migrations").Scan(&graphVersion); err != nil {
		return err
	}
	if graphVersion == 1 {
		if err = migrateGraphAdmin(ctx, tx); err != nil {
			return err
		}
	}
	if graphVersion < 3 {
		if err = migrateGraphServices(ctx, tx); err != nil {
			return err
		}
	}
	if graphVersion < 4 {
		if err = migrateRemoveArchive(ctx, tx); err != nil {
			return err
		}
	}
	if graphVersion < 5 {
		if err = migratePersonNames(ctx, tx); err != nil {
			return err
		}
	}
	if graphVersion < 6 {
		if err = migrateGivenNames(ctx, tx); err != nil {
			return err
		}
	}
	if graphVersion < 7 {
		// Definitions and values live in the existing JSON payloads. No private
		// facts are rewritten, and old assertions retain absent properties.
		if _, err = tx.ExecContext(ctx, "INSERT INTO graph_migrations VALUES(7,strftime('%Y-%m-%dT%H:%M:%fZ','now'))"); err != nil {
			return err
		}
	}
	if graphVersion < 8 {
		// Tags use the existing payloads; only the compatibility version changes.
		if _, err = tx.ExecContext(ctx, "INSERT INTO graph_migrations VALUES(8,strftime('%Y-%m-%dT%H:%M:%fZ','now'))"); err != nil {
			return err
		}
	}
	if graphVersion < 9 {
		if err = migrateFactLifecycle(ctx, tx); err != nil {
			return err
		}
	}
	if graphVersion < 10 {
		if err = migrateGraphShares(ctx, tx); err != nil {
			return err
		}
	}
	if _, err = tx.ExecContext(ctx, "CREATE INDEX IF NOT EXISTS memory_metadata ON memories(owner,id,created_at,time_start,time_end,kind)"); err != nil {
		return err
	}
	return tx.Commit()
}

func sqliteTransaction[T any](s *SQLite, ctx context.Context, write bool, fn func(context.Context, *sql.Tx) (T, error)) (T, error) {
	defer trackStorage(ctx, write)()
	var zero T
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	db := s.reader
	if write {
		db = s.writer
	}
	tx, err := db.BeginTx(ctx, &sql.TxOptions{ReadOnly: !write})
	if err != nil {
		return zero, err
	}
	defer tx.Rollback()
	result, err := fn(ctx, tx)
	if err != nil {
		return zero, err
	}
	if err = tx.Commit(); err != nil {
		return zero, err
	}
	return result, nil
}
func sqliteReceipt(ctx context.Context, tx *sql.Tx, owner, key, hash string) (string, error) {
	var h, receipt string
	var purged bool
	err := tx.QueryRowContext(ctx, "SELECT hash,receipt,purged FROM operations WHERE owner=? AND key=?", owner, key).Scan(&h, &receipt, &purged)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if purged {
		return "", Fail("MEMORY_PURGED", "This operation refers to permanently deleted memory; it cannot be replayed.")
	}
	if h != hash {
		return "", KeyConflict()
	}
	return receipt, nil
}
func sqliteSaveReceipt(ctx context.Context, tx *sql.Tx, owner, key, hash, target string, v any) error {
	_, err := tx.ExecContext(ctx, "INSERT INTO operations(owner,key,hash,receipt,target_id) VALUES(?,?,?,?,?)", owner, key, hash, JSON(v), target)
	return err
}
func sqliteEntities(ctx context.Context, tx *sql.Tx, owner string, input, prepared []Entity, source Source) error {
	for i, e := range prepared {
		if _, err := activeGraphType(ctx, tx, owner, "entity", e.Kind); err != nil {
			return err
		}
		if input[i].ID != "" {
			current, err := activeEntity(ctx, tx, owner, e.ID)
			name, kind := current.Name, current.Kind
			if errors.Is(err, sql.ErrNoRows) {
				return Missing()
			}
			if err != nil {
				return err
			}
			if name != e.Name || kind != e.Kind {
				return Fail("ENTITY_CONFLICT", "The supplied entity name/kind differs from its verified ID.")
			}
		} else {
			e.GivenNames, e.FamilyName = input[i].GivenNames, input[i].FamilyName
			if err := normalizeEntityNames(&e, true); err != nil {
				return err
			}
			if err := insertEntity(ctx, tx, owner, e, &source, false); err != nil {
				return err
			}
		}
	}
	return nil
}
func sqliteLinks(ctx context.Context, tx *sql.Tx, owner string, r Record) error {
	if _, err := tx.ExecContext(ctx, "DELETE FROM memory_entities WHERE owner=? AND memory_id=?", owner, r.ID); err != nil {
		return err
	}
	for _, e := range r.Entities {
		if _, err := tx.ExecContext(ctx, "INSERT INTO memory_entities(owner,memory_id,entity_id,role) VALUES(?,?,?,?)", owner, r.ID, e.ID, e.Role); err != nil {
			return err
		}
	}
	return nil
}
func sqliteKeys(r Record) string {
	keys := make([]string, 0, len(r.Entities))
	for _, e := range r.Entities {
		keys = append(keys, strings.ReplaceAll(e.ID, "-", ""))
	}
	return strings.Join(keys, " ")
}
func sqliteRecord(ctx context.Context, tx *sql.Tx, owner, id string) (Record, error) {
	var payload string
	err := tx.QueryRowContext(ctx, "SELECT payload FROM memories WHERE owner=? AND id=?", owner, id).Scan(&payload)
	if errors.Is(err, sql.ErrNoRows) {
		return Record{}, Missing()
	}
	if err != nil {
		return Record{}, err
	}
	r, err := DecodeRecord(payload)
	if err == nil {
		trackRead(ctx, "memory", id, r)
	}
	return r, err
}
func sqliteCleanEntities(ctx context.Context, tx *sql.Tx, owner string, entities []Entity) error {
	for _, e := range entities {
		if _, err := tx.ExecContext(ctx, "DELETE FROM entities WHERE owner=? AND id=? AND NOT EXISTS(SELECT 1 FROM memory_entities WHERE owner=? AND entity_id=?)", owner, e.ID, owner, e.ID); err != nil {
			return err
		}
	}
	return nil
}

func (s *SQLite) Remember(ctx context.Context, owner, kind string, w Write) (Record, error) {
	r, err := prepare(kind, w, time.Now(), validGraphName)
	if err != nil {
		return Record{}, err
	}
	hash := Hash(struct {
		Kind  string
		Write Write
	}{kind, w})
	return sqliteTransaction(s, ctx, true, func(ctx context.Context, tx *sql.Tx) (Record, error) {
		cached, err := sqliteReceipt(ctx, tx, owner, w.RequestKey, hash)
		if err != nil {
			return Record{}, err
		}
		if cached != "" {
			return DecodeRecord(cached)
		}
		if err = sqliteEntities(ctx, tx, owner, w.Entities, r.Entities, w.Source); err != nil {
			return Record{}, err
		}
		if err = insertMemory(ctx, tx, owner, r); err != nil {
			return Record{}, err
		}
		if err = sqliteSaveReceipt(ctx, tx, owner, w.RequestKey, hash, r.ID, r); err != nil {
			return Record{}, err
		}
		return r, nil
	})
}

func (s *SQLite) Revise(ctx context.Context, owner string, a Revision) (Record, error) {
	if err := ValidateRevision(a); err != nil {
		return Record{}, err
	}
	hash := Hash(a)
	return sqliteTransaction(s, ctx, true, func(ctx context.Context, tx *sql.Tx) (Record, error) {
		cached, err := sqliteReceipt(ctx, tx, owner, a.RequestKey, hash)
		if err != nil {
			return Record{}, err
		}
		if cached != "" {
			return DecodeRecord(cached)
		}
		old, err := sqliteRecord(ctx, tx, owner, a.ID)
		if err != nil {
			return Record{}, err
		}
		if old.Version != a.ExpectedVersion {
			return Record{}, Conflict()
		}
		w := Write{RequestKey: a.RequestKey, Text: old.Text, OccurredAt: old.OccurredAt, ValidFrom: old.ValidFrom, ValidTo: old.ValidTo, Entities: old.Entities, Tags: old.Tags, Source: a.Source}
		if a.Text != "" {
			w.Text = a.Text
		}
		if a.OccurredAt != nil {
			w.OccurredAt = *a.OccurredAt
		}
		if a.ValidFrom != nil {
			w.ValidFrom = *a.ValidFrom
		}
		if a.ValidTo != nil {
			w.ValidTo = *a.ValidTo
		}
		if a.Entities != nil {
			w.Entities = *a.Entities
		}
		if a.Tags != nil {
			w.Tags = *a.Tags
		}
		r, err := prepare(old.Kind, w, time.Now(), validGraphName)
		if err != nil {
			return Record{}, err
		}
		r.ID = old.ID
		// Keep the factual evidence; writeMemory records this correction in
		// change_source, including any newly supplied factual details.
		r.Source = old.Source
		r.CreatedAt = old.CreatedAt
		if a.Entities != nil {
			if err = sqliteEntities(ctx, tx, owner, *a.Entities, r.Entities, a.Source); err != nil {
				return Record{}, err
			}
		}
		if err = validateMemoryEntities(ctx, tx, owner, r); err != nil {
			return Record{}, err
		}
		r.Version = old.Version
		batch := adminBatch{ctx: ctx, tx: tx, owner: owner, source: a.Source, key: a.RequestKey, seen: map[string]bool{}}
		if err = batch.writeMemory(old, r, true); err != nil {
			return Record{}, err
		}
		r, err = sqliteRecord(ctx, tx, owner, r.ID)
		if err != nil {
			return Record{}, err
		}
		if a.Entities != nil {
			if err = sqliteCleanEntities(ctx, tx, owner, old.Entities); err != nil {
				return Record{}, err
			}
		}
		if err = sqliteSaveReceipt(ctx, tx, owner, a.RequestKey, hash, r.ID, r); err != nil {
			return Record{}, err
		}
		return r, nil
	})
}

func sqliteCursor(raw, filter string) (cursor, error) {
	after := cursor{}
	if raw == "" {
		return after, nil
	}
	b, err := base64.RawURLEncoding.DecodeString(raw)
	if err != nil || json.Unmarshal(b, &after) != nil || after.Filter != filter || !ValidID(after.ID) {
		return cursor{}, Fail("INVALID_CURSOR", "Cursor does not match this query/account.")
	}
	return after, nil
}
func sqliteFTS(text, owner, entity string, prefix bool) string {
	terms := strings.Fields(text)
	for i, w := range terms {
		terms[i] = `"` + strings.ReplaceAll(w, `"`, `""`) + `"`
		if prefix {
			// FTS5 requires the prefix operator outside the quoted literal.
			terms[i] += "*"
		}
	}
	q := "text : (" + strings.Join(terms, " AND ") + ") AND owner_key : \"" + Hash(owner) + "\""
	if entity != "" {
		q += " AND entity_keys : \"" + strings.ReplaceAll(entity, "-", "") + "\""
	}
	return q
}

func sqliteSearchBudget(ctx context.Context, tx *sql.Tx, owner string, q Query, timeline bool, budget int) (Page, error) {
	q, err := ValidateQuery(q)
	if err != nil {
		return Page{}, err
	}
	raw := q.Cursor
	q.Cursor = ""
	filter := Hash(struct {
		Owner    string
		Query    Query
		Timeline bool
	}{owner, q, timeline})
	after, err := sqliteCursor(raw, filter)
	if err != nil {
		return Page{}, err
	}
	sort := "m.created_at"
	if timeline {
		sort = "m.time_start"
	}
	// Select only small metadata while filtering and sorting. Fetch JSON for the
	// bounded page afterwards, including for entities with thousands of memories.
	query := "SELECT m.rowid," + sort + " AS ordering,m.id FROM memories m"
	if strings.TrimSpace(q.Text) == "" && q.EntityID != "" {
		// Start with the entity's indexed links even when statistics are absent
		// or stale. Scanning the owner's entire metadata index is much slower.
		query = "SELECT m.rowid," + sort + " AS ordering,m.id FROM memory_entities me CROSS JOIN memories m INDEXED BY memory_metadata"
	}
	args := []any{}
	conditions := []string{"m.owner=?"}
	args = append(args, owner)
	if strings.TrimSpace(q.Text) != "" {
		query += " JOIN memory_fts ON memory_fts.rowid=m.rowid"
		conditions = append(conditions, "memory_fts MATCH ?")
		args = append(args, sqliteFTS(q.Text, owner, q.EntityID, false))
	} else if q.EntityID != "" {
		conditions = append(conditions, "me.owner=? AND me.memory_id=m.id AND me.entity_id=?")
		args = append(args, owner, q.EntityID)
	}
	if q.Kind != "" {
		conditions = append(conditions, "m.kind=?")
		args = append(args, q.Kind)
	}
	if q.From != "" {
		conditions = append(conditions, "(m.time_end='' OR m.time_end>?)")
		args = append(args, q.From)
	}
	if q.To != "" {
		conditions = append(conditions, "(m.time_start='' OR m.time_start<?)")
		args = append(args, q.To)
	}
	if timeline {
		conditions = append(conditions, "m.time_start<>'' AND m.kind='event'")
	}
	if after.Sort != "" {
		conditions = append(conditions, "("+sort+",m.id)>(?,?)")
		args = append(args, after.Sort, after.ID)
	}
	query += " WHERE " + strings.Join(conditions, " AND ") + " ORDER BY " + sort + ",m.id LIMIT ?"
	args = append(args, q.Limit+1)
	query = "WITH matching AS MATERIALIZED (" + query + ") SELECT m.payload,p.ordering,p.id FROM matching p JOIN memories m ON m.rowid=p.rowid ORDER BY p.ordering,p.id"
	rows, err := tx.QueryContext(ctx, query, args...)
	if err != nil {
		return Page{}, err
	}
	defer rows.Close()
	page := Page{Items: []Record{}}
	used := 0
	lastSort, lastID := "", ""
	for rows.Next() {
		var payload, order, id string
		if err = rows.Scan(&payload, &order, &id); err != nil {
			return Page{}, err
		}
		if len(page.Items) >= q.Limit || (len(page.Items) > 0 && used+len(payload) > budget) {
			page.NextCursor = makeCursor(filter, lastSort, lastID)
			break
		}
		r, err := DecodeRecord(payload)
		if err != nil {
			return Page{}, err
		}
		page.Items = append(page.Items, r)
		used += len(payload)
		lastSort, lastID = order, id
	}
	return page, rows.Err()
}
func sqliteEntity(ctx context.Context, tx *sql.Tx, owner, id string) (Entity, error) {
	return sqliteEntityNames(ctx, tx, owner, id, "given_names")
}

// namesColumn is a server-owned SQL expression, never external input.
func sqliteEntityNames(ctx context.Context, tx *sql.Tx, owner, id, namesColumn string) (Entity, error) {
	e := Entity{ID: id, Role: "subject"}
	var aliases, source string
	err := tx.QueryRowContext(ctx, "SELECT name,"+namesColumn+",family_name,kind,version,CASE WHEN merged_into='' THEN 'active' ELSE 'merged' END,aliases,merged_into,source FROM entities WHERE owner=? AND id=?", owner, id).Scan(&e.Name, &e.GivenNames, &e.FamilyName, &e.Kind, &e.Version, &e.Status, &aliases, &e.MergedInto, &source)
	if errors.Is(err, sql.ErrNoRows) {
		return Entity{}, Missing()
	}
	if err == nil {
		err = json.Unmarshal([]byte(aliases), &e.Aliases)
		if err == nil {
			err = json.Unmarshal([]byte(source), &e.Source)
		}
	}
	if err == nil {
		trackRead(ctx, "entity", id, e)
	}
	return e, err
}
func sqlitePrefixEnd(prefix string) (string, bool) {
	runes := []rune(prefix)
	for i := len(runes) - 1; i >= 0; i-- {
		if runes[i] < '\U0010ffff' {
			runes[i]++
			if runes[i] >= 0xd800 && runes[i] <= 0xdfff {
				runes[i] = '\ue000'
			}
			return string(runes[:i+1]), true
		}
	}
	return "", false
}
func (s *SQLite) Entities(ctx context.Context, owner string, q EntityQuery) (EntityPage, error) {
	page, err := s.entities(ctx, owner, q, "name", false)
	return page.EntityPage, err
}

func (s *SQLite) entities(ctx context.Context, owner string, q EntityQuery, order string, web bool) (EntitySearchPage, error) {
	if order == "" {
		order = "name"
	}
	if !oneOf(order, "name", "created-desc", "created-asc", "activity-desc", "relevance") {
		return EntitySearchPage{}, Fail("INVALID_QUERY", "Invalid identity ordering.")
	}
	byActivity := order == "activity-desc"
	byDate := byActivity || oneOf(order, "created-desc", "created-asc")
	if q.Limit == 0 {
		q.Limit = 20
	}
	q.Name = strings.ToLower(strings.TrimSpace(q.Name))
	words := web && q.Name != ""
	ranked := words && order == "relevance"
	if q.Limit < 1 || q.Limit > 50 || len(q.Name) > 160 || len(q.Cursor) > 2048 || (q.Kind != "" && !validGraphName(q.Kind)) {
		return EntitySearchPage{}, Fail("INVALID_QUERY", "Invalid entity filters.")
	}
	raw := q.Cursor
	q.Cursor = ""
	filter := Hash(struct {
		Owner string
		Query EntityQuery
	}{owner, q})
	if byDate || words {
		cursorOrder := order
		if words {
			cursorOrder += ":words"
		}
		filter = Hash(struct {
			Owner string
			Query EntityQuery
			Order string
		}{owner, q, cursorOrder})
	}
	after, err := sqliteCursor(raw, filter)
	if err != nil {
		return EntitySearchPage{}, err
	}
	return sqliteTransaction(s, ctx, false, func(ctx context.Context, tx *sql.Tx) (EntitySearchPage, error) {
		if q.Kind != "" {
			if _, err := sqliteGraphType(ctx, tx, owner, "entity", q.Kind); err != nil {
				return EntitySearchPage{}, err
			}
		}
		const rank = "memory_entity_rank(name,aliases,given_names,family_name,?)"
		columns := "id,name,given_names,family_name,kind,name_normalized,version,CASE WHEN merged_into='' THEN 'active' ELSE 'merged' END,aliases,merged_into,source,"
		query := "SELECT " + columns + "'',0 FROM entities WHERE owner=?"
		args := []any{owner}
		if ranked {
			// Evaluate the score once per candidate, before keyset pagination.
			query = "WITH matches AS MATERIALIZED (SELECT id AS entity_id," + rank + " AS match_rank FROM entities WHERE owner=?"
			args = []any{q.Name, owner}
			if q.Kind != "" {
				query += " AND kind=?"
				args = append(args, q.Kind)
			}
			query += ") SELECT " + columns + "'',match_rank FROM matches JOIN entities ON id=entity_id WHERE match_rank>0 AND entities.owner=?"
			args = append(args, owner)
		} else if byDate {
			// Group the owner's audit once, then sort the whole matching set
			// before LIMIT. No import/correction date substitutes for creation.
			dates := `
 SELECT target_id,MIN(strftime('%Y-%m-%dT%H:%M:%fZ',created_at)) AS created_at
 FROM graph_audit WHERE owner=? AND action='create_entity' AND version=1 GROUP BY target_id
`
			args = []any{owner, owner, owner}
			if byActivity {
				// Activity is the latest change to the identity or to one of its
				// attributes. Relations are left out: they would raise both ends.
				dates = `
 SELECT target_id,MAX(created_at) AS created_at FROM (
  SELECT target_id,strftime('%Y-%m-%dT%H:%M:%fZ',created_at) AS created_at
  FROM graph_audit WHERE owner=? AND action IN ('create_entity','update_entity')
  UNION ALL
  SELECT a.subject_id,strftime('%Y-%m-%dT%H:%M:%fZ',g.created_at)
  FROM graph_audit g JOIN graph_assertions a ON a.owner=g.owner AND a.id=g.target_id
  WHERE g.owner=? AND g.action IN ('create_assertion','admin_assertion') AND a.kind='attribute'
 ) GROUP BY target_id
`
				args = append(args, owner)
			}
			query = `WITH creations AS (` + dates + `), dated AS (
 SELECT e.*,COALESCE(c.created_at,'') AS creation_order,
 CASE WHEN c.created_at IS NULL THEN 1 ELSE 0 END AS date_unknown
 FROM entities e LEFT JOIN creations c ON c.target_id=e.id WHERE e.owner=?
) SELECT ` + columns + "creation_order,0 FROM dated AS entities WHERE owner=?"
			if byActivity {
				query += " AND merged_into=''"
			}
		}
		if words && !ranked {
			// These orders ignore relevance, so approximate matches only appear
			// when nothing matches directly, instead of mixing with better ones.
			query += " AND " + rank + ">0 AND (" + rank + "<? OR NOT EXISTS(SELECT 1 FROM entities direct WHERE direct.owner=? AND (?='' OR direct.kind=?) AND memory_entity_rank(direct.name,direct.aliases,direct.given_names,direct.family_name,?) BETWEEN 1 AND ?))"
			args = append(args, q.Name, q.Name, entityApproximateRank, owner, q.Kind, q.Kind, q.Name, entityApproximateRank-1)
		} else if q.Name != "" && !words {
			// The legacy prefix range uses the lookup index and treats % and _ literally.
			end, bounded := sqlitePrefixEnd(q.Name)
			query += " AND ((name_normalized>=?"
			args = append(args, q.Name)
			if bounded {
				query += " AND name_normalized<?"
				args = append(args, end)
			}
			query += ") OR EXISTS(SELECT 1 FROM entity_aliases a WHERE a.owner=entities.owner AND a.entity_id=entities.id AND a.name_normalized>=?"
			args = append(args, q.Name)
			if bounded {
				query += " AND a.name_normalized<?"
				args = append(args, end)
			}
			query += "))"
		}
		if q.Kind != "" && !ranked {
			query += " AND kind=?"
			args = append(args, q.Kind)
		}
		if ranked {
			if after.Sort != "" {
				var key []string
				if json.Unmarshal([]byte(after.Sort), &key) != nil || len(key) != 2 || !oneOf(key[0], "1", "2", "3", "4", "5", "6") {
					return EntitySearchPage{}, Fail("INVALID_CURSOR", "Invalid relevance cursor.")
				}
				score, _ := strconv.Atoi(key[0])
				query += " AND (match_rank>? OR (match_rank=? AND (name_normalized,id)>(?,?)))"
				args = append(args, score, score, key[1], after.ID)
			}
			query += " ORDER BY match_rank,name_normalized,id LIMIT ?"
		} else if byDate {
			direction, comparison := "ASC", ">"
			if order != "created-asc" {
				direction, comparison = "DESC", "<"
			}
			if after.Sort != "" {
				var key []string
				if json.Unmarshal([]byte(after.Sort), &key) != nil || len(key) != 3 || !oneOf(key[0], "0", "1") {
					return EntitySearchPage{}, Fail("INVALID_CURSOR", "Invalid identity ordering cursor.")
				}
				unknown := 0
				if key[0] == "1" {
					unknown = 1
				}
				query += " AND (date_unknown>? OR (date_unknown=? AND creation_order" + comparison + "?) OR (date_unknown=? AND creation_order=? AND (name_normalized,id)>(?,?)))"
				args = append(args, unknown, unknown, key[1], unknown, key[1], key[2], after.ID)
			}
			query += " ORDER BY date_unknown,creation_order " + direction + ",name_normalized,id LIMIT ?"
		} else {
			if after.Sort != "" {
				query += " AND (name_normalized,id)>(?,?)"
				args = append(args, after.Sort, after.ID)
			}
			query += " ORDER BY name_normalized,id LIMIT ?"
		}
		args = append(args, q.Limit+1)
		rows, err := tx.QueryContext(ctx, query, args...)
		if err != nil {
			return EntitySearchPage{}, err
		}
		defer rows.Close()
		page := EntitySearchPage{EntityPage: EntityPage{Items: []Entity{}}}
		if byDate && !byActivity {
			page.CreationDates = map[string]string{}
		}
		lastSort, lastID := "", ""
		used := 0
		for rows.Next() {
			var nameOrder, createdAt string
			var score int
			e := Entity{Role: "subject"}
			var aliases, source string
			if err = rows.Scan(&e.ID, &e.Name, &e.GivenNames, &e.FamilyName, &e.Kind, &nameOrder, &e.Version, &e.Status, &aliases, &e.MergedInto, &source, &createdAt, &score); err != nil {
				return EntitySearchPage{}, err
			}
			if err = json.Unmarshal([]byte(aliases), &e.Aliases); err != nil {
				return EntitySearchPage{}, err
			}
			if err = json.Unmarshal([]byte(source), &e.Source); err != nil {
				return EntitySearchPage{}, err
			}
			size := len(JSON(e))
			if byDate {
				size += len(e.ID) + len(createdAt) + 8
			}
			if len(page.Items) == q.Limit || (len(page.Items) > 0 && used+size > 48000) {
				page.NextCursor = makeCursor(filter, lastSort, lastID)
				break
			}
			page.Items = append(page.Items, e)
			used += size
			lastSort, lastID = nameOrder, e.ID
			if ranked {
				lastSort = JSON([]string{strconv.Itoa(score), nameOrder})
			} else if byDate {
				unknown := "0"
				if createdAt == "" {
					unknown = "1"
				} else if !byActivity {
					page.CreationDates[e.ID] = createdAt
				}
				lastSort = JSON([]string{unknown, createdAt, nameOrder})
			}
		}
		return page, rows.Err()
	})
}

// Backup writes a consistent snapshot without copying an active database/WAL pair.
func (s *SQLite) Backup(ctx context.Context, destination string) error {
	var version int
	if err := s.writer.QueryRowContext(ctx, "PRAGMA user_version").Scan(&version); err != nil {
		return err
	}
	if version != 1 {
		return fmt.Errorf("database schema is not ready")
	}
	absolute, err := filepath.Abs(destination)
	if err != nil {
		return err
	}
	if absolute == s.path {
		return fmt.Errorf("backup destination must differ from the database")
	}
	f, err := os.OpenFile(absolute, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	_, err = s.writer.ExecContext(ctx, "VACUUM INTO ?", absolute)
	if err != nil {
		os.Remove(absolute)
		return err
	}
	return nil
}
