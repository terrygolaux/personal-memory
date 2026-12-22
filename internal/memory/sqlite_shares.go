package memory

import (
	"context"
	"database/sql"
	"encoding/json"
)

func migrateGraphShares(ctx context.Context, tx *sql.Tx) error {
	_, err := tx.ExecContext(ctx, `
CREATE TABLE graph_shares (
 owner TEXT NOT NULL, id TEXT NOT NULL, token_hash BLOB NOT NULL,
 kind TEXT NOT NULL, label TEXT NOT NULL, settings TEXT NOT NULL CHECK(json_valid(settings)),
 created_at TEXT NOT NULL DEFAULT (strftime('%Y-%m-%dT%H:%M:%fZ','now')),
 PRIMARY KEY(owner,id), UNIQUE(owner,token_hash)
) WITHOUT ROWID;
INSERT INTO graph_migrations VALUES(10,strftime('%Y-%m-%dT%H:%M:%fZ','now'));
`)
	return err
}

type GraphShare struct {
	ID        string          `json:"id"`
	Kind      string          `json:"kind"`
	Label     string          `json:"label"`
	CreatedAt string          `json:"created_at"`
	Settings  json.RawMessage `json:"-"`
	// TokenHash is read by GraphShares only. URL is never stored: the server
	// fills it when it can derive the link again.
	TokenHash []byte `json:"-"`
	URL       string `json:"url,omitempty"`
}

type GraphShareStore interface {
	CreateGraphShare(context.Context, string, GraphShare, [32]byte) error
	GraphShares(context.Context, string) ([]GraphShare, error)
	GraphShareByID(context.Context, string, string) (GraphShare, error)
	GraphShareByToken(context.Context, string, [32]byte) (GraphShare, error)
	RevokeGraphShare(context.Context, string, string) error
}

func (s *SQLite) CreateGraphShare(ctx context.Context, owner string, share GraphShare, hash [32]byte) error {
	_, err := s.writer.ExecContext(ctx, `INSERT INTO graph_shares(owner,id,token_hash,kind,label,settings) VALUES(?,?,?,?,?,?)`, owner, share.ID, hash[:], share.Kind, share.Label, string(share.Settings))
	return err
}

func (s *SQLite) GraphShares(ctx context.Context, owner string) ([]GraphShare, error) {
	rows, err := s.reader.QueryContext(ctx, `SELECT id,kind,label,created_at,token_hash FROM graph_shares WHERE owner=? ORDER BY created_at DESC,id`, owner)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	shares := []GraphShare{}
	for rows.Next() {
		var share GraphShare
		if err := rows.Scan(&share.ID, &share.Kind, &share.Label, &share.CreatedAt, &share.TokenHash); err != nil {
			return nil, err
		}
		shares = append(shares, share)
	}
	return shares, rows.Err()
}

func (s *SQLite) GraphShareByID(ctx context.Context, owner, id string) (GraphShare, error) {
	return s.graphShare(ctx, `SELECT id,kind,label,created_at,settings FROM graph_shares WHERE owner=? AND id=?`, owner, id)
}

func (s *SQLite) GraphShareByToken(ctx context.Context, owner string, hash [32]byte) (GraphShare, error) {
	return s.graphShare(ctx, `SELECT id,kind,label,created_at,settings FROM graph_shares WHERE owner=? AND token_hash=?`, owner, hash[:])
}

func (s *SQLite) graphShare(ctx context.Context, query, owner string, key any) (GraphShare, error) {
	var share GraphShare
	var settings string
	err := s.reader.QueryRowContext(ctx, query, owner, key).Scan(&share.ID, &share.Kind, &share.Label, &share.CreatedAt, &settings)
	if err == sql.ErrNoRows {
		return GraphShare{}, Fail("NOT_FOUND", "This share is unavailable.")
	}
	share.Settings = json.RawMessage(settings)
	return share, err
}

func (s *SQLite) RevokeGraphShare(ctx context.Context, owner, id string) error {
	_, err := s.writer.ExecContext(ctx, `DELETE FROM graph_shares WHERE owner=? AND id=?`, owner, id)
	return err
}
