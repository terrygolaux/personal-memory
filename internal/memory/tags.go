package memory

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"
)

const MaxMemoryTags = 12
const MaxMemoryTagLength = 60

var tagCase = cases.Fold()

func memoryTagKey(label string) string {
	return norm.NFC.String(tagCase.String(label))
}

func memoryTagLabel(raw string) (string, bool) {
	if !utf8.ValidString(raw) || strings.ContainsFunc(raw, unicode.IsControl) {
		return "", false
	}
	label := norm.NFC.String(strings.TrimSpace(raw))
	return label, label != "" && utf8.RuneCountInString(label) <= MaxMemoryTagLength
}

func normalizeMemoryTags(labels []string) ([]string, error) {
	if len(labels) > MaxMemoryTags {
		return nil, Fail("INVALID_TAG", "Use at most 12 tags per memory.")
	}
	var tags []string
	seen := map[string]bool{}
	for _, raw := range labels {
		label, valid := memoryTagLabel(raw)
		if !valid {
			return nil, Fail("INVALID_TAG", "Use a nonempty tag of at most 60 characters without control characters.")
		}
		key := memoryTagKey(label)
		if !seen[key] {
			seen[key] = true
			tags = append(tags, label)
		}
	}
	return tags, nil
}

func memoryTagFilter(raw string) (string, error) {
	if raw == "" {
		return "", nil
	}
	label, valid := memoryTagLabel(raw)
	if !valid {
		return "", Fail("INVALID_QUERY", "Use a nonempty tag of at most 60 characters without control characters.")
	}
	return memoryTagKey(label), nil
}
