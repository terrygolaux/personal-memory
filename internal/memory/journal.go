package memory

import (
	"context"
	"strings"
	"time"
)

// DocumentaryTag marks memories kept as documentation (genealogy, paperwork,
// technical notes). They stay in the graph but leave the default journal thread.
const DocumentaryTag = "documentaire"

// Journal dates are occurrences, never validity or audit timestamps.
type JournalQuery struct {
	Text          string `json:"text,omitempty"`
	EntityID      string `json:"entity_id,omitempty"`
	Tag           string `json:"tag,omitempty"`
	Kind          string `json:"kind,omitempty"`
	Content       string `json:"content,omitempty"` // "lived", "documentary", or empty for both
	From          string `json:"from,omitempty"`
	To            string `json:"to,omitempty"`
	Period        string `json:"period,omitempty"`         // YYYY, YYYY-MM, or "undated"
	Focus         string `json:"focus,omitempty"`          // jump to a day, or to the month's dayless memories; not a filter
	CalendarMonth string `json:"calendar_month,omitempty"` // displayed markers, independent of the reading period
	Cursor        string `json:"cursor,omitempty"`
	Limit         int    `json:"limit,omitempty"`
}

type JournalItem struct {
	Record
	JournalDate string `json:"journal_date,omitempty"` // Paris civil date, at actual precision
}

type JournalBucket struct {
	Date  string `json:"date"`
	Count int    `json:"count"`
}

type JournalPage struct {
	Items          []JournalItem   `json:"items"`
	Buckets        []JournalBucket `json:"buckets"`
	Days           map[string]int  `json:"days"`
	CalendarMonth  string          `json:"calendar_month,omitempty"`
	PersonName     string          `json:"person_name,omitempty"`
	UndatedCount   int             `json:"undated_count"`
	HiddenCount    int             `json:"hidden_count"` // documentary memories left out of this "lived" selection
	Total          int             `json:"total"`
	NextCursor     string          `json:"next_cursor,omitempty"`
	PreviousCursor string          `json:"previous_cursor,omitempty"`
}

type JournalReader interface {
	Journal(context.Context, string, JournalQuery) (JournalPage, error)
	JournalTags(context.Context, string, string) ([]string, error)
}

func journalDate(raw string) (string, string, string, error) {
	if raw == "" {
		return "", "", "", nil
	}
	start, end, precision, err := Period(raw)
	if err != nil {
		return "", start, end, err
	}
	if precision != "second" {
		return raw, start, end, nil
	}
	loc, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		return "", "", "", err
	}
	t, _ := time.Parse(time.RFC3339, start)
	return t.In(loc).Format("2006-01-02"), start, end, nil
}

func validateJournal(q JournalQuery) (JournalQuery, error) {
	q.Text = strings.TrimSpace(q.Text)
	validated, err := ValidateQuery(Query{Text: q.Text, EntityID: q.EntityID, Kind: q.Kind, From: q.From, To: q.To, Cursor: q.Cursor, Limit: q.Limit})
	if err != nil {
		return q, err
	}
	q.Limit = validated.Limit
	if q.Tag, err = memoryTagFilter(q.Tag); err != nil {
		return q, err
	}
	if q.Content != "" && q.Content != "lived" && q.Content != "documentary" {
		return q, Fail("INVALID_QUERY", "Choose lived or documentary memories, or omit the content filter.")
	}
	// Choosing the tag itself is an explicit request for these memories.
	if q.Content == "lived" && q.Tag == memoryTagKey(DocumentaryTag) {
		q.Content = ""
	}
	if q.CalendarMonth != "" {
		if len(q.CalendarMonth) != 7 {
			return q, Fail("INVALID_QUERY", "The calendar month must use YYYY-MM.")
		}
		if _, _, _, err := Period(q.CalendarMonth); err != nil {
			return q, err
		}
	}
	if q.Period != "" && q.Period != "undated" {
		if len(q.Period) != 4 && len(q.Period) != 7 {
			return q, Fail("INVALID_QUERY", "Choose a year, month, or undated memories.")
		}
		if _, _, _, err := Period(q.Period); err != nil {
			return q, err
		}
	}
	if q.Focus != "" {
		day := len(q.Focus) == 10 && strings.HasPrefix(q.Focus, q.Period+"-")
		if len(q.Period) != 7 || (!day && q.Focus != q.Period) {
			return q, Fail("INVALID_QUERY", "A jump must target the selected month or one of its days.")
		}
		if _, _, _, err := Period(q.Focus); err != nil {
			return q, err
		}
	}
	return q, nil
}
