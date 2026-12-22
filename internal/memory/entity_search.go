package memory

import (
	"context"
	"encoding/json"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// EntitySearchPage adds presentation metadata for the browser sidebar only.
// EntityQuery and the MCP search contract remain unchanged.
type EntitySearchPage struct {
	EntityPage
	CreationDates map[string]string `json:"creation_dates,omitempty"`
}

func (s *SQLite) EntitySearch(ctx context.Context, owner string, q EntityQuery, order string) (EntitySearchPage, error) {
	return s.entities(ctx, owner, q, order, true)
}

func entitySearchNames(name string, aliases []string, given GivenNames, family string) []string {
	names := append(aliases, name, strings.TrimSpace(strings.Join(given, " ")+" "+family))
	for _, first := range given {
		names = append(names, first, strings.TrimSpace(first+" "+family))
	}
	return names
}

// First rank needing a spelling correction, always after direct matches. Terms
// close to a whole word rank 5, those only close to its beginning rank 6.
const entityApproximateRank = 5

// Letters without a canonical decomposition, which domainFold leaves untouched.
var entitySearchLetters = strings.NewReplacer("œ", "oe", "æ", "ae", "ß", "ss", "ø", "o", "ł", "l")

func entitySearchFold(s string) string { return entitySearchLetters.Replace(domainFold(s)) }

// Lower ranks are stronger matches. Zero excludes the entity.
func entitySearchRank(name, rawAliases, rawGiven, family, query string) (int, error) {
	needle := entitySearchFold(query)
	if needle == "" {
		return 0, nil
	}
	var aliases []string
	var given GivenNames
	if err := json.Unmarshal([]byte(rawAliases), &aliases); err != nil {
		return 0, err
	}
	if err := given.Scan(rawGiven); err != nil {
		return 0, err
	}
	terms := domainWords(needle)
	best := 0
	for _, candidate := range entitySearchNames(name, aliases, given, family) {
		folded := entitySearchFold(candidate)
		words := domainWords(folded)
		switch {
		case folded == needle:
			return 1, nil
		case strings.HasPrefix(folded, needle):
			best = 2
		case (best == 0 || best > 3) && matchesEntityWords(terms, words, strings.HasPrefix):
			best = 3
		case (best == 0 || best > 4) && len(terms) == 1 && utf8.RuneCountInString(needle) >= 3 && strings.Contains(folded, needle):
			best = 4
		case (best == 0 || best > entityApproximateRank) && matchesEntityWords(terms, joinedEntityWords(words), approximateEntityWord):
			best = entityApproximateRank
		case best == 0 && matchesEntityWords(terms, joinedEntityWords(words), approximateEntityPrefix):
			best = entityApproximateRank + 1
		}
	}
	return best, nil
}

func matchesEntityWords(terms, words []string, match func(word, term string) bool) bool {
	if len(terms) == 0 {
		return false
	}
	for _, term := range terms {
		matched := false
		for _, word := range words {
			if match(word, term) {
				matched = true
				break
			}
		}
		if !matched {
			return false
		}
	}
	return true
}

// joinedEntityWords also offers neighbouring words written as one, so that
// "jeanpierre" finds "Jean-Pierre".
func joinedEntityWords(words []string) []string {
	joined := append([]string{}, words...)
	for i := 1; i < len(words); i++ {
		joined = append(joined, words[i-1]+words[i])
	}
	return joined
}

func approximateEntityWord(word, term string) bool { return closeToEntityWord(word, term, true) }

func approximateEntityPrefix(word, term string) bool { return closeToEntityWord(word, term, false) }

// closeToEntityWord accepts a term found inside the word, or a few typing errors
// in the whole word or, while it is still being typed, in its beginning. Short terms and numbers are never corrected: too many
// unrelated names or dates are one character away.
func closeToEntityWord(word, term string, whole bool) bool {
	if strings.HasPrefix(word, term) {
		return true
	}
	a, b := []rune(term), []rune(word)
	if len(a) >= 3 && strings.Contains(word, term) {
		return true
	}
	if len(a) < 4 || strings.ContainsFunc(term, unicode.IsNumber) {
		return false
	}
	if len(a) < 6 && a[0] != b[0] {
		return false
	}
	allowed := 1
	if len(a) >= 8 {
		allowed = 2
	}
	distances := prefixDistances(a, b[:min(len(b), len(a)+allowed)])
	if whole {
		return len(b) <= len(a)+allowed && distances[len(b)] <= allowed
	}
	return slices.Min(distances) <= allowed
}

// prefixDistances counts, for each length of the start of word, the insertions,
// deletions, substitutions and swaps of adjacent letters that turn term into it.
func prefixDistances(term, word []rune) []int {
	var before []int
	previous := make([]int, len(word)+1)
	for j := range previous {
		previous[j] = j
	}
	for i := 1; i <= len(term); i++ {
		current := make([]int, len(word)+1)
		current[0] = i
		for j := 1; j <= len(word); j++ {
			cost := 1
			if term[i-1] == word[j-1] {
				cost = 0
			}
			current[j] = min(previous[j]+1, current[j-1]+1, previous[j-1]+cost)
			if i > 1 && j > 1 && term[i-1] == word[j-2] && term[i-2] == word[j-1] {
				current[j] = min(current[j], before[j-2]+1)
			}
		}
		before, previous = previous, current
	}
	return previous
}
