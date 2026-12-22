package memory

import "strings"

type PlannedAction struct {
	GivenNames      *GivenNames `json:"given_names,omitempty" jsonschema:"Ordered given names. One complete given name per entry, including spaces or hyphens; the first is used for the daily name."`
	FamilyName      *string     `json:"family_name,omitempty"`
	Kind            string      `json:"kind,omitempty"`
	Endpoint        string      `json:"endpoint,omitempty"`
	EntityID        string      `json:"entity_id,omitempty"`
	ExpectedVersion int64       `json:"expected_version,omitempty"`
	Action          string      `json:"action"`
	ID              string      `json:"id,omitempty"`
	Ref             string      `json:"ref,omitempty"`
	Category        string      `json:"category,omitempty"`
	Name            string      `json:"name,omitempty"`
	TargetID        string      `json:"target_id,omitempty"`
	TargetType      string      `json:"target_type,omitempty"`
	Cascade         bool        `json:"cascade,omitempty"`
	DetachMemories  bool        `json:"detach_memories,omitempty"`
}
type GraphPreview struct {
	PlanID     string          `json:"plan_id"`
	ExpiresAt  string          `json:"expires_at"`
	Revision   int64           `json:"revision"`
	Actions    []PlannedAction `json:"actions"`
	Impact     GraphImpact     `json:"impact"`
	NextOffset int             `json:"next_offset,omitempty"`
}

func boundedImpact(impact GraphImpact, offset, limit int) (GraphImpact, int) {
	if offset < 0 {
		offset = 0
	}
	if limit < 1 {
		limit = 10
	}
	all := impact.Effects
	impact.Effects = nil
	used, next := 0, 0
	for i := offset; i < len(all); i++ {
		if len(impact.Effects) >= limit || used+len(JSON(all[i])) > 24000 {
			next = i
			break
		}
		impact.Effects = append(impact.Effects, all[i])
		used += len(JSON(all[i]))
	}
	impact.EffectsTruncated = offset > 0 || next > 0
	return impact, next
}
func PreviewPlan(p GraphPlan, q PlanQuery) GraphPreview {
	if q.Limit == 0 {
		q.Limit = 10
	}
	out := GraphPreview{PlanID: p.PlanID, ExpiresAt: p.ExpiresAt, Revision: p.Revision, Actions: []PlannedAction{}}
	for _, c := range p.ChangeSet.Changes {
		out.Actions = append(out.Actions, PlannedAction{GivenNames: c.GivenNames, FamilyName: c.FamilyName, Kind: c.Kind, Endpoint: c.Endpoint, EntityID: c.EntityID, ExpectedVersion: c.ExpectedVersion, Action: c.Action, ID: c.ID, Ref: c.Ref, Category: c.Category, Name: c.Name, TargetID: c.TargetID, TargetType: c.TargetType, Cascade: c.Cascade, DetachMemories: c.DetachMemories})
	}
	out.Impact, out.NextOffset = boundedImpact(p.Impact, q.Offset, q.Limit)
	return out
}
func boundedApplied(revision int64, impact GraphImpact) GraphApplied {
	// A permanent operation must not retain deleted values in its replay receipt.
	// Detailed before/after evidence belongs to the pre-application preview only.
	if impact.Permanent {
		impact.Effects = nil
		impact.Affected = []string{}
		impact.EffectsTruncated = false
		impact.AffectedTruncated = false
		return GraphApplied{Revision: revision, Impact: impact}
	}
	impact, _ = boundedImpact(impact, 0, 10)
	return GraphApplied{Revision: revision, Impact: impact}
}
func truncateValue(v any) (any, bool) {
	if text, ok := v.(string); ok && len([]rune(text)) > 120 {
		return string([]rune(text)[:120]) + "…", true
	}
	return v, false
}
func validPlanQuery(q PlanQuery) bool {
	return ValidID(q.PlanID) && q.Offset >= 0 && (q.Limit == 0 || q.Limit >= 1 && q.Limit <= 50) && !strings.Contains(q.PlanID, "$")
}
