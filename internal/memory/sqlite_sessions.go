package memory

import (
	"context"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

const maxTransferEntries = 20000
const maxTransferBytes = 64 * 1024 * 1024

type snapshotCursor struct {
	SessionID string `json:"session_id"`
	After     int    `json:"after"`
}

func (s *SQLite) BeginGraphExport(ctx context.Context, owner string, w ExportStart) (GraphExport, error) {
	return s.beginSnapshot(ctx, owner, w, 20)
}
func (s *SQLite) beginSnapshot(ctx context.Context, owner string, w ExportStart, limit int) (GraphExport, error) {
	if !ValidID(w.RequestKey) {
		return GraphExport{}, Fail("INVALID_INPUT", "Supply a stable request UUID.")
	}
	_, err := sqliteTransaction(s, ctx, true, func(ctx context.Context, tx *sql.Tx) (bool, error) {
		if err := expireServices(ctx, tx, owner); err != nil {
			return false, err
		}
		var exists int
		if err := tx.QueryRowContext(ctx, "SELECT count(*) FROM graph_exports WHERE owner=? AND id=?", owner, w.RequestKey).Scan(&exists); err != nil {
			return false, err
		}
		if exists != 0 {
			return true, nil
		}
		if err := checkSessionLimit(ctx, tx, "graph_exports", owner); err != nil {
			return false, err
		}
		revision, err := graphClock(ctx, tx, owner)
		if err != nil {
			return false, err
		}
		expires := time.Now().Add(time.Hour).UTC().Format(time.RFC3339Nano)
		if _, err = tx.ExecContext(ctx, "INSERT INTO graph_exports(owner,id,expires_at,revision) VALUES(?,?,?,?)", owner, w.RequestKey, expires, revision); err != nil {
			return false, err
		}
		rows, err := tx.QueryContext(ctx, exportSQL, owner, owner, owner, owner, owner, owner, owner, owner, "", maxTransferEntries+1)
		if err != nil {
			return false, err
		}
		defer rows.Close()
		count, size := 0, 0
		for rows.Next() {
			var entry GraphTransferEntry
			var payload, key string
			if err = rows.Scan(&entry.Category, &entry.ID, &entry.Version, &payload, &key); err != nil {
				return false, err
			}
			entry.FormatVersion = 1
			entry.Payload = json.RawMessage(payload)
			raw := JSON(entry)
			count++
			size += len(raw)
			if count > maxTransferEntries || size > maxTransferBytes || len(raw) > 23000 {
				return false, Fail("TRANSFER_TOO_LARGE", "Transfer exceeds the bounded session budget; use a SQLite backup.")
			}
			if _, err = tx.ExecContext(ctx, "INSERT INTO graph_export_entries(owner,session_id,position,payload) VALUES(?,?,?,?)", owner, w.RequestKey, count, raw); err != nil {
				return false, err
			}
		}
		return true, rows.Err()
	})
	if err != nil {
		return GraphExport{}, err
	}
	return s.snapshotPage(ctx, owner, GraphExportQuery{SessionID: w.RequestKey, Limit: limit})
}
func (s *SQLite) snapshotPage(ctx context.Context, owner string, q GraphExportQuery) (GraphExport, error) {
	cursor := snapshotCursor{SessionID: q.SessionID}
	if q.Cursor != "" {
		raw, err := base64.RawURLEncoding.DecodeString(q.Cursor)
		if err != nil || json.Unmarshal(raw, &cursor) != nil || q.SessionID != "" && cursor.SessionID != q.SessionID {
			return GraphExport{}, Fail("INVALID_CURSOR", "Invalid export session cursor.")
		}
	}
	if !ValidID(cursor.SessionID) || cursor.After < 0 {
		return GraphExport{}, Fail("INVALID_CURSOR", "Supply an export session or cursor.")
	}
	return sqliteTransaction(s, ctx, false, func(ctx context.Context, tx *sql.Tx) (GraphExport, error) {
		out := GraphExport{FormatVersion: 1, SessionID: cursor.SessionID, Entries: []GraphTransferEntry{}}
		err := tx.QueryRowContext(ctx, "SELECT revision,expires_at FROM graph_exports WHERE owner=? AND id=? AND expires_at>?", owner, cursor.SessionID, time.Now().UTC().Format(time.RFC3339Nano)).Scan(&out.Revision, &out.ExpiresAt)
		if errors.Is(err, sql.ErrNoRows) {
			if q.Cursor != "" {
				return out, Fail("INVALID_CURSOR", "Export cursor is absent or expired for this owner.")
			}
			return out, Fail("EXPORT_EXPIRED", "Export session is absent or expired; start a new export.")
		}
		if err != nil {
			return out, err
		}
		rows, err := tx.QueryContext(ctx, "SELECT position,payload FROM graph_export_entries WHERE owner=? AND session_id=? AND position>? ORDER BY position LIMIT ?", owner, cursor.SessionID, cursor.After, q.Limit+1)
		if err != nil {
			return out, err
		}
		defer rows.Close()
		used, last := 0, cursor.After
		for rows.Next() {
			var position int
			var raw string
			if err = rows.Scan(&position, &raw); err != nil {
				return out, err
			}
			if len(out.Entries) >= q.Limit || used+len(raw) > 23000 {
				out.NextCursor = base64.RawURLEncoding.EncodeToString([]byte(JSON(snapshotCursor{SessionID: cursor.SessionID, After: last})))
				break
			}
			var v GraphTransferEntry
			if err = json.Unmarshal([]byte(raw), &v); err != nil {
				return out, err
			}
			out.Entries = append(out.Entries, v)
			used += len(raw)
			last = position
		}
		return out, rows.Err()
	})
}

func importSession(ctx context.Context, tx *sql.Tx, owner, id string) (ImportSession, Source, error) {
	out := ImportSession{SessionID: id}
	var raw string
	err := tx.QueryRowContext(ctx, "SELECT status,expires_at,source,(SELECT count(*) FROM graph_import_entries WHERE owner=? AND session_id=?) FROM graph_imports WHERE owner=? AND id=? AND expires_at>?", owner, id, owner, id, time.Now().UTC().Format(time.RFC3339Nano)).Scan(&out.Status, &out.ExpiresAt, &raw, &out.Entries)
	if errors.Is(err, sql.ErrNoRows) {
		return out, Source{}, Fail("IMPORT_EXPIRED", "Import session is absent or expired.")
	}
	var source Source
	if err == nil {
		err = json.Unmarshal([]byte(raw), &source)
	}
	return out, source, err
}
func (s *SQLite) BeginGraphImport(ctx context.Context, owner string, w ImportStart) (ImportSession, error) {
	if !ValidID(w.RequestKey) {
		return ImportSession{}, Fail("INVALID_INPUT", "Supply a stable request UUID.")
	}
	if err := ValidateSource(w.Source); err != nil {
		return ImportSession{}, err
	}
	return sqliteTransaction(s, ctx, true, func(ctx context.Context, tx *sql.Tx) (ImportSession, error) {
		if err := expireServices(ctx, tx, owner); err != nil {
			return ImportSession{}, err
		}
		var id, raw string
		err := tx.QueryRowContext(ctx, "SELECT id,source FROM graph_imports WHERE owner=? AND request_key=?", owner, w.RequestKey).Scan(&id, &raw)
		if err == nil {
			if raw != JSON(w.Source) {
				return ImportSession{}, KeyConflict()
			}
			out, _, err := importSession(ctx, tx, owner, id)
			return out, err
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return ImportSession{}, err
		}
		if err = checkSessionLimit(ctx, tx, "graph_imports", owner); err != nil {
			return ImportSession{}, err
		}
		id = UUID()
		expires := time.Now().Add(time.Hour).UTC().Format(time.RFC3339Nano)
		_, err = tx.ExecContext(ctx, "INSERT INTO graph_imports(owner,id,request_key,expires_at,source) VALUES(?,?,?,?,?)", owner, id, w.RequestKey, expires, JSON(w.Source))
		return ImportSession{SessionID: id, Status: "staging", ExpiresAt: expires}, err
	})
}
func transferSort(v GraphTransferEntry) string {
	rank := "5"
	switch v.Category {
	case "type":
		rank = "1"
		if strings.HasPrefix(v.ID, "entity:") {
			rank = "0"
		}
	case "entity":
		rank = "2"
	case "memory":
		rank = "3"
	case "assertion":
		rank = "4"
	case "tombstone":
		rank = "6"
	}
	return fmt.Sprintf("%s:%s:%s:%020d", rank, v.Category, v.ID, v.Version)
}
func (s *SQLite) StageGraphImport(ctx context.Context, owner string, w ImportChunk) (ImportSession, error) {
	if !ValidID(w.SessionID) || len(w.Entries) < 1 || len(w.Entries) > 50 || len(JSON(w)) > 24000 {
		return ImportSession{}, Fail("INVALID_INPUT", "Supply 1–50 bounded entries and a session UUID.")
	}
	return sqliteTransaction(s, ctx, true, func(ctx context.Context, tx *sql.Tx) (ImportSession, error) {
		out, _, err := importSession(ctx, tx, owner, w.SessionID)
		if err != nil {
			return out, err
		}
		if out.Status != "staging" {
			return out, Fail("IMPORT_CLOSED", "Import has already been published.")
		}
		for _, entry := range w.Entries {
			if entry.FormatVersion != 1 || entry.ID == "" || !oneOf(entry.Category, "type", "entity", "memory", "assertion", "type_history", "entity_history", "memory_history", "assertion_history", "tombstone") || len(JSON(entry)) > 23000 {
				return out, Fail("INVALID_IMPORT", "Unknown or oversized transfer entry.")
			}
			raw := JSON(entry)
			var previous string
			err = tx.QueryRowContext(ctx, "SELECT payload FROM graph_import_entries WHERE owner=? AND session_id=? AND category=? AND id=? AND version=?", owner, w.SessionID, entry.Category, entry.ID, entry.Version).Scan(&previous)
			if err == nil {
				if previous != raw {
					var prior GraphTransferEntry
					if json.Unmarshal([]byte(previous), &prior) != nil || canonicalHash(prior) != canonicalHash(entry) {
						return out, Fail("IMPORT_CONFLICT", "Staged object already has a different payload.")
					}
				}
				continue
			}
			if !errors.Is(err, sql.ErrNoRows) {
				return out, err
			}
			if _, err = tx.ExecContext(ctx, "INSERT INTO graph_import_entries(owner,session_id,category,id,version,payload,sort_key) VALUES(?,?,?,?,?,?,?)", owner, w.SessionID, entry.Category, entry.ID, entry.Version, raw, transferSort(entry)); err != nil {
				return out, err
			}
		}
		var size int
		if err = tx.QueryRowContext(ctx, "SELECT count(*),coalesce(sum(length(CAST(payload AS BLOB))),0) FROM graph_import_entries WHERE owner=? AND session_id=?", owner, w.SessionID).Scan(&out.Entries, &size); err != nil {
			return out, err
		}
		if out.Entries > maxTransferEntries || size > maxTransferBytes {
			return out, Fail("TRANSFER_TOO_LARGE", "Import exceeds the bounded session budget.")
		}
		return out, nil
	})
}
func (s *SQLite) CommitGraphImport(ctx context.Context, owner string, w ImportCommit) (GraphApplied, error) {
	if !ValidID(w.SessionID) || !ValidID(w.RequestKey) {
		return GraphApplied{}, Fail("INVALID_INPUT", "Supply session and request UUIDs.")
	}
	hash := canonicalHash(struct {
		Operation string
		Input     ImportCommit
	}{"commit_graph_import", w})
	return sqliteTransaction(s, ctx, true, func(ctx context.Context, tx *sql.Tx) (GraphApplied, error) {
		cached, err := sqliteReceipt(ctx, tx, owner, w.RequestKey, hash)
		if err != nil {
			return GraphApplied{}, err
		}
		if cached != "" {
			var out GraphApplied
			err = decodeGraphJSON([]byte(cached), &out)
			return out, err
		}
		session, source, err := importSession(ctx, tx, owner, w.SessionID)
		if err != nil {
			return GraphApplied{}, err
		}
		if session.Status != "staging" {
			return GraphApplied{}, Fail("IMPORT_CLOSED", "Import already published; retry its original request key.")
		}
		if session.Entries == 0 {
			return GraphApplied{}, Fail("INVALID_IMPORT", "Stage entries before publishing.")
		}
		a := adminBatch{ctx: ctx, tx: tx, owner: owner, source: source, key: w.RequestKey, seen: map[string]bool{}, before: map[string]*GraphSummary{}, unbounded: true, impact: GraphImpact{Affected: []string{}}}
		processed := 0
		for processed < session.Entries {
			pass := 0
			after := ""
			for {
				rows, err := tx.QueryContext(ctx, "SELECT payload,sort_key FROM graph_import_entries WHERE owner=? AND session_id=? AND processed=0 AND sort_key>? ORDER BY sort_key LIMIT 50", owner, w.SessionID, after)
				if err != nil {
					return GraphApplied{}, err
				}
				chunk := []GraphTransferEntry{}
				keys := []string{}
				for rows.Next() {
					var raw, key string
					if err = rows.Scan(&raw, &key); err != nil {
						rows.Close()
						return GraphApplied{}, err
					}
					var v GraphTransferEntry
					if err = decodeGraphJSON([]byte(raw), &v); err != nil {
						rows.Close()
						return GraphApplied{}, err
					}
					chunk = append(chunk, v)
					keys = append(keys, key)
				}
				err = rows.Err()
				rows.Close()
				if err != nil {
					return GraphApplied{}, err
				}
				if len(chunk) == 0 {
					break
				}
				for i, entry := range chunk {
					after = keys[i]
					if err = a.importObject(&entry); err != nil {
						if Code(err) == "IMPORT_DEPENDENCY" {
							continue
						}
						return GraphApplied{}, err
					}
					if _, err = tx.ExecContext(ctx, "UPDATE graph_import_entries SET processed=1 WHERE owner=? AND session_id=? AND sort_key=?", owner, w.SessionID, after); err != nil {
						return GraphApplied{}, err
					}
					pass++
					processed++
				}
			}
			if pass == 0 {
				return GraphApplied{}, Fail("IMPORT_DEPENDENCY", "Import contains missing or cyclic dependencies; stage their definitions/targets before retrying.")
			}
		}
		// Validate the complete final active graph, without a SQL expression per object.
		a.seen = map[string]bool{}
		if err = a.validateActive(); err != nil {
			return GraphApplied{}, err
		}
		if err = a.validateRows("SELECT payload FROM graph_assertions WHERE owner=?", func(raw string) error {
			v, err := decodeAssertion(raw)
			if err != nil {
				return err
			}
			return validateAssertionEntities(ctx, tx, owner, v)
		}); err != nil {
			return GraphApplied{}, err
		}
		if err = a.validateRows("SELECT payload FROM memories WHERE owner=?", func(raw string) error {
			v, err := DecodeRecord(raw)
			if err != nil {
				return err
			}
			return validateMemoryEntities(ctx, tx, owner, v)
		}); err != nil {
			return GraphApplied{}, err
		}
		revision, err := graphClock(ctx, tx, owner)
		if err != nil {
			return GraphApplied{}, err
		}
		out := GraphApplied{Revision: revision, Impact: a.impact}
		if _, err = tx.ExecContext(ctx, "DELETE FROM graph_import_entries WHERE owner=? AND session_id=?", owner, w.SessionID); err != nil {
			return out, err
		}
		if _, err = tx.ExecContext(ctx, "UPDATE graph_imports SET status='published' WHERE owner=? AND id=?", owner, w.SessionID); err != nil {
			return out, err
		}
		if err = sqliteSaveReceipt(ctx, tx, owner, w.RequestKey, hash, "import:"+w.SessionID, out); err != nil {
			return out, err
		}
		return out, nil
	})
}
func (s *SQLite) CancelGraphTransfer(ctx context.Context, owner string, w TransferCancel) (TransferCancelled, error) {
	if !ValidID(w.SessionID) {
		return TransferCancelled{}, Fail("INVALID_INPUT", "Supply a session UUID.")
	}
	return sqliteTransaction(s, ctx, true, func(ctx context.Context, tx *sql.Tx) (TransferCancelled, error) {
		for _, table := range []string{"graph_exports", "graph_imports"} {
			if _, err := tx.ExecContext(ctx, "DELETE FROM "+table+" WHERE owner=? AND id=?", owner, w.SessionID); err != nil {
				return TransferCancelled{}, err
			}
		}
		return TransferCancelled{Cancelled: true}, nil
	})
}
