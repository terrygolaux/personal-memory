package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"personal-memory/internal/memory"
)

func TestBackupCommandCreatesAReadableSnapshot(t *testing.T) {
	ctx, folder := context.Background(), t.TempDir()
	source := filepath.Join(folder, "memory.sqlite")
	store, err := memory.OpenSQLite(source)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close(ctx)
	if err = store.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	record, err := store.Remember(ctx, "owner", "fact", memory.Write{RequestKey: memory.UUID(), Text: "Fictional fact", Source: memory.Source{OriginalText: "Fictional evidence"}})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("MEMORY_DB_PATH", source)
	target := filepath.Join(folder, "snapshot.sqlite")
	// The service keeps the database open while the command runs.
	if code := backupCommand([]string{target}); code != 0 {
		t.Fatal("backup failed", code)
	}
	if info, err := os.Stat(target); err != nil || info.Mode().Perm() != 0600 {
		t.Fatal("snapshot is not private", info, err)
	}
	snapshot, err := memory.OpenSQLite(target)
	if err != nil {
		t.Fatal(err)
	}
	defer snapshot.Close(ctx)
	if err = snapshot.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	page, err := snapshot.Journal(ctx, "owner", memory.JournalQuery{Period: "undated"})
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != record.ID {
		t.Fatal("snapshot lost data", page, err)
	}
	before, err := os.ReadFile(target)
	if err != nil {
		t.Fatal(err)
	}
	if code := backupCommand([]string{target}); code != 1 {
		t.Fatal("existing snapshot accepted as a target", code)
	}
	if after, err := os.ReadFile(target); err != nil || string(after) != string(before) {
		t.Fatal("existing snapshot was modified", err)
	}
}

func TestBackupCommandRefusesInvalidUse(t *testing.T) {
	folder := t.TempDir()
	target := filepath.Join(folder, "snapshot.sqlite")
	missing := filepath.Join(folder, "missing.sqlite")
	corrupt := filepath.Join(folder, "corrupt.sqlite")
	if err := os.WriteFile(corrupt, []byte("not a database"), 0600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name, source string
		args         []string
		code         int
	}{
		{"no target", missing, nil, 2},
		{"two targets", missing, []string{target, target}, 2},
		{"missing database", missing, []string{target}, 1},
		{"folder", folder, []string{target}, 1},
		{"corrupt database", corrupt, []string{target}, 1},
	} {
		t.Setenv("MEMORY_DB_PATH", tc.source)
		if code := backupCommand(tc.args); code != tc.code {
			t.Errorf("%s: %d != %d", tc.name, code, tc.code)
		}
		if _, err := os.Stat(target); !os.IsNotExist(err) {
			t.Fatal(tc.name, "left a snapshot")
		}
	}
	if _, err := os.Stat(missing); !os.IsNotExist(err) {
		t.Fatal("the command created the missing database")
	}
}
