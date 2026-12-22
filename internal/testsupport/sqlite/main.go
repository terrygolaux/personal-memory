// Synthetic benchmark data loader. Not linked into the production MCP binary.
// Bulk loading bypasses the API to isolate query performance from import timing.
package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"flag"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"personal-memory/internal/memory"
)

func id(n int) string { return fmt.Sprintf("%08x-0000-4000-8000-000000000000", n) }
func run() error {
	path := flag.String("db", "", "new synthetic SQLite file")
	count := flag.Int("count", 1000, "synthetic memories (1000,10000,100000)")
	flag.Parse()
	if *path == "" || (*count != 1000 && *count != 10000 && *count != 100000) {
		return fmt.Errorf("provide -db and a supported -count")
	}
	if _, err := os.Lstat(*path); !os.IsNotExist(err) {
		return fmt.Errorf("destination must not exist")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Minute)
	defer cancel()
	s, err := memory.OpenSQLite(*path)
	if err != nil {
		return err
	}
	if err = s.Migrate(ctx); err != nil {
		s.Close(ctx)
		return err
	}
	if err = s.Close(ctx); err != nil {
		return err
	}
	absolute, err := filepath.Abs(*path)
	if err != nil {
		return err
	}
	uri := (&url.URL{Scheme: "file", Path: absolute}).String()
	db, err := sql.Open("sqlite3", uri+"?mode=rw&_foreign_keys=on&_journal_mode=WAL&_synchronous=FULL&_secure_delete=on&_cache_size=-4096&_txlock=immediate")
	if err != nil {
		return err
	}
	defer db.Close()
	db.SetMaxOpenConns(1)
	owner := "probe-owner"
	entities := []memory.Entity{}
	for i := 0; i < 3000; i++ {
		entities = append(entities, memory.Entity{ID: id(i + 1), Kind: "person", Name: fmt.Sprintf("Personne fictive %04d", i), Role: "participant"})
	}
	places := []string{"Lyon", "Paris", "Nantes", "Bordeaux"}
	for i := 0; i < 100; i++ {
		entities = append(entities, memory.Entity{ID: id(4001 + i), Kind: "place", Name: fmt.Sprintf("%s secteur %02d", places[i%4], i), Role: "place"})
	}
	for i := 0; i < 20; i++ {
		entities = append(entities, memory.Entity{ID: id(4201 + i), Kind: "project", Name: fmt.Sprintf("Projet fictif %02d", i), Role: "subject"})
	}
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	for _, e := range entities {
		if _, err = tx.ExecContext(ctx, "INSERT INTO entities(owner,id,name,name_normalized,kind) VALUES(?,?,?,?,?)", owner, e.ID, e.Name, strings.ToLower(e.Name), e.Kind); err != nil {
			tx.Rollback()
			return err
		}
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	start := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	started := time.Now()
	for batch := 0; batch < *count; batch += 1000 {
		tx, err = db.BeginTx(ctx, nil)
		if err != nil {
			return err
		}
		insert, err := tx.PrepareContext(ctx, "INSERT INTO memories(owner,id,kind,text,version,created_at,time_start,time_end,payload,entity_keys,owner_key) VALUES(?,?,?,?,?,?,?,?,?,?,?)")
		if err != nil {
			tx.Rollback()
			return err
		}
		link, err := tx.PrepareContext(ctx, "INSERT INTO memory_entities(owner,memory_id,entity_id,role) VALUES(?,?,?,?)")
		if err != nil {
			insert.Close()
			tx.Rollback()
			return err
		}
		for i := batch; i < batch+1000 && i < *count; i++ {
			date := start.AddDate(0, 0, i%2200).Format("2006-01-02")
			text := fmt.Sprintf("Déjeuner au café à %s pour le projet fictif, référence souvenir %06d", places[i%4], i)
			w := memory.Write{RequestKey: memory.UUID(), Text: text, OccurredAt: date, Source: memory.Source{OriginalText: text, Client: "synthetic-benchmark"}, Entities: []memory.Entity{entities[i%3000], entities[3000+i%100], entities[3100+i%20]}}
			r, e := memory.Prepare("event", w, start.Add(time.Duration(i)*time.Second))
			if e != nil {
				err = e
				break
			}
			r.ID = id(1000000 + i)
			keys := []string{}
			for _, entity := range r.Entities {
				keys = append(keys, strings.ReplaceAll(entity.ID, "-", ""))
			}
			if _, err = insert.ExecContext(ctx, owner, r.ID, r.Kind, r.Text, r.Version, r.CreatedAt, r.TimeStart, r.TimeEnd, memory.JSON(r), strings.Join(keys, " "), memory.Hash(owner)); err != nil {
				break
			}
			for _, entity := range r.Entities {
				if _, err = link.ExecContext(ctx, owner, r.ID, entity.ID, entity.Role); err != nil {
					break
				}
			}
			if err != nil {
				break
			}
		}
		insert.Close()
		link.Close()
		if err != nil {
			tx.Rollback()
			return err
		}
		if err = tx.Commit(); err != nil {
			return err
		}
	}
	if _, err = db.ExecContext(ctx, "ANALYZE"); err != nil {
		return err
	}
	if _, err = db.ExecContext(ctx, "PRAGMA wal_checkpoint(TRUNCATE)"); err != nil {
		return err
	}
	stat, err := os.Stat(*path)
	if err != nil {
		return err
	}
	return json.NewEncoder(os.Stdout).Encode(map[string]any{"count": *count, "owner": owner, "first_id": id(1000000), "person_id": id(1), "place_id": id(4001), "project_id": id(4201), "size_bytes": stat.Size(), "bulk_load_seconds": time.Since(started).Seconds(), "api_import_benchmark": false})
}
func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
