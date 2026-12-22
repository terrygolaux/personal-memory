package memory

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

// Programmed, local Go API comparison: no model, HTTP, network or ChatGPT.
// Both paths compute the same minima on the same fully fictitious corpus.
func BenchmarkKnowledgeComparableMinima(b *testing.B) {
	ctx := context.Background()
	s, err := OpenSQLite(filepath.Join(b.TempDir(), "benchmark.sqlite"))
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { s.Close(ctx) })
	if err = s.Migrate(ctx); err != nil {
		b.Fatal(err)
	}
	raw, err := os.ReadFile("../../docs/examples/record-knowledge.json")
	if err != nil {
		b.Fatal(err)
	}
	var seed DomainRecord
	if err = json.Unmarshal(raw, &seed); err != nil {
		b.Fatal(err)
	}
	receipt, err := s.DomainRecord(ctx, "owner", seed)
	if err != nil {
		b.Fatal(err)
	}
	ids := map[string]string{}
	for _, o := range receipt.Objects {
		if o.Category == "entity" {
			ids[o.Ref] = o.ID
		}
	}
	for batch := 0; batch < 20; batch++ {
		w := DomainRecord{RequestKey: UUID(), Source: Source{OriginalText: "Fictional additional dated performances; values 100–149 seconds, preserving 25 m and 50 m contexts."}}
		for i := 0; i < 50; i++ {
			pool := ids["pool25"]
			if i%2 == 1 {
				pool = ids["pool50"]
			}
			w.Assertions = append(w.Assertions, DomainNewAssertion{AssertionContent: AssertionContent{Kind: "attribute", Type: "swim_seconds", SubjectID: ids["paul"], ContextID: pool, Value: 100 + i, ValidFrom: "2024-01-01", ValidTo: "2024-01-01"}})
		}
		if _, err = s.DomainRecord(ctx, "owner", w); err != nil {
			b.Fatal(err)
		}
	}
	b.Run("legacy_paged_minima", func(b *testing.B) {
		var bytes, transactions int64
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			query := GraphQuery{SubjectID: ids["paul"], Type: "swim_seconds", Limit: 50}
			minima := map[string]float64{}
			for {
				page, e := s.SearchGraph(ctx, "owner", query)
				if e != nil {
					b.Fatal(e)
				}
				bytes += int64(len(JSON(page)))
				transactions++
				for _, fact := range page.Items {
					value, e := strconvNumber(fact.Value)
					if e != nil {
						b.Fatal(e)
					}
					old, ok := minima[fact.ContextID]
					if !ok || value < old {
						minima[fact.ContextID] = value
					}
				}
				if page.NextCursor == "" {
					break
				}
				query.Cursor = page.NextCursor
			}
			if minima[ids["pool25"]] != 30.9 || minima[ids["pool50"]] != 34.4 || len(minima) != 2 {
				b.Fatal("wrong baseline minima", minima)
			}
		}
		b.ReportMetric(float64(bytes)/float64(b.N), "structured_B/op")
		b.ReportMetric(float64(transactions)/float64(b.N), "transactions/op")
	})
	b.Run("grouped_minima_with_proofs", func(b *testing.B) {
		q := KnowledgeRequest{Entities: []KnowledgeEntity{{Ref: "person", Name: "Paul Démo"}}, Queries: []KnowledgeQuery{{Key: "minima", Match: []KnowledgeMatch{{Types: []string{"swim_seconds"}, Subject: "$person"}}, Aggregate: "min", GroupBy: []string{"context"}}}}
		var bytes, transactions int64
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			readCtx, metrics := WithStorageMetrics(ctx)
			out, e := s.QueryKnowledge(readCtx, "owner", q)
			if e != nil || out.Results[0].Error != "" || !out.Results[0].Complete || len(out.Results[0].Groups) != 2 {
				b.Fatal(e, JSON(out))
			}
			for _, g := range out.Results[0].Groups {
				value, _ := strconvNumber(g.Value)
				if (g.By["context"] == ids["pool25"] && value != 30.9) || (g.By["context"] == ids["pool50"] && value != 34.4) || g.Witness == nil {
					b.Fatal("wrong grouped minima/proof")
				}
			}
			bytes += int64(len(JSON(out)))
			transactions += metrics.Snapshot().Calls
		}
		b.ReportMetric(float64(bytes)/float64(b.N), "structured_B/op")
		b.ReportMetric(float64(transactions)/float64(b.N), "transactions/op")
	})
}
