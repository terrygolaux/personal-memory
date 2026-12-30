package memory

import (
	"context"
	"path/filepath"
	"testing"
)

func TestJournalDatesFilteringPaginationAndPrivacy(t *testing.T) {
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "journal.sqlite"))
	ctx := context.Background()
	source := Source{OriginalText: "Source entièrement fictive du journal"}
	person, err := s.CreateEntity(ctx, "owner", EntityCreate{RequestKey: UUID(), Kind: "person", Name: "Alex Exemple", Source: source})
	if err != nil {
		t.Fatal(err)
	}
	add := func(kind, date, text, owner string, linked bool) Record {
		t.Helper()
		w := Write{RequestKey: UUID(), Text: text, OccurredAt: date, Source: source}
		if kind != "event" {
			w.ValidFrom = "2020"
		}
		if linked {
			w.Entities = []Entity{{ID: person.ID, Name: person.Name, Kind: person.Kind, Role: "subject"}}
		}
		r, err := s.Remember(ctx, owner, kind, w)
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	late := add("event", "2026-11-14T23:30:00Z", "Promenade de nuit", "owner", true)
	fact := add("fact", "2026-11-14", "Vélo agréable", "owner", true)
	decision := add("decision", "2026-11-12", "Décision de vacances", "owner", false)
	month := add("fact", "2026-11", "Reprise du piano", "owner", true)
	year := add("decision", "2026", "Choix annuel", "owner", false)
	undated := add("fact", "", "Situation depuis 2020, jour inconnu", "owner", true)
	add("event", "2026-12-01", "Secret étranger", "foreign", false)
	retracted := add("event", "2026-11-20", "Rétracté", "owner", false)
	if _, err := s.Delete(ctx, "owner", Delete{RequestKey: UUID(), ID: retracted.ID, ExpectedVersion: 1}); err != nil {
		t.Fatal(err)
	}
	// Renames must affect the journal's links, not the source or narrative.
	profile, err := s.Entity(ctx, "owner", person.ID, 1, "")
	if err != nil {
		t.Fatal(err)
	}
	person = profile.Entity
	names := GivenNames{"Alexandre"}
	if _, err := s.UpdateEntity(ctx, "owner", EntityUpdate{RequestKey: UUID(), ID: person.ID, ExpectedVersion: person.Version, GivenNames: &names, Source: source}); err != nil {
		t.Fatal(err)
	}
	page, err := s.Journal(ctx, "owner", JournalQuery{Limit: 2})
	if err != nil {
		t.Fatal(err)
	}
	if page.Total != 5 || page.UndatedCount != 1 || len(page.Items) != 2 || page.Items[0].ID != late.ID || page.Items[0].JournalDate != "2026-11-15" || page.Items[1].ID != fact.ID || page.Days["2026-11-15"] != 1 {
		t.Fatalf("wrong dates or scope: %+v", page)
	}
	if page.Items[0].Entities[0].Name != "Alexandre" || page.Items[0].Source != source {
		t.Fatal("canonical name or evidence lost", page.Items[0])
	}
	ids := []string{page.Items[0].ID, page.Items[1].ID}
	for page.NextCursor != "" {
		page, err = s.Journal(ctx, "owner", JournalQuery{Limit: 2, Cursor: page.NextCursor})
		if err != nil {
			t.Fatal(err)
		}
		for _, r := range page.Items {
			ids = append(ids, r.ID)
		}
	}
	want := []string{late.ID, fact.ID, decision.ID, month.ID, year.ID}
	if JSON(ids) != JSON(want) {
		t.Fatalf("partial dates or pagination: %v != %v", ids, want)
	}
	if _, err = s.Journal(ctx, "foreign", JournalQuery{Limit: 2, Cursor: page.PreviousCursor}); Code(err) != "INVALID_CURSOR" {
		t.Fatal("foreign cursor accepted", err)
	}
	page, err = s.Journal(ctx, "owner", JournalQuery{EntityID: person.ID, Kind: "fact", Text: "vélo"})
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != fact.ID || page.Total != 1 || page.Days["2026-11-14"] != 1 {
		t.Fatal("combined filters", page, err)
	}
	page, err = s.Journal(ctx, "owner", JournalQuery{Period: "undated"})
	if err != nil || len(page.Items) != 1 || page.Items[0].ID != undated.ID || page.Items[0].JournalDate != "" || page.CalendarMonth != "2026-11" {
		t.Fatal("validity or recording time used as date", page, err)
	}
	page, err = s.Journal(ctx, "owner", JournalQuery{From: "2026-11-14", To: "2026-11-14"})
	if err != nil || page.Total != 3 || page.UndatedCount != 0 {
		t.Fatal("date precision overlap", page, err)
	}
	// Validity stays unchanged while occurrence can be corrected and cleared.
	date := "2026-10-01"
	updated, err := s.Revise(ctx, "owner", Revision{RequestKey: UUID(), ID: fact.ID, ExpectedVersion: 1, OccurredAt: &date, Source: source})
	if err != nil || updated.ValidFrom != "2020" || updated.TimeStart != fact.TimeStart {
		t.Fatal("occurrence changed validity", updated, err)
	}
	date = ""
	if _, err = s.Revise(ctx, "owner", Revision{RequestKey: UUID(), ID: fact.ID, ExpectedVersion: 2, OccurredAt: &date, Source: source}); err != nil {
		t.Fatal(err)
	}
	detail, err := s.Get(ctx, "owner", fact.ID)
	if err != nil || len(detail.History) != 0 {
		t.Fatal("date correction history", detail, err)
	}
}

func TestJournalPrefixSearch(t *testing.T) {
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "journal-prefix.sqlite"))
	ctx := context.Background()
	source := Source{OriginalText: "Vacances à la montagne : source fictive"}
	add := func(owner, kind, date, text string) Record {
		t.Helper()
		r, err := s.Remember(ctx, owner, kind, Write{RequestKey: UUID(), Text: text, OccurredAt: date, Source: source})
		if err != nil {
			t.Fatal(err)
		}
		return r
	}
	mountain := add("owner", "event", "2026-11-14", "Vacances à la montagne avec Élodie en 2026, près de l’école.")
	bike := add("owner", "event", "2026-10-01", "Montage du vélo")
	undated := add("owner", "fact", "", "Vacances au bord de mer")
	add("owner", "event", "2026-11-15", "Un récit sans rapport avec la source")
	add("foreign", "event", "2026-11-14", mountain.Text)
	retracted := add("owner", "event", "2026-11-14", mountain.Text)
	if _, err := s.Delete(ctx, "owner", Delete{RequestKey: UUID(), ID: retracted.ID, ExpectedVersion: 1}); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		text   string
		period string
		ids    []string
	}{
		{text: "mont", ids: []string{mountain.ID, bike.ID}},
		{text: "vac mont", ids: []string{mountain.ID}},
		{text: "MONT VAC", ids: []string{mountain.ID}},
		{text: "vacances montagne", ids: []string{mountain.ID}},
		{text: "ELO", ids: []string{mountain.ID}},
		{text: "éco", ids: []string{mountain.ID}},
		{text: "l’éco", ids: []string{mountain.ID}},
		{text: "202", ids: []string{mountain.ID}},
		{text: "tagne"}, // Prefixes match the beginning of a token.
		{text: "vac velo"},
		{text: "mont", period: "2026-10", ids: []string{bike.ID}},
		{text: "vac", period: "undated", ids: []string{undated.ID}},
		{text: `" OR "`},
		{text: "text:mont"},
		{text: "*"},
		{text: `"`},
		{text: "💡"},
	} {
		t.Run(tc.text+"/"+tc.period, func(t *testing.T) {
			page, err := s.Journal(ctx, "owner", JournalQuery{Text: tc.text, Period: tc.period})
			if err != nil {
				t.Fatal(err)
			}
			ids := make([]string, 0, len(page.Items))
			for _, item := range page.Items {
				ids = append(ids, item.ID)
			}
			if page.Total != len(tc.ids) || len(ids) != len(tc.ids) || (len(ids) > 0 && JSON(ids) != JSON(tc.ids)) {
				t.Fatalf("prefix search %q: got %v (total %d), want %v", tc.text, ids, page.Total, tc.ids)
			}
		})
	}
	// Prefixes must also govern the calendar, counts, and paginated corpus.
	page, err := s.Journal(ctx, "owner", JournalQuery{Text: "mont", Limit: 1})
	if err != nil || page.Total != 2 || len(page.Items) != 1 || page.Items[0].ID != mountain.ID || len(page.Days) != 1 || page.Days["2026-11-14"] != 1 || len(page.Buckets) != 2 || page.Buckets[0].Count != 1 || page.Buckets[1].Count != 1 || page.NextCursor == "" {
		t.Fatal("prefix summaries or pagination", page, err)
	}
	next, err := s.Journal(ctx, "owner", JournalQuery{Text: "mont", Limit: 1, Cursor: page.NextCursor})
	if err != nil || len(next.Items) != 1 || next.Items[0].ID != bike.ID || next.NextCursor != "" {
		t.Fatal("prefix continuation", next, err)
	}
	calendar, err := s.Journal(ctx, "owner", JournalQuery{Text: "mont", CalendarMonth: "2026-10"})
	if err != nil || calendar.Total != 2 || len(calendar.Items) != 2 || calendar.Items[0].ID != mountain.ID || calendar.CalendarMonth != "2026-10" || len(calendar.Days) != 1 || calendar.Days["2026-10-01"] != 1 {
		t.Fatal("calendar month narrowed the reading corpus or lost markers", calendar, err)
	}
	calendar, err = s.Journal(ctx, "owner", JournalQuery{Text: "mont", CalendarMonth: "2027-01"})
	if err != nil || calendar.Total != 2 || len(calendar.Items) != 2 || len(calendar.Days) != 0 || calendar.CalendarMonth != "2027-01" {
		t.Fatal("empty calendar month changed reading results", calendar, err)
	}
	if _, err = s.Journal(ctx, "owner", JournalQuery{Text: "mont", CalendarMonth: "2026-10", Limit: 1, Cursor: page.NextCursor}); Code(err) != "INVALID_CURSOR" {
		t.Fatal("calendar changed without restarting pagination", err)
	}
	for _, month := range []string{"2026", "2026-13", "2026-11-01"} {
		if _, err := s.Journal(ctx, "owner", JournalQuery{CalendarMonth: month}); err == nil {
			t.Fatal("invalid calendar month accepted", month)
		}
	}
	// The other readers retain their documented literal whole-word contract.
	exact, err := s.Search(ctx, "owner", Query{Text: "mont"}, false)
	if err != nil || len(exact.Items) != 0 {
		t.Fatal("journal prefix mode changed ordinary search", exact, err)
	}
}

func TestJournalDayJumpAndValidation(t *testing.T) {
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "journal.sqlite"))
	ctx := context.Background()
	for day := 1; day <= 9; day++ {
		date := "2026-11-0" + string(rune('0'+day))
		if _, err := s.Remember(ctx, "owner", "event", Write{RequestKey: UUID(), Text: "Souvenir fictif", OccurredAt: date, Source: Source{OriginalText: "Source fictive"}}); err != nil {
			t.Fatal(err)
		}
	}
	q := JournalQuery{Period: "2026-11", Focus: "2026-11-04", Limit: 2}
	p, err := s.Journal(ctx, "owner", q)
	if err != nil || len(p.Items) != 2 || p.Items[0].JournalDate != "2026-11-04" || p.Total != 9 || p.PreviousCursor == "" || p.NextCursor == "" {
		t.Fatal("jump filtered adjacent days", p, err)
	}
	q.Cursor = p.PreviousCursor
	p, err = s.Journal(ctx, "owner", q)
	if err != nil || p.Items[0].JournalDate != "2026-11-06" {
		t.Fatal("newer page missing", p, err)
	}
	for _, date := range []string{"2026-11", "2026-11", "2026-10-31", "2026"} {
		if _, err := s.Remember(ctx, "owner", "event", Write{RequestKey: UUID(), Text: "Souvenir fictif", OccurredAt: date, Source: Source{OriginalText: "Source fictive"}}); err != nil {
			t.Fatal(err)
		}
	}
	p, err = s.Journal(ctx, "owner", JournalQuery{Period: "2026-11", Focus: "2026-11", Limit: 5})
	if err != nil || len(p.Items) != 2 || p.Items[0].JournalDate != "2026-11" || p.Items[1].JournalDate != "2026-11" || p.Total != 11 || p.PreviousCursor == "" || p.NextCursor != "" {
		t.Fatal("month jump must reach only its dayless memories, after the days", p, err)
	}
	for _, bad := range []JournalQuery{{Period: "2026-11", Focus: "2026-10"}, {Period: "2026", Focus: "2026"}, {Focus: "2026-11"}, {Period: "today"}, {Period: "2026-02-31"}, {Period: "2026-11", Focus: "2026-12-01"}, {Period: "2026-02", Focus: "2026-02-30"}, {From: "2026-12", To: "2026-01"}, {Kind: "assertion"}, {Limit: 51}, {EntityID: "invented"}, {Cursor: "bad"}} {
		if _, err := s.Journal(ctx, "owner", bad); err == nil {
			t.Fatal("invalid journal query accepted", bad)
		}
	}
	for _, test := range []struct{ raw, want string }{{"2026-03-28T23:30:00Z", "2026-03-29"}, {"2026-10-25T22:30:00Z", "2026-10-25"}, {"2026-11", "2026-11"}, {"1845", "1845"}, {"", ""}} {
		date, _, _, err := journalDate(test.raw)
		if err != nil || date != test.want {
			t.Fatal("Paris precision", test, date, err)
		}
	}
}

func TestJournalLeavesDocumentaryMemoriesOut(t *testing.T) {
	s := sqliteTestStore(t, filepath.Join(t.TempDir(), "journal.sqlite"))
	ctx := context.Background()
	for _, m := range []struct {
		text, date string
		tags       []string
	}{
		{"Balade fictive", "2026-11-14", []string{"administratif"}},
		{"Acte fictif", "2026-11-13", []string{"Documentaire", "généalogie"}},
		{"Facture fictive", "2026-10-02", []string{"documentaire"}},
		{"Note fictive sans date", "", []string{"documentaire"}},
	} {
		if _, err := s.Remember(ctx, "owner", "fact", Write{RequestKey: UUID(), Text: m.text, OccurredAt: m.date, Tags: m.tags, Source: Source{OriginalText: m.text}}); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name                           string
		q                              JournalQuery
		total, hidden, undated, months int
	}{
		{"all", JournalQuery{}, 3, 0, 1, 2},
		{"lived", JournalQuery{Content: "lived"}, 1, 2, 0, 1},
		{"lived month", JournalQuery{Content: "lived", Period: "2026-11"}, 1, 1, 0, 1},
		{"lived undated", JournalQuery{Content: "lived", Period: "undated"}, 0, 1, 0, 1},
		{"lived search", JournalQuery{Content: "lived", Text: "acte"}, 0, 1, 0, 0},
		{"documentary", JournalQuery{Content: "documentary"}, 2, 0, 1, 2},
		{"explicit tag", JournalQuery{Content: "lived", Tag: "DOCUMENTAIRE"}, 2, 0, 1, 2},
	} {
		p, err := s.Journal(ctx, "owner", tc.q)
		if err != nil || p.Total != tc.total || len(p.Items) != tc.total || p.HiddenCount != tc.hidden || p.UndatedCount != tc.undated || len(p.Buckets) != tc.months {
			t.Fatal(tc.name, JSON(p), err)
		}
	}
	if _, err := s.Journal(ctx, "owner", JournalQuery{Content: "other"}); Code(err) != "INVALID_QUERY" {
		t.Fatal("invalid content accepted", err)
	}
}
