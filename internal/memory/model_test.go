package memory

import (
	"testing"
	"time"
)

func TestPeriodPreservesPrecisionAndDST(t *testing.T) {
	for _, tc := range []struct {
		date, precision string
		duration        time.Duration
	}{{"2026", "year", 8760 * time.Hour}, {"2026-10", "month", 745 * time.Hour}, {"2026-03-29", "day", 23 * time.Hour}, {"2026-10-25", "day", 25 * time.Hour}, {"2026-10-08T15:00:00+02:00", "second", time.Second}} {
		t.Run(tc.date, func(t *testing.T) {
			s, e, p, err := Period(tc.date)
			if err != nil {
				t.Fatal(err)
			}
			a, _ := time.Parse(time.RFC3339, s)
			b, _ := time.Parse(time.RFC3339, e)
			if p != tc.precision || b.Sub(a) != tc.duration {
				t.Fatalf("precision=%s duration=%s", p, b.Sub(a))
			}
		})
	}
	for _, bad := range []string{"today", "2026-02-30", "2026-13", "2026-10-08T15:00:00", "0000", "0000-01-01", "2201", "1800-02-29", "1897-02-30"} {
		if _, _, _, err := Period(bad); err == nil {
			t.Fatalf("accepted %q", bad)
		}
	}
}

func TestPeriodHistoricalDates(t *testing.T) {
	for _, tc := range []struct{ date, start, end, precision string }{
		{"0001", "0000-12-31T23:50:39Z", "0001-12-31T23:50:39Z", "year"},
		{"1845", "1844-12-31T23:50:39Z", "1845-12-31T23:50:39Z", "year"},
		{"1867-05", "1867-04-30T23:50:39Z", "1867-05-31T23:50:39Z", "month"},
		{"1893-10-16", "1893-10-15T23:50:39Z", "1893-10-16T23:50:39Z", "day"},
		{"1600-02-29", "1600-02-28T23:50:39Z", "1600-02-29T23:50:39Z", "day"},
		{"1899-12-31T23:59:59Z", "1899-12-31T23:59:59Z", "1900-01-01T00:00:00Z", "second"},
		{"2200-12-31T23:59:59Z", "2200-12-31T23:59:59Z", "2201-01-01T00:00:00Z", "second"},
	} {
		t.Run(tc.date, func(t *testing.T) {
			start, end, precision, err := Period(tc.date)
			if err != nil || start != tc.start || end != tc.end || precision != tc.precision {
				t.Fatalf("Period(%q) = %q, %q, %q, %v", tc.date, start, end, precision, err)
			}
		})
	}
}
func TestPrepareDoesNotMergeHomonyms(t *testing.T) {
	w := Write{RequestKey: UUID(), Text: "Dinner", OccurredAt: "2026-10-08", Source: Source{OriginalText: "Dinner with Alex"}, Entities: []Entity{{Kind: "person", Name: "Alex", Role: "participant"}, {Kind: "person", Name: "Alex", Role: "participant"}}}
	r, e := Prepare("event", w, time.Now())
	if e != nil {
		t.Fatal(e)
	}
	if r.Entities[0].ID == r.Entities[1].ID {
		t.Fatal("homonyms merged")
	}
	w.Entities[0].ID = "invented"
	if _, e = Prepare("event", w, time.Now()); e == nil {
		t.Fatal("invalid entity ID accepted")
	}
}
