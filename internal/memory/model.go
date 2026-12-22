package memory

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"
)

type Error struct {
	Code, Message string
	Details       any
}

func (e *Error) Error() string        { return e.Code }
func Fail(code, message string) error { return &Error{Code: code, Message: message} }
func Code(err error) string {
	var e *Error
	if errors.As(err, &e) {
		return e.Code
	}
	return "UNAVAILABLE"
}

type Entity struct {
	ID         string     `json:"id,omitempty" jsonschema:"Existing entity UUID. Omit only to create a distinct entity; never invent an existing UUID."`
	Kind       string     `json:"kind" jsonschema:"Entity kind from get_schema; built-ins are person, place, project, device and organization."`
	Name       string     `json:"name" jsonschema:"Read-only for person: computed from the first given_names entry and civil family_name, or the first alias when both are unknown."`
	GivenNames GivenNames `json:"given_names,omitempty" jsonschema:"Ordered given names. One complete given name per entry, including spaces or hyphens; the first is used for the daily name."`
	FamilyName string     `json:"family_name,omitempty" jsonschema:"Civil family name; never infer it from marriage or an ambiguous display label."`
	Role       string     `json:"role" jsonschema:"participant, place or subject"`
	Version    int64      `json:"version,omitempty"`
	Status     string     `json:"status,omitempty" jsonschema:"Technical identity state: active, or merged when merged_into redirects to another identity. Past facts remain available."`
	Aliases    []string   `json:"aliases,omitempty"`
	MergedInto string     `json:"merged_into,omitempty"`
	Source     *Source    `json:"source,omitempty"`
}
type Source struct {
	OriginalText string `json:"original_text" jsonschema:"Exact user statement supporting this memory; do not invent or include unrelated conversation."`
	Client       string `json:"client,omitempty"`
}
type Write struct {
	RequestKey string   `json:"request_key" jsonschema:"Stable UUID for this logical write. Reuse unchanged when retrying after an uncertain response."`
	Text       string   `json:"text"`
	OccurredAt string   `json:"occurred_at,omitempty" jsonschema:"Date of the memory: required for an event, optional for a fact or decision, separate from validity. YYYY, YYYY-MM, YYYY-MM-DD, or RFC3339 with timezone. Never substitute the recording date."`
	ValidFrom  string   `json:"valid_from,omitempty"`
	ValidTo    string   `json:"valid_to,omitempty"`
	Entities   []Entity `json:"entities,omitempty"`
	Tags       []string `json:"tags,omitempty" jsonschema:"Optional labels for a textual memory on SQLite. Reuse existing labels when applicable. Up to 12 tags of 60 characters each."`
	Source     Source   `json:"source"`
}
type Record struct {
	ChangeSource *Source  `json:"change_source,omitempty" jsonschema:"Statement supporting the latest correction or added detail. Read with the recorded source and history."`
	ID           string   `json:"id"`
	Kind         string   `json:"kind"`
	Text         string   `json:"text"`
	Version      int64    `json:"version"`
	CreatedAt    string   `json:"created_at"`
	UpdatedAt    string   `json:"updated_at"`
	OccurredAt   string   `json:"occurred_at,omitempty"`
	ValidFrom    string   `json:"valid_from,omitempty"`
	ValidTo      string   `json:"valid_to,omitempty"`
	Precision    string   `json:"precision,omitempty"`
	TimeStart    string   `json:"time_start,omitempty"`
	TimeEnd      string   `json:"time_end,omitempty"`
	Entities     []Entity `json:"entities"`
	Tags         []string `json:"tags,omitempty"`
	Source       Source   `json:"source" jsonschema:"Recorded factual evidence. Read change_source and history for corrected values and added details."`
}
type EntityQuery struct {
	Name   string `json:"name,omitempty" jsonschema:"Case-insensitive name prefix; empty lists entities."`
	Kind   string `json:"kind,omitempty"`
	Limit  int    `json:"limit,omitempty"`
	Cursor string `json:"cursor,omitempty"`
}
type EntityPage struct {
	Items      []Entity `json:"items"`
	NextCursor string   `json:"next_cursor,omitempty"`
}
type Revision struct {
	RequestKey      string    `json:"request_key"`
	ID              string    `json:"id"`
	ExpectedVersion int64     `json:"expected_version"`
	Text            string    `json:"text,omitempty"`
	OccurredAt      *string   `json:"occurred_at,omitempty"`
	ValidFrom       *string   `json:"valid_from,omitempty"`
	ValidTo         *string   `json:"valid_to,omitempty"`
	Entities        *[]Entity `json:"entities,omitempty" jsonschema:"Complete replacement list. Omit to preserve entities; empty list removes all links."`
	Tags            *[]string `json:"tags,omitempty" jsonschema:"Complete replacement list on SQLite. Omit to preserve tags; an empty list clears them."`
	Source          Source    `json:"source"`
}
type Query struct {
	Text     string `json:"text,omitempty" jsonschema:"Literal text to find. Words are ANDed; no raw Cypher or Lucene syntax."`
	EntityID string `json:"entity_id,omitempty"`
	Kind     string `json:"kind,omitempty"`
	From     string `json:"from,omitempty"`
	To       string `json:"to,omitempty"`
	Limit    int    `json:"limit,omitempty"`
	Cursor   string `json:"cursor,omitempty"`
}
type Page struct {
	Items      []Record `json:"items"`
	NextCursor string   `json:"next_cursor,omitempty"`
}
type EntityDetail struct {
	Entity          Entity              `json:"entity"`
	Scope           *EntityProfileScope `json:"scope,omitempty"`
	Memories        Page                `json:"memories"`
	Assertions      *GraphPage          `json:"assertions,omitempty"`
	RelatedEntities []EntityLabel       `json:"related_entities,omitempty"`
}
type Delete struct {
	RequestKey      string `json:"request_key"`
	ID              string `json:"id"`
	ExpectedVersion int64  `json:"expected_version"`
}
type Deleted struct {
	ID      string `json:"id"`
	Deleted bool   `json:"deleted"`
}

type Store interface {
	Remember(context.Context, string, string, Write) (Record, error)
	Revise(context.Context, string, Revision) (Record, error)
	Entities(context.Context, string, EntityQuery) (EntityPage, error)
	Ping(context.Context) error
}

var uuidPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

func UUID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(err)
	}
	b[6] = (b[6] & 15) | 64
	b[8] = (b[8] & 63) | 128
	s := hex.EncodeToString(b[:])
	return s[:8] + "-" + s[8:12] + "-" + s[12:16] + "-" + s[16:20] + "-" + s[20:]
}
func ValidID(s string) bool { return uuidPattern.MatchString(s) }
func Hash(v any) string {
	b, _ := json.Marshal(v)
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}
func textValid(s string, n int) bool {
	return utf8.ValidString(s) && strings.TrimSpace(s) != "" && len(s) <= n && !strings.ContainsRune(s, 0)
}
func oneOf(s string, values ...string) bool {
	for _, v := range values {
		if s == v {
			return true
		}
	}
	return false
}
func ValidateSource(s Source) error {
	if !textValid(s.OriginalText, 4096) || len(s.Client) > 80 {
		return Fail("INVALID_SOURCE", "An exact source statement of 1–4096 bytes is required.")
	}
	return nil
}

// Period keeps the supplied precision and uses a half-open interval, in the owner's timezone.
func Period(raw string) (start, end, precision string, err error) {
	loc, e := time.LoadLocation("Europe/Paris")
	if e != nil {
		return "", "", "", e
	}
	var t, u time.Time
	switch len(raw) {
	case 4:
		t, err = time.ParseInLocation("2006", raw, loc)
		u = t.AddDate(1, 0, 0)
		precision = "year"
	case 7:
		t, err = time.ParseInLocation("2006-01", raw, loc)
		u = t.AddDate(0, 1, 0)
		precision = "month"
	case 10:
		t, err = time.ParseInLocation("2006-01-02", raw, loc)
		u = t.AddDate(0, 0, 1)
		precision = "day"
	default:
		t, err = time.Parse(time.RFC3339, raw)
		u = t.Add(time.Second)
		precision = "second"
	}
	if err != nil || t.Year() < 1 || t.Year() > 2200 {
		return "", "", "", Fail("INVALID_DATE", "Use an absolute date between 0001 and 2200 with its actual precision.")
	}
	return t.UTC().Format(time.RFC3339), u.UTC().Format(time.RFC3339), precision, nil
}

func Prepare(kind string, w Write, now time.Time) (Record, error) {
	return prepare(kind, w, now, builtinEntityKind)
}

func builtinEntityKind(kind string) bool {
	return oneOf(kind, "person", "place", "project", "device", "organization")
}

func prepare(kind string, w Write, now time.Time, allowedKind func(string) bool) (Record, error) {
	if !ValidID(w.RequestKey) || !oneOf(kind, "event", "fact", "decision") || !textValid(w.Text, 4096) || len(w.Entities) > 20 {
		return Record{}, Fail("INVALID_INPUT", "A stable request UUID, bounded text and at most 20 entities are required.")
	}
	if err := ValidateSource(w.Source); err != nil {
		return Record{}, err
	}
	r := Record{ID: UUID(), Kind: kind, Text: strings.TrimSpace(w.Text), Version: 1, CreatedAt: now.UTC().Format("2006-01-02T15:04:05.000000000Z"), UpdatedAt: now.UTC().Format("2006-01-02T15:04:05.000000000Z"), Source: w.Source, OccurredAt: w.OccurredAt, ValidFrom: w.ValidFrom, ValidTo: w.ValidTo, Entities: append([]Entity{}, w.Entities...)}
	var err error
	if r.Tags, err = normalizeMemoryTags(w.Tags); err != nil {
		return Record{}, err
	}
	if kind == "event" {
		if w.OccurredAt == "" || w.ValidFrom != "" || w.ValidTo != "" {
			return r, Fail("INVALID_DATE", "Events require occurred_at and do not accept fact validity dates.")
		}
		r.TimeStart, r.TimeEnd, r.Precision, err = Period(w.OccurredAt)
	} else {
		if w.OccurredAt != "" {
			// Occurrence and validity describe different things. Keep the legacy
			// validity interval below unchanged; the journal reads OccurredAt.
			if _, _, _, err = Period(w.OccurredAt); err != nil {
				return r, err
			}
		}
		if w.ValidFrom != "" {
			r.TimeStart, _, r.Precision, err = Period(w.ValidFrom)
			if err != nil {
				return r, err
			}
		}
		if w.ValidTo != "" {
			_, r.TimeEnd, _, err = Period(w.ValidTo)
		}
		if r.TimeEnd != "" && r.TimeStart != "" && r.TimeEnd <= r.TimeStart {
			err = Fail("INVALID_DATE", "Validity end must follow its start.")
		}
	}
	if err != nil {
		return r, err
	}
	seen := map[string]bool{}
	for i, e := range r.Entities {
		if !allowedKind(e.Kind) || !oneOf(e.Role, "participant", "place", "subject") || !textValid(e.Name, 160) || (e.ID != "" && !ValidID(e.ID)) {
			return r, Fail("INVALID_ENTITY", "Use verified entity UUIDs and valid names, kinds and roles.")
		}
		if e.ID == "" {
			e.ID = UUID()
		}
		if seen[e.ID] {
			return r, Fail("INVALID_ENTITY", "An entity can appear only once in a memory.")
		}
		seen[e.ID] = true
		e.Name = strings.TrimSpace(e.Name)
		e.GivenNames, e.FamilyName = nil, ""
		e.Version, e.Status, e.Aliases, e.MergedInto, e.Source = 0, "", nil, "", nil
		r.Entities[i] = e
	}
	return r, nil
}
func ValidateRevision(a Revision) error {
	if !ValidID(a.RequestKey) || !ValidID(a.ID) || a.ExpectedVersion < 1 || (a.Text == "" && a.OccurredAt == nil && a.ValidFrom == nil && a.ValidTo == nil && a.Entities == nil && a.Tags == nil) || (a.Text != "" && !textValid(a.Text, 4096)) {
		return Fail("INVALID_INPUT", "A verified ID, expected version and a correction are required.")
	}
	return ValidateSource(a.Source)
}
func ValidateQuery(q Query) (Query, error) {
	if q.Limit == 0 {
		q.Limit = 20
	}
	if q.Limit < 1 || q.Limit > 50 || len(q.Text) > 160 || len(q.Cursor) > 2048 || (q.EntityID != "" && !ValidID(q.EntityID)) || (q.Kind != "" && !oneOf(q.Kind, "event", "fact", "decision")) {
		return q, Fail("INVALID_QUERY", "Invalid query filters or pagination.")
	}
	if q.From != "" {
		v, _, _, err := Period(q.From)
		if err != nil {
			return q, err
		}
		q.From = v
	}
	if q.To != "" {
		_, v, _, err := Period(q.To)
		if err != nil {
			return q, err
		}
		q.To = v
	}
	if q.From != "" && q.To != "" && q.To <= q.From {
		return q, Fail("INVALID_QUERY", "End must follow start.")
	}
	return q, nil
}
func Missing() error { return Fail("NOT_FOUND", "No matching item belongs to this account.") }
func Conflict() error {
	return Fail("VERSION_CONFLICT", "The memory changed; fetch its current version before retrying.")
}
func KeyConflict() error {
	return Fail("IDEMPOTENCY_CONFLICT", "This request key was already used with different arguments.")
}
func DecodeRecord(s string) (Record, error) {
	var r Record
	err := json.Unmarshal([]byte(s), &r)
	return r, err
}
func JSON(v any) string {
	b, e := json.Marshal(v)
	if e != nil {
		panic(fmt.Sprintf("invalid internal record: %T", v))
	}
	return string(b)
}
