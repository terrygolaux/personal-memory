package server

import (
	"context"
	"encoding/json"
	"personal-memory/internal/memory"
	"slices"
	"strings"
	"time"

	"golang.org/x/text/collate"
	"golang.org/x/text/language"
)

type familyShareFields struct {
	Birth      string `json:"birth,omitempty"`
	Death      string `json:"death,omitempty"`
	Density    string `json:"density,omitempty"`
	BirthName  *bool  `json:"birthName,omitempty"`
	OtherGiven *bool  `json:"otherGiven,omitempty"`
	BirthPlace bool   `json:"birthPlace,omitempty"`
	DeathPlace bool   `json:"deathPlace,omitempty"`
}

type familyBranchGrant struct {
	Ancestors   bool `json:"ancestors"`
	Descendants bool `json:"children"`
}

const familySharePolicyV1 = "family-v1"

type standardFamilyShareSettings struct {
	Policy string            `json:"policy"`
	Root   string            `json:"root"`
	Colors bool              `json:"colors"`
	Fields familyShareFields `json:"cardFields"`
}

type familyShareSettings struct {
	FullPartnerBranches bool                          `json:"fullPartnerBranches,omitempty"`
	PartnerBranches     *map[string]familyBranchGrant `json:"partnerBranches,omitempty"`
	ScopeDepth          int                           `json:"scopeDepth,omitempty"`
	LegacyScopeLinks    json.RawMessage               `json:"scopeLinks,omitempty"`
	Root                string                        `json:"root"`
	Filters             map[string]bool               `json:"filters"`
	Generations         int                           `json:"generations"`
	ExpandAll           bool                          `json:"expandAll"`
	Expanded            []string                      `json:"expanded"`
	Collapsed           []string                      `json:"collapsed"`
	Folded              []string                      `json:"foldedRelatives"`
	Opened              []string                      `json:"openedRelatives"`
	AllUnions           bool                          `json:"allUnions"`
	LegacyReading       bool                          `json:"reading,omitempty"`
	Colors              bool                          `json:"colors"`
	Fields              familyShareFields             `json:"cardFields"`
}

func (settings familyShareSettings) scoped() bool {
	return settings.ScopeDepth > 0 || settings.PartnerBranches != nil
}

func validFamilyShare(settings familyShareSettings) bool {
	fields := settings.Fields
	dateModes := []string{"", "recorded", "year", "hidden"}
	groups := []string{"ancestors", "partners", "siblings", "children"}
	if settings.ScopeDepth < 0 || settings.ScopeDepth > 3 ||
		settings.ScopeDepth > 0 && settings.PartnerBranches != nil ||
		!memory.ValidID(settings.Root) || settings.Generations < 1 || settings.Generations > 3 ||
		!slices.Contains(dateModes, fields.Birth) || !slices.Contains(dateModes, fields.Death) ||
		!slices.Contains([]string{"", "compact", "standard"}, fields.Density) ||
		!validShareIDs(settings.Expanded) || !validShareIDs(settings.Collapsed) || len(settings.Filters) != len(groups) {
		return false
	}
	for group := range settings.Filters {
		if !slices.Contains(groups, group) {
			return false
		}
	}
	if settings.FullPartnerBranches && (settings.PartnerBranches == nil ||
		!settings.Filters["ancestors"] || !settings.Filters["children"] ||
		!settings.Filters["siblings"] || !settings.Filters["partners"]) {
		return false
	}
	if settings.PartnerBranches != nil {
		for id, grant := range *settings.PartnerBranches {
			if !settings.Filters["partners"] || !memory.ValidID(id) || id == settings.Root ||
				!(grant.Ancestors || grant.Descendants) {
				return false
			}
		}
	}
	for _, group := range settings.Folded {
		if group != "children" && group != "siblings" {
			return false
		}
	}
	for _, key := range settings.Opened {
		group, id, found := strings.Cut(key, ":")
		if !found || !memory.ValidID(id) || !slices.Contains(groups[1:], group) {
			return false
		}
	}
	return true
}

type sharedFamily struct {
	People        map[string]shareIdentity `json:"people"`
	Places        map[string]string        `json:"places,omitempty"`
	Facts         []shareFact              `json:"facts"`
	BirthPrecedes map[string][]string      `json:"birth_precedes,omitempty"`
}

type familyScopeNode struct {
	id, lineageChild string
	level            int
	cycle            bool
}

type familyScope struct {
	ctx      context.Context
	reader   memory.FamilyReader
	owner    string
	today    string
	people   map[string]memory.Entity
	places   map[string]string
	profiles map[string][]memory.Assertion
	current  map[string]bool
}

func (scope *familyScope) read(id string) ([]memory.Assertion, error) {
	if facts, ok := scope.profiles[id]; ok {
		return facts, nil
	}
	facts := []memory.Assertion{}
	for after := ""; ; {
		page, err := scope.reader.FamilyPage(scope.ctx, scope.owner, id, after)
		if err != nil {
			return nil, err
		}
		scope.people[id] = page.Entity
		for _, entity := range page.RelatedEntities {
			switch entity.Kind {
			case "person":
				scope.people[entity.ID] = entity
			case "place":
				scope.places[entity.ID] = entity.Name
			}
		}
		facts = append(facts, page.Assertions...)
		if page.NextCursor == "" {
			scope.profiles[id] = facts
			return facts, nil
		}
		if page.NextCursor <= after {
			return nil, memory.Fail("UNAVAILABLE", "Family pagination did not advance.")
		}
		after = page.NextCursor
	}
}

func compareFamilyShareDates(first, second string) int {
	if first == "" || second == "" {
		return 0
	}
	precision := min(len(first), len(second))
	return strings.Compare(first[:precision], second[:precision])
}

func sharedDate(value string) (time.Time, string, bool) {
	for _, layout := range []string{"2006", "2006-01", "2006-01-02"} {
		if len(value) == len(layout) {
			parsed, err := time.Parse(layout, value)
			return parsed, layout, err == nil && parsed.Year() > 0
		}
	}
	return time.Time{}, "", false
}

func (scope *familyScope) deceased(id string) (bool, error) {
	facts, err := scope.read(id)
	if err != nil {
		return false, err
	}
	for _, a := range facts {
		if value, ok := a.Value.(string); ok && a.Type == "death_date" && a.SubjectID == id {
			if _, _, valid := sharedDate(value); valid && compareFamilyShareDates(value, scope.today) <= 0 {
				return true, nil
			}
		}
	}
	return false, nil
}

func (scope *familyScope) currentUnion(a memory.Assertion) (bool, error) {
	if current, ok := scope.current[a.ID]; ok {
		return current, nil
	}
	scope.current[a.ID] = false
	status, _ := a.Properties["validity_status"].(string)
	if a.Type == "EST_DIVORCE_DE" || slices.Contains([]string{"ended", "former", "unknown"}, status) ||
		compareFamilyShareDates(a.ValidTo, scope.today) < 0 || compareFamilyShareDates(a.ValidFrom, scope.today) > 0 {
		return false, nil
	}
	for _, id := range []string{a.SubjectID, a.ObjectID} {
		deceased, err := scope.deceased(id)
		if err != nil || deceased {
			return false, err
		}
	}
	if status != "ongoing" || a.ValidFrom != "" {
		for _, other := range scope.profiles[a.SubjectID] {
			samePair := other.SubjectID == a.SubjectID && other.ObjectID == a.ObjectID ||
				other.SubjectID == a.ObjectID && other.ObjectID == a.SubjectID
			if samePair && other.Type == "EST_DIVORCE_DE" && compareFamilyShareDates(other.ValidFrom, scope.today) <= 0 &&
				compareFamilyShareDates(a.ValidFrom, other.ValidFrom) <= 0 {
				return false, nil
			}
		}
	}
	current := status == "ongoing" || a.Type != "A_CONCLU_PACS_AVEC" || a.ValidFrom != "" && a.ValidTo != ""
	scope.current[a.ID] = current
	return current, nil
}

func shareFamilyPeer(a memory.Assertion, id, group string) string {
	if a.Kind != "relation" || memory.FamilyRelationGroup(a.Type) != group || a.SubjectID == a.ObjectID {
		return ""
	}
	if a.SubjectID == id {
		return a.ObjectID
	}
	if group != "children" && a.ObjectID == id {
		return a.SubjectID
	}
	return ""
}

// First resolve ancestry occurrences, then the open relative branches in the
// same generation order as the diagram. A known identity at another generation
// cannot be used to step outside a selected branch.
func (scope *familyScope) resolve(settings familyShareSettings) (map[string]map[int]bool, map[string]memory.Assertion, error) {
	nodes := []familyScopeNode{}
	visible := map[string]map[int]bool{}
	selected := map[string]memory.Assertion{}
	targets := map[string]bool{}
	collator := collate.New(language.French)
	order := func(ids []string) []string {
		slices.SortFunc(ids, func(a, b string) int {
			if cmp := collator.CompareString(scope.people[a].Name, scope.people[b].Name); cmp != 0 {
				return cmp
			}
			return strings.Compare(a, b)
		})
		return slices.Compact(ids)
	}
	add := func(node familyScopeNode) {
		nodes = append(nodes, node)
		if visible[node.id] == nil {
			visible[node.id] = map[int]bool{}
		}
		if !node.cycle {
			visible[node.id][node.level] = true
		}
	}
	var ancestors func(string, string, int, int, []string) error
	ancestors = func(id, child string, level, remaining int, path []string) error {
		if err := scope.ctx.Err(); err != nil {
			return err
		}
		cycle := slices.Contains(path, id)
		add(familyScopeNode{id, child, level, cycle})
		if cycle || !settings.Filters["ancestors"] || slices.Contains(settings.Collapsed, id) ||
			remaining <= 0 && !settings.ExpandAll && !slices.Contains(settings.Expanded, id) {
			return nil
		}
		profile, err := scope.read(id)
		if err != nil {
			return err
		}
		parents := []string{}
		for _, a := range profile {
			if a.Kind == "relation" && memory.FamilyRelationGroup(a.Type) == "children" && a.ObjectID == id && a.SubjectID != id && scope.people[a.SubjectID].ID != "" {
				parents = append(parents, a.SubjectID)
				selected[a.ID] = a
			}
		}
		parents = order(parents)
		if len(parents) == 2 {
			first, err := scope.sex(parents[0])
			if err != nil {
				return err
			}
			second, err := scope.sex(parents[1])
			if err != nil {
				return err
			}
			if first == "female" && second == "male" {
				parents[0], parents[1] = parents[1], parents[0]
			}
		}
		for _, parent := range parents {
			if err := ancestors(parent, id, level-1, remaining-1, append(path, id)); err != nil {
				return err
			}
		}
		return nil
	}
	if err := ancestors(settings.Root, "", 0, settings.Generations, nil); err != nil {
		return nil, nil, err
	}
	for index := 0; index < len(nodes); index++ {
		if err := scope.ctx.Err(); err != nil {
			return nil, nil, err
		}
		node := nodes[index]
		if node.cycle {
			continue
		}
		profile, err := scope.read(node.id)
		if err != nil {
			return nil, nil, err
		}
		for _, group := range []string{"partners", "children", "siblings"} {
			open := settings.Filters[group] && !slices.Contains(settings.Folded, group)
			if index != 0 {
				open = (group == "partners" || settings.Filters[group]) && slices.Contains(settings.Opened, group+":"+node.id)
			}
			if !open {
				continue
			}
			level := node.level
			if group == "children" {
				level++
			}
			ids := []string{}
			for _, a := range profile {
				peer := shareFamilyPeer(a, node.id, group)
				if peer == "" || scope.people[peer].ID == "" || group == "children" && peer == node.lineageChild ||
					len(visible[peer]) > 0 && !visible[peer][level] {
					continue
				}
				if group == "partners" && !settings.AllUnions {
					current, err := scope.currentUnion(a)
					if err != nil {
						return nil, nil, err
					}
					if !current {
						continue
					}
				}
				ids = append(ids, peer)
				selected[a.ID] = a
			}
			ids = order(ids)
			for _, peer := range ids {
				if len(visible[peer]) == 0 {
					add(familyScopeNode{id: peer, level: level})
				}
				if group == "children" || group == "siblings" && settings.Filters["ancestors"] {
					targets[peer] = true
				}
			}
			if group == "children" {
				coparents := []string{}
				for _, child := range ids {
					facts, err := scope.read(child)
					if err != nil {
						return nil, nil, err
					}
					for _, a := range facts {
						if a.Kind == "relation" && memory.FamilyRelationGroup(a.Type) == "children" && a.ObjectID == child &&
							a.SubjectID != child && scope.people[a.SubjectID].ID != "" && len(visible[a.SubjectID]) == 0 {
							coparents = append(coparents, a.SubjectID)
						}
					}
				}
				for _, parent := range order(coparents) {
					add(familyScopeNode{id: parent, level: node.level})
				}
			}
		}
	}
	for id, levels := range visible {
		for _, a := range scope.profiles[id] {
			if a.Kind != "relation" || a.SubjectID != id || a.SubjectID == a.ObjectID {
				continue
			}
			for level := range levels {
				switch memory.FamilyRelationGroup(a.Type) {
				case "children":
					if targets[a.ObjectID] && visible[a.ObjectID][level+1] {
						selected[a.ID] = a
					}
				case "partners":
					if visible[a.ObjectID][level] {
						selected[a.ID] = a
					}
				}
			}
		}
	}
	return visible, selected, nil
}

// Each walk follows a single type and direction. In particular, descendants
// reached by a downward walk never become starting points for an upward walk.
func (scope *familyScope) resolveBranches(settings familyShareSettings, saved bool) (map[string]bool, map[string]memory.Assertion, error) {
	visible := map[string]bool{settings.Root: true}
	links := map[string]memory.Assertion{}
	walk := func(group string, seeds []string, recursive bool, stopAt map[string]bool) (map[string]bool, error) {
		reached := map[string]bool{}
		visited := map[string]bool{}
		queue := slices.Clone(seeds)
		for index := 0; index < len(queue); index++ {
			id := queue[index]
			if visited[id] || stopAt[id] {
				continue
			}
			visited[id] = true
			if err := scope.ctx.Err(); err != nil {
				return nil, err
			}
			profile, err := scope.read(id)
			if err != nil {
				return nil, err
			}
			for _, a := range profile {
				peer := shareFamilyPeer(a, id, group)
				if group == "ancestors" && a.Kind == "relation" && memory.FamilyRelationGroup(a.Type) == "children" &&
					a.ObjectID == id && a.SubjectID != id {
					peer = a.SubjectID
				}
				if peer == "" || scope.people[peer].ID == "" {
					continue
				}
				if group == "partners" && !settings.AllUnions {
					current, err := scope.currentUnion(a)
					if err != nil {
						return nil, err
					}
					if !current {
						continue
					}
				}
				links[a.ID] = a
				visible[peer] = true
				if !reached[peer] && recursive {
					queue = append(queue, peer)
				}
				reached[peer] = true
			}
		}
		return reached, nil
	}

	root := []string{settings.Root}
	if _, err := scope.read(settings.Root); err != nil {
		return nil, nil, err
	}
	var partners map[string]bool
	if settings.Filters["partners"] {
		var err error
		partners, err = walk("partners", root, false, nil)
		if err != nil {
			return nil, nil, err
		}
	}
	if settings.FullPartnerBranches {
		// Only unions of the original source can seed a partner's tree.
		clear(*settings.PartnerBranches)
		for id := range partners {
			(*settings.PartnerBranches)[id] = familyBranchGrant{Ancestors: true, Descendants: true}
		}
	}
	var ancestors, descendants []string
	if settings.Filters["ancestors"] {
		ancestors = append(ancestors, settings.Root)
	}
	if settings.Filters["children"] {
		descendants = append(descendants, settings.Root)
	}
	for id, grant := range *settings.PartnerBranches {
		if !partners[id] {
			if !saved {
				return nil, nil, invalidShare()
			}
			delete(*settings.PartnerBranches, id)
			continue
		}
		if grant.Ancestors {
			ancestors = append(ancestors, id)
		}
		if grant.Descendants {
			descendants = append(descendants, id)
		}
	}
	ancestorLine, err := walk("ancestors", ancestors, true, nil)
	if err != nil {
		return nil, nil, err
	}
	descendantLine, err := walk("children", descendants, true, nil)
	if err != nil {
		return nil, nil, err
	}
	if settings.Filters["siblings"] {
		collateral := make([]string, 0, len(ancestorLine))
		for id := range ancestorLine {
			// A cycle can bring the starting person back into the ancestor set.
			if id != settings.Root && !partners[id] {
				collateral = append(collateral, id)
			}
		}
		siblingSeeds := slices.Clone(collateral)
		if settings.FullPartnerBranches {
			for id := range partners {
				siblingSeeds = append(siblingSeeds, id)
			}
		}
		siblings, err := walk("siblings", siblingSeeds, false, nil)
		if err != nil {
			return nil, nil, err
		}
		for id := range siblings {
			collateral = append(collateral, id)
		}
		if settings.FullPartnerBranches {
			rootSiblings, err := walk("siblings", root, false, nil)
			if err != nil {
				return nil, nil, err
			}
			siblingIDs := make([]string, 0, len(rootSiblings))
			for id := range rootSiblings {
				collateral = append(collateral, id)
				siblingIDs = append(siblingIDs, id)
			}
			// Include the unions of the source's siblings without using
			// their partners as starting points for another family walk.
			if _, err := walk("partners", siblingIDs, false, nil); err != nil {
				return nil, nil, err
			}
		}
		// Side branches run down from ancestors and their siblings. Stop at
		// the source or a partner whose own descendants were left unchecked.
		stopAt := map[string]bool{settings.Root: !settings.Filters["children"]}
		for id := range partners {
			stopAt[id] = !(*settings.PartnerBranches)[id].Descendants
		}
		branchDescendants, err := walk("children", collateral, true, stopAt)
		if err != nil {
			return nil, nil, err
		}
		familyLine := []string{settings.Root}
		for id := range descendantLine {
			familyLine = append(familyLine, id)
		}
		for id := range branchDescendants {
			familyLine = append(familyLine, id)
		}
		if _, err := walk("siblings", familyLine, false, nil); err != nil {
			return nil, nil, err
		}
	}
	for id := range visible {
		if _, err := scope.read(id); err != nil {
			return nil, nil, err
		}
	}
	return visible, links, nil
}

// The shortest authorized path from the source determines each person's depth.
func (scope *familyScope) resolveBounded(settings familyShareSettings) (map[string]bool, map[string]memory.Assertion, error) {
	type step struct {
		id    string
		depth int
	}
	queue := []step{{id: settings.Root}}
	visible := map[string]bool{settings.Root: true}
	links := map[string]memory.Assertion{}
	for index := 0; index < len(queue); index++ {
		node := queue[index]
		profile, err := scope.read(node.id)
		if err != nil {
			return nil, nil, err
		}
		if node.depth == settings.ScopeDepth {
			continue
		}
		for _, a := range profile {
			group := memory.FamilyRelationGroup(a.Type)
			peer := shareFamilyPeer(a, node.id, group)
			if a.Kind == "relation" && group == "children" && a.ObjectID == node.id && a.SubjectID != node.id {
				group, peer = "ancestors", a.SubjectID
			}
			if !settings.Filters[group] || peer == "" || scope.people[peer].ID == "" {
				continue
			}
			if group == "partners" && !settings.AllUnions {
				current, err := scope.currentUnion(a)
				if err != nil {
					return nil, nil, err
				}
				if !current {
					continue
				}
			}
			links[a.ID] = a
			if !visible[peer] {
				visible[peer] = true
				queue = append(queue, step{id: peer, depth: node.depth + 1})
			}
		}
	}
	return visible, links, nil
}

func (scope *familyScope) sex(id string) (string, error) {
	facts, err := scope.read(id)
	var sex string
	for _, a := range facts {
		if a.Kind != "attribute" || a.Type != "sex" || a.SubjectID != id {
			continue
		}
		value, _ := a.Value.(string)
		switch strings.ToLower(strings.TrimSpace(value)) {
		case "m", "male", "masculin", "homme":
			value = "male"
		case "f", "female", "feminin", "féminin", "femme":
			value = "female"
		default:
			return "", err
		}
		if sex != "" && sex != value {
			return "", err
		}
		sex = value
	}
	return sex, err
}

func decodeFamilyShareSettings(share memory.GraphShare) (familyShareSettings, bool) {
	var version struct {
		Policy string `json:"policy"`
	}
	if err := json.Unmarshal(share.Settings, &version); err != nil {
		return familyShareSettings{}, false
	}
	var settings familyShareSettings
	switch version.Policy {
	case familySharePolicyV1:
		var standard standardFamilyShareSettings
		if !decodeShareSettings(share.Settings, &standard) {
			return settings, false
		}
		grants := map[string]familyBranchGrant{}
		settings = familyShareSettings{
			Root: standard.Root, Colors: standard.Colors, Fields: standard.Fields, Generations: 2,
			Filters:             map[string]bool{"ancestors": true, "children": true, "siblings": true, "partners": true},
			FullPartnerBranches: true, PartnerBranches: &grants,
		}
	case "":
		if !decodeShareSettings(share.Settings, &settings) || share.ID == "" && settings.LegacyScopeLinks != nil {
			return settings, false
		}
		// Old allowlists are accepted for decoding only. The saved rules
		// determine the current projection and the old list is never sent.
		settings.LegacyScopeLinks = nil
	default:
		return settings, false
	}
	return settings, validFamilyShare(settings)
}

func projectSharedFamily(ctx context.Context, store memory.Store, owner string, share memory.GraphShare) (sharedView, error) {
	settings, ok := decodeFamilyShareSettings(share)
	if !ok {
		return sharedView{}, invalidShare()
	}
	reader, ok := store.(memory.FamilyReader)
	if !ok {
		return sharedView{}, memory.Fail("UNAVAILABLE", "Shared family trees are unavailable.")
	}
	scope := familyScope{
		ctx: ctx, reader: reader, owner: owner, today: time.Now().UTC().Format(time.DateOnly),
		people: map[string]memory.Entity{}, places: map[string]string{}, profiles: map[string][]memory.Assertion{}, current: map[string]bool{},
	}
	var visible map[string]bool
	var links map[string]memory.Assertion
	var err error
	if settings.scoped() {
		if settings.PartnerBranches != nil {
			visible, links, err = scope.resolveBranches(settings, share.ID != "")
		} else {
			visible, links, err = scope.resolveBounded(settings)
			settings.Generations = settings.ScopeDepth
		}
		settings.ExpandAll = false
		settings.Expanded, settings.Collapsed = nil, nil
		settings.Folded, settings.Opened = nil, nil
	} else {
		var levels map[string]map[int]bool
		levels, links, err = scope.resolve(settings)
		visible = make(map[string]bool, len(levels))
		for id := range levels {
			visible[id] = true
		}
	}
	if err != nil {
		return sharedView{}, err
	}
	data, err := scope.project(visible, links, settings.Fields, settings.AllUnions)
	if err != nil {
		return sharedView{}, err
	}
	settings.Expanded = slices.DeleteFunc(settings.Expanded, func(id string) bool { return !visible[id] })
	settings.Collapsed = slices.DeleteFunc(settings.Collapsed, func(id string) bool { return !visible[id] })
	settings.Opened = slices.DeleteFunc(settings.Opened, func(key string) bool {
		_, id, _ := strings.Cut(key, ":")
		return !visible[id]
	})
	settings.LegacyReading = false
	return sharedView{Label: "Arbre de " + scope.people[settings.Root].Name, Settings: settings, Data: data}, nil
}

func (scope *familyScope) project(visible map[string]bool, links map[string]memory.Assertion, fields familyShareFields, allUnions bool) (sharedFamily, error) {
	data := sharedFamily{People: map[string]shareIdentity{}, Places: map[string]string{}, Facts: []shareFact{}}
	for id := range visible {
		p := scope.people[id]
		given := p.GivenNames
		if fields.OtherGiven != nil && !*fields.OtherGiven && len(given) > 1 {
			given = given[:1]
		}
		data.People[id] = shareIdentity{ID: id, Kind: p.Kind, Name: p.Name, GivenNames: given, FamilyName: p.FamilyName}
		for _, a := range scope.profiles[id] {
			if fact, ok := projectFamilyAttribute(a, id, fields); ok {
				data.Facts = append(data.Facts, fact)
			}
			if a.Kind != "relation" || a.SubjectID != id {
				continue
			}
			switch a.Type {
			case "EST_NE_DANS_COMMUNE":
				if !fields.BirthPlace {
					continue
				}
			case "EST_DECEDE_DANS_COMMUNE":
				if !fields.DeathPlace {
					continue
				}
			default:
				continue
			}
			if name := scope.places[a.ObjectID]; name != "" {
				data.Places[a.ObjectID] = name
				data.Facts = append(data.Facts, shareFact{ID: a.ID, Kind: a.Kind, Type: a.Type, SubjectID: id, ObjectID: a.ObjectID})
			}
		}
	}
	for _, a := range links {
		fact := shareFact{ID: a.ID, Kind: a.Kind, Type: a.Type, SubjectID: a.SubjectID, ObjectID: a.ObjectID}
		if memory.FamilyRelationGroup(a.Type) == "partners" {
			current, err := scope.currentUnion(a)
			if err != nil {
				return sharedFamily{}, err
			}
			if !allUnions && !current {
				continue
			}
			fact.Current = &current
			status, _ := a.Properties["validity_status"].(string)
			if status == "former" || status == "ended" || compareFamilyShareDates(a.ValidTo, scope.today) < 0 {
				status = "ended"
			}
			if status == "ended" || status == "ongoing" {
				fact.Properties = map[string]any{"validity_status": status}
			}
		}
		data.Facts = append(data.Facts, fact)
	}
	slices.SortFunc(data.Facts, func(a, b shareFact) int { return strings.Compare(a.ID, b.ID) })
	data.BirthPrecedes = scope.birthOrder(links)
	return data, nil
}

func projectFamilyAttribute(a memory.Assertion, id string, fields familyShareFields) (shareFact, bool) {
	value, ok := a.Value.(string)
	if !ok || a.Kind != "attribute" || a.SubjectID != id {
		return shareFact{}, false
	}
	var mode string
	switch a.Type {
	case "birth_date":
		mode = fields.Birth
	case "death_date":
		mode = fields.Death
	case "birth_name", "name_at_birth":
		if fields.BirthName != nil && !*fields.BirthName {
			return shareFact{}, false
		}
	case "sex":
	default:
		return shareFact{}, false
	}
	if mode == "hidden" {
		return shareFact{}, false
	}
	if mode == "year" {
		date, _, ok := sharedDate(strings.TrimSpace(value))
		if !ok {
			return shareFact{}, false
		}
		value = date.Format("2006")
	}
	return shareFact{ID: a.ID, Kind: a.Kind, Type: a.Type, SubjectID: id, Value: value}, true
}

// Birth order is needed to place siblings even with dates hidden. Only
// comparisons that affect a sibling group are sent, with no dates or precision.
func (scope *familyScope) birthOrder(links map[string]memory.Assertion) map[string][]string {
	type interval struct{ start, end time.Time }
	ranges := map[string]interval{}
	children := map[string]map[string]bool{}
	for _, link := range links {
		if memory.FamilyRelationGroup(link.Type) != "children" {
			continue
		}
		if children[link.SubjectID] == nil {
			children[link.SubjectID] = map[string]bool{}
		}
		id := link.ObjectID
		children[link.SubjectID][id] = true
		if _, ok := ranges[id]; ok {
			continue
		}
		values := map[string]bool{}
		for _, a := range scope.profiles[id] {
			if value, ok := a.Value.(string); ok && a.Type == "birth_date" && a.SubjectID == id && strings.TrimSpace(value) != "" {
				values[strings.TrimSpace(value)] = true
			}
		}
		ranges[id] = interval{}
		if len(values) != 1 {
			continue
		}
		for value := range values {
			if start, layout, ok := sharedDate(value); ok {
				end := start.AddDate(0, 0, 1)
				if layout == "2006" {
					end = start.AddDate(1, 0, 0)
				} else if layout == "2006-01" {
					end = start.AddDate(0, 1, 0)
				}
				ranges[id] = interval{start, end}
			}
		}
	}
	before := map[string][]string{}
	for _, group := range children {
		for a := range group {
			for b := range group {
				if !ranges[a].end.IsZero() && !ranges[b].start.IsZero() && !ranges[a].end.After(ranges[b].start) {
					before[a] = append(before[a], b)
				}
			}
		}
	}
	for id, ids := range before {
		slices.Sort(ids)
		before[id] = slices.Compact(ids)
	}
	return before
}
