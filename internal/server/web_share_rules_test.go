package server

import (
	"slices"
	"strings"
	"testing"

	"personal-memory/internal/memory"
)

func TestFamilyShareSettingsAreStrict(t *testing.T) {
	root, partner := memory.UUID(), memory.UUID()
	valid := func() familyShareSettings {
		return familyShareSettings{Root: root, Generations: 2, Filters: map[string]bool{"ancestors": true, "partners": true, "siblings": true, "children": true}}
	}
	branches := func(id string, grant familyBranchGrant) *map[string]familyBranchGrant {
		return &map[string]familyBranchGrant{id: grant}
	}
	for name, change := range map[string]func(*familyShareSettings){
		"minimal": func(*familyShareSettings) {},
		"scope":   func(s *familyShareSettings) { s.ScopeDepth = 3 },
		"dates":   func(s *familyShareSettings) { s.Fields.Birth, s.Fields.Death = "year", "hidden" },
		"partner branch": func(s *familyShareSettings) {
			s.PartnerBranches = branches(partner, familyBranchGrant{Ancestors: true})
		},
		"opened relatives": func(s *familyShareSettings) { s.Opened = []string{"partners:" + partner} },
	} {
		s := valid()
		if change(&s); !validFamilyShare(s) {
			t.Error("valid settings refused:", name)
		}
	}
	for name, change := range map[string]func(*familyShareSettings){
		"negative scope":  func(s *familyShareSettings) { s.ScopeDepth = -1 },
		"excessive scope": func(s *familyShareSettings) { s.ScopeDepth = 4 },
		"two scope policies": func(s *familyShareSettings) {
			s.ScopeDepth, s.PartnerBranches = 1, branches(partner, familyBranchGrant{Ancestors: true})
		},
		"unverified root":      func(s *familyShareSettings) { s.Root = "Fictional name" },
		"no generation":        func(s *familyShareSettings) { s.Generations = 0 },
		"too many generations": func(s *familyShareSettings) { s.Generations = 4 },
		"unknown birth mode":   func(s *familyShareSettings) { s.Fields.Birth = "month" },
		"unknown death mode":   func(s *familyShareSettings) { s.Fields.Death = "exact" },
		"unknown density":      func(s *familyShareSettings) { s.Fields.Density = "huge" },
		"invalid expanded":     func(s *familyShareSettings) { s.Expanded = []string{"x"} },
		"invalid collapsed":    func(s *familyShareSettings) { s.Collapsed = []string{"x"} },
		"missing filter":       func(s *familyShareSettings) { delete(s.Filters, "children") },
		"unknown filter":       func(s *familyShareSettings) { delete(s.Filters, "children"); s.Filters["friends"] = true },
		"full branches alone":  func(s *familyShareSettings) { s.FullPartnerBranches = true },
		"branches of hidden partners": func(s *familyShareSettings) {
			s.Filters["partners"], s.PartnerBranches = false, branches(partner, familyBranchGrant{Ancestors: true})
		},
		"branch of the root": func(s *familyShareSettings) { s.PartnerBranches = branches(root, familyBranchGrant{Ancestors: true}) },
		"unverified branch":  func(s *familyShareSettings) { s.PartnerBranches = branches("x", familyBranchGrant{Descendants: true}) },
		"empty branch grant": func(s *familyShareSettings) { s.PartnerBranches = branches(partner, familyBranchGrant{}) },
		"folded ancestors":   func(s *familyShareSettings) { s.Folded = []string{"ancestors"} },
		"opened ancestors":   func(s *familyShareSettings) { s.Opened = []string{"ancestors:" + partner} },
		"opened without ID":  func(s *familyShareSettings) { s.Opened = []string{"partners"} },
	} {
		s := valid()
		if change(&s); validFamilyShare(s) {
			t.Error("invalid settings accepted:", name)
		}
	}
}

func TestSharedAttributesNeverExceedTheChosenPrecision(t *testing.T) {
	no := false
	for _, tc := range []struct {
		name, kind string
		value      any
		fields     familyShareFields
		want       string
		shared     bool
	}{
		{"recorded birth", "birth_date", "1990-04-12", familyShareFields{Birth: "recorded"}, "1990-04-12", true},
		{"birth year", "birth_date", " 1990-04-12 ", familyShareFields{Birth: "year"}, "1990", true},
		{"unreadable year", "birth_date", "vers 1990", familyShareFields{Birth: "year"}, "", false},
		{"impossible year", "birth_date", "1990-13", familyShareFields{Birth: "year"}, "", false},
		{"hidden birth", "birth_date", "1990", familyShareFields{Birth: "hidden"}, "", false},
		{"hidden death", "death_date", "2020", familyShareFields{Birth: "recorded", Death: "hidden"}, "", false},
		{"hidden birth name", "birth_name", "Exemple", familyShareFields{BirthName: &no}, "", false},
		{"unrelated attribute", "PRIVATE_NOTE", "Secret fictif", familyShareFields{}, "", false},
		{"unexpected type", "birth_date", 1990, familyShareFields{Birth: "recorded"}, "", false},
	} {
		fact, shared := projectFamilyAttribute(memory.Assertion{ID: "a", Kind: "attribute", Type: tc.kind, SubjectID: "p", Value: tc.value}, "p", tc.fields)
		if shared != tc.shared || fact.Value != tc.want {
			t.Errorf("%s: %+v %v", tc.name, fact, shared)
		}
	}
	if _, shared := projectFamilyAttribute(memory.Assertion{Kind: "attribute", Type: "birth_date", SubjectID: "other", Value: "1990"}, "p", familyShareFields{}); shared {
		t.Error("attribute of another person shared")
	}
}

// Siblings are ordered only when their recorded precision proves the order.
func TestSharedBirthOrderDoesNotInventAnOrder(t *testing.T) {
	births := map[string][]string{
		"year1990": {"1990"}, "month1990": {"1990-05"}, "day1990": {"1990-06-01"},
		"year1991": {"1991"}, "contradictory": {"1980", "1981"}, "unknown": nil, "unreadable": {"vers 1970"},
	}
	scope := &familyScope{profiles: map[string][]memory.Assertion{}}
	links := map[string]memory.Assertion{"union": {Type: "EST_MARIE_AVEC", SubjectID: "parent", ObjectID: "year1990"}}
	for id, dates := range births {
		links[id] = memory.Assertion{Type: "EST_PARENT_DE", SubjectID: "parent", ObjectID: id}
		for _, date := range dates {
			scope.profiles[id] = append(scope.profiles[id], memory.Assertion{Type: "birth_date", SubjectID: id, Value: date})
		}
	}
	got := scope.birthOrder(links)
	want := map[string][]string{"year1990": {"year1991"}, "month1990": {"day1990", "year1991"}, "day1990": {"year1991"}}
	if len(got) != len(want) {
		t.Fatal("birth order", got)
	}
	for id, after := range want {
		if !slices.Equal(got[id], after) {
			t.Fatal("birth order", id, got)
		}
	}
}

func TestGiftContextNameKeepsValidText(t *testing.T) {
	if got := giftContextName("  Cadeau fictif "); got != "Cadeau fictif" {
		t.Fatalf("%q", got)
	}
	// 157 falls inside a two-byte character: it must not be split.
	for _, name := range []string{strings.Repeat("é", 100), "a" + strings.Repeat("é", 100)} {
		got := giftContextName(name)
		if len(got) > 160 || !strings.HasSuffix(got, "…") || !strings.HasPrefix(name, strings.TrimSuffix(got, "…")) || strings.ContainsRune(got, '\uFFFD') {
			t.Fatalf("%d %q", len(got), got)
		}
	}
}
