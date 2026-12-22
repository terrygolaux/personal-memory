package memory

import (
	"bytes"
	"database/sql/driver"
	"encoding/json"
	"fmt"
	"strings"
)

// GivenNames is an ordered list. Each entry is one whole given name, including
// internal spaces and hyphens. Legacy strings are read without guessing boundaries.
type GivenNames []string

func legacyGivenNames(s string) GivenNames {
	if s == "" {
		return nil
	}
	return GivenNames{s}
}
func givenNamesValue(v *GivenNames) GivenNames {
	if v == nil {
		return nil
	}
	return *v
}
func (n *GivenNames) UnmarshalJSON(b []byte) error {
	if bytes.Equal(bytes.TrimSpace(b), []byte("null")) {
		return fmt.Errorf("given_names must be an array, not null")
	}
	var parts []json.RawMessage
	if err := json.Unmarshal(b, &parts); err != nil {
		return err
	}
	out := make(GivenNames, len(parts))
	for i, part := range parts {
		if bytes.Equal(bytes.TrimSpace(part), []byte("null")) {
			return fmt.Errorf("given name cannot be null")
		}
		if err := json.Unmarshal(part, &out[i]); err != nil {
			return err
		}
	}
	*n = out
	return nil
}
func (n GivenNames) Value() (driver.Value, error) {
	if n == nil {
		return "[]", nil
	}
	b, err := json.Marshal([]string(n))
	return string(b), err
}
func (n *GivenNames) Scan(v any) error {
	switch v := v.(type) {
	case string:
		return json.Unmarshal([]byte(v), n)
	case []byte:
		return n.Scan(string(v))
	default:
		return fmt.Errorf("invalid stored given_names")
	}
}
func fullPersonName(e Entity) string {
	return strings.TrimSpace(strings.Join(e.GivenNames, " ") + " " + e.FamilyName)
}

// Historical entity snapshots and old exports may contain a string. This
// compatibility is scoped to entities; update/create patches require arrays so
// an old client cannot silently flatten an ordered list during an update.
func (e *Entity) UnmarshalJSON(b []byte) error {
	type plain Entity
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(b, &fields); err != nil {
		return err
	}
	if raw, ok := fields["given_names"]; ok && len(bytes.TrimSpace(raw)) > 0 && bytes.TrimSpace(raw)[0] == '"' {
		var old string
		if err := json.Unmarshal(raw, &old); err != nil {
			return err
		}
		n := legacyGivenNames(old)
		if n == nil {
			n = GivenNames{}
		}
		converted, err := json.Marshal(n)
		if err != nil {
			return err
		}
		fields["given_names"] = converted
		var err2 error
		b, err2 = json.Marshal(fields)
		if err2 != nil {
			return err2
		}
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	return d.Decode((*plain)(e))
}

func (n GivenNames) MarshalJSON() ([]byte, error) {
	if n == nil {
		return []byte("[]"), nil
	}
	return json.Marshal([]string(n))
}
