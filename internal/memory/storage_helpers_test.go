package memory

import (
	"context"
	"database/sql"
)

// Test-only accessors. The legacy MCP catalogue that exposed these operations
// is gone; tests of live behaviour still use them to seed or inspect storage.
// Reads wrap the production query engines; writes go through domain-v1.

func (s *SQLite) Search(ctx context.Context, owner string, q Query, timeline bool) (Page, error) {
	return sqliteTransaction(s, ctx, false, func(ctx context.Context, tx *sql.Tx) (Page, error) {
		return sqliteSearchBudget(ctx, tx, owner, q, timeline, 48000)
	})
}

func (s *SQLite) SearchGraph(ctx context.Context, owner string, q GraphQuery) (GraphPage, error) {
	return sqliteTransaction(s, ctx, false, func(ctx context.Context, tx *sql.Tx) (GraphPage, error) {
		return sqliteSearchGraph(ctx, tx, owner, q)
	})
}

// Detail is a memory with its retained prior revisions.
type Detail struct {
	Memory  Record   `json:"memory"`
	History []Record `json:"history"`
}

// Get returns a memory with at most its two previous revisions.
func (s *SQLite) Get(ctx context.Context, owner, id string) (Detail, error) {
	if !ValidID(id) {
		return Detail{}, Missing()
	}
	return sqliteTransaction(s, ctx, false, func(ctx context.Context, tx *sql.Tx) (Detail, error) {
		r, err := sqliteRecord(ctx, tx, owner, id)
		if err != nil {
			return Detail{}, err
		}
		d := Detail{Memory: r, History: []Record{}}
		rows, err := tx.QueryContext(ctx, "SELECT payload FROM revisions WHERE owner=? AND memory_id=? AND version<? ORDER BY version DESC LIMIT 2", owner, id, r.Version)
		if err != nil {
			return Detail{}, err
		}
		defer rows.Close()
		for rows.Next() {
			var payload string
			if err = rows.Scan(&payload); err != nil {
				return Detail{}, err
			}
			r, err := DecodeRecord(payload)
			if err != nil {
				return Detail{}, err
			}
			d.History = append(d.History, r)
		}
		return d, rows.Err()
	})
}

// Entity returns an identity with one page of its linked memories.
func (s *SQLite) Entity(ctx context.Context, owner, id string, limit int, cur string) (EntityDetail, error) {
	if !ValidID(id) {
		return EntityDetail{}, Missing()
	}
	return sqliteTransaction(s, ctx, false, func(ctx context.Context, tx *sql.Tx) (EntityDetail, error) {
		entity, err := sqliteEntity(ctx, tx, owner, id)
		if err != nil {
			return EntityDetail{}, err
		}
		page, err := sqliteSearchBudget(ctx, tx, owner, Query{EntityID: id, Limit: limit, Cursor: cur}, false, 48000)
		return EntityDetail{Entity: entity, Memories: page}, err
	})
}

// ReviseAssertion replaces an assertion, properties included.
func (s *SQLite) ReviseAssertion(ctx context.Context, owner string, w AssertionRevision) (Assertion, error) {
	return s.reviseAssertion(ctx, owner, w, false, nil)
}

// Delete permanently purges one memory through domain-v1.
func (s *SQLite) Delete(ctx context.Context, owner string, d Delete) (Deleted, error) {
	return s.domainPurge(ctx, owner, "memory", d)
}

// DeleteAssertion permanently purges one assertion through domain-v1.
func (s *SQLite) DeleteAssertion(ctx context.Context, owner string, d Delete) (Deleted, error) {
	return s.domainPurge(ctx, owner, "assertion", d)
}

func (s *SQLite) domainPurge(ctx context.Context, owner, category string, d Delete) (Deleted, error) {
	r, err := s.DomainDelete(ctx, owner, DomainDelete{RequestKey: d.RequestKey, Objects: []DomainDeleteTarget{{Category: category, ID: d.ID, ExpectedVersion: d.ExpectedVersion}}})
	if err != nil {
		return Deleted{}, err
	}
	return Deleted{ID: d.ID, Deleted: r.Deleted}, nil
}

// EntityCreate is the input of the test-only CreateEntity accessor.
type EntityCreate struct {
	GivenNames GivenNames
	FamilyName string
	RequestKey string
	Name       string
	Kind       string
	Aliases    []string
	Source     Source
}

// CreateEntity records one identity through domain-v1 and returns it. Persons
// may share a name, as the removed legacy command allowed.
func (s *SQLite) CreateEntity(ctx context.Context, owner string, w EntityCreate) (Entity, error) {
	create := DomainNewEntity{GivenNames: w.GivenNames, FamilyName: w.FamilyName, Name: w.Name, Kind: w.Kind, Aliases: w.Aliases, AllowHomonym: w.Kind == "person"}
	r, err := s.DomainRecord(ctx, owner, DomainRecord{RequestKey: w.RequestKey, Entities: []DomainBinding{{Ref: "entity", Create: &create}}, Source: w.Source})
	if err != nil {
		return Entity{}, err
	}
	return sqliteTransaction(s, ctx, false, func(ctx context.Context, tx *sql.Tx) (Entity, error) {
		return sqliteEntity(ctx, tx, owner, r.Objects[0].ID)
	})
}

// DefineGraphType records one type definition through domain-v1 and returns it.
func (s *SQLite) DefineGraphType(ctx context.Context, owner string, a TypeWrite) (GraphType, error) {
	if err := validateType(a); err != nil {
		return GraphType{}, err
	}
	d := a.Definition
	if _, err := s.DomainRecord(ctx, owner, DomainRecord{RequestKey: a.RequestKey, Definitions: []GraphType{d}, Source: a.Source}); err != nil {
		return GraphType{}, err
	}
	return sqliteTransaction(s, ctx, false, func(ctx context.Context, tx *sql.Tx) (GraphType, error) {
		return sqliteGraphType(ctx, tx, owner, d.Category, d.Name)
	})
}
