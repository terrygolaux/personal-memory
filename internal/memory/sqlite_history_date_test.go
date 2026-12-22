package memory

import (
	"context"
	"path/filepath"
	"testing"
	"time"
)

func TestHistoryDateDoesNotTreatImportAsCorrection(t *testing.T) {
	s, err := OpenSQLite(filepath.Join(t.TempDir(), "history-date.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close(context.Background())
	ctx := context.Background()
	if err = s.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	source := Source{OriginalText: "Fictional original", Client: "fixture"}
	e, err := s.CreateEntity(ctx, "owner", EntityCreate{RequestKey: UUID(), Name: "Fictional typo", Kind: "person", Source: source})
	if err != nil {
		t.Fatal(err)
	}
	correction := Source{OriginalText: "Exact fictional correction", Client: "graph-web"}
	e, err = s.UpdateEntity(ctx, "owner", EntityUpdate{RequestKey: UUID(), ID: e.ID, ExpectedVersion: e.Version, GivenNames: testGivenNames("Fictional corrected"), Source: correction})
	if err != nil {
		t.Fatal(err)
	}
	page, err := s.GraphHistory(ctx, "owner", HistoryQuery{Category: "entity", ID: e.ID})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 {
		t.Fatal(page)
	}
	if _, err = time.Parse(time.RFC3339Nano, page.Items[0].ChangedAt); err != nil {
		t.Fatal(err)
	}
	if _, err = s.writer.ExecContext(ctx, "UPDATE graph_audit SET action='import_object' WHERE owner=? AND target_id=? AND version=?", "owner", e.ID, e.Version); err != nil {
		t.Fatal(err)
	}
	page, err = s.GraphHistory(ctx, "owner", HistoryQuery{Category: "entity", ID: e.ID})
	if err != nil {
		t.Fatal(err)
	}
	if page.Items[0].ChangedAt != "" {
		t.Fatal("import date presented as original correction date")
	}
	if page.Items[0].CorrectionSource == nil || *page.Items[0].CorrectionSource != correction {
		t.Fatal("original provenance lost")
	}
}
