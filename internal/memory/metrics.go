package memory

import (
	"context"
	"sync/atomic"
	"time"
)

type storageMetricsKey struct{}

// StorageMetrics measures transaction/probe boundaries, including connection
// waits, transaction callbacks, commit and cleanup. It never retains query data.
type StorageMetrics struct {
	nanos  atomic.Int64
	calls  atomic.Int64
	writes atomic.Int64
}

type StorageMeasurement struct {
	Duration time.Duration
	Calls    int64
	Writes   int64
}

func WithStorageMetrics(ctx context.Context) (context.Context, *StorageMetrics) {
	m := &StorageMetrics{}
	return context.WithValue(ctx, storageMetricsKey{}, m), m
}

func (m *StorageMetrics) Snapshot() StorageMeasurement {
	return StorageMeasurement{Duration: time.Duration(m.nanos.Load()), Calls: m.calls.Load(), Writes: m.writes.Load()}
}

func trackStorage(ctx context.Context, write bool) func() {
	m, _ := ctx.Value(storageMetricsKey{}).(*StorageMetrics)
	if m == nil {
		return func() {}
	}
	started := time.Now()
	return func() {
		m.nanos.Add(int64(time.Since(started)))
		m.calls.Add(1)
		if write {
			m.writes.Add(1)
		}
	}
}
