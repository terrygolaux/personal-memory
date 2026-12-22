package memory

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"sync"
	"testing"
)

func TestStorageMetricsIncludeRollbackAndProbeAndIsolateOperations(t *testing.T) {
	s, err := OpenSQLite(filepath.Join(t.TempDir(), "metrics.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close(context.Background())
	if err := s.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	ctx, metrics := WithStorageMetrics(context.Background())
	failure := errors.New("rollback test")
	_, err = sqliteTransaction(s, ctx, true, func(context.Context, *sql.Tx) (int, error) { return 0, failure })
	if !errors.Is(err, failure) {
		t.Fatal(err)
	}
	if err := s.Ping(ctx); err != nil {
		t.Fatal(err)
	}
	if _, err := s.GraphSchemaVersion(ctx); err != nil {
		t.Fatal(err)
	}
	m := metrics.Snapshot()
	if m.Calls != 3 || m.Writes != 1 || m.Duration <= 0 {
		t.Fatal(m)
	}
	other, isolated := WithStorageMetrics(ctx)
	if err := s.Ping(other); err != nil {
		t.Fatal(err)
	}
	if isolated.Snapshot().Calls != 1 || metrics.Snapshot().Calls != 3 {
		t.Fatal("nested operations share counters")
	}
	if err := s.Ping(context.Background()); err != nil {
		t.Fatal(err)
	}
	if metrics.Snapshot().Calls != 3 {
		t.Fatal("unobserved probe changed counters")
	}
	var wg sync.WaitGroup
	for range 4 {
		wg.Go(func() {
			if err := s.Ping(ctx); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if metrics.Snapshot().Calls != 7 {
		t.Fatal("concurrent measurements lost")
	}
}
