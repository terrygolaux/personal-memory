package memory

// Batch content contains business data only. Request keys belong to the whole
// transaction; sources may inherit the request's evidence/correction statement.
type AssertionContent struct {
	Properties  map[string]any `json:"properties,omitempty" jsonschema:"Scalar values for properties declared on the registered relation/attribute type. Omit unknown values; never invent them. Complete replacements replace the entire property map."`
	Kind        string         `json:"kind"`
	Type        string         `json:"type"`
	SubjectID   string         `json:"subject_id"`
	ObjectID    string         `json:"object_id,omitempty"`
	Value       any            `json:"value,omitempty"`
	ContextID   string         `json:"context_id,omitempty"`
	PeriodLabel string         `json:"period_label,omitempty"`
	ValidFrom   string         `json:"valid_from,omitempty"`
	ValidTo     string         `json:"valid_to,omitempty"`
	Source      *Source        `json:"source,omitempty" jsonschema:"Exact factual evidence. Creation inherits the batch source when omitted; an update preserves recorded evidence unless an explicit replacement is supplied. The batch source separately supports the correction."`
}

func (c AssertionContent) write(key string, source Source) AssertionWrite {
	if c.Source != nil {
		source = *c.Source
	}
	return AssertionWrite{RequestKey: key, Kind: c.Kind, Type: c.Type, SubjectID: c.SubjectID, ObjectID: c.ObjectID, Value: c.Value, Properties: c.Properties, ContextID: c.ContextID, PeriodLabel: c.PeriodLabel, ValidFrom: c.ValidFrom, ValidTo: c.ValidTo, Source: source}
}

type EntityReference struct {
	ID   string `json:"id"`
	Role string `json:"role,omitempty"`
	Name string `json:"name,omitempty"`
	Kind string `json:"kind,omitempty"`
}
type MemoryContent struct {
	Text       string            `json:"text"`
	OccurredAt string            `json:"occurred_at,omitempty" jsonschema:"Date of the memory: required for kind=event, optional for facts and decisions, separate from valid_from/valid_to. Absolute YYYY, YYYY-MM, YYYY-MM-DD, or RFC3339 with timezone, preserving actual precision. Never infer it from validity or recording time. No relative dates or date ranges. For a multi-day event use its known start and retain the full dates/duration in text; omit valid_from and valid_to."`
	ValidFrom  string            `json:"valid_from,omitempty" jsonschema:"Optional validity start for kind=fact or decision only; never use for an event. Absolute YYYY, YYYY-MM, YYYY-MM-DD, or RFC3339 with timezone. Omit when unknown; do not invent a date."`
	ValidTo    string            `json:"valid_to,omitempty" jsonschema:"Optional validity end for kind=fact or decision only; never use for an event. Absolute YYYY, YYYY-MM, YYYY-MM-DD, or RFC3339 with timezone. Omit when unknown; do not invent a date."`
	Entities   []EntityReference `json:"entities,omitempty"`
	Tags       *[]string         `json:"tags,omitempty" jsonschema:"Up to 12 tags of 60 characters each. On update, omit to preserve tags or supply an empty list to clear them."`
	Source     *Source           `json:"source,omitempty" jsonschema:"Exact factual evidence. Creation inherits the batch source when omitted; an update preserves recorded evidence unless an explicit replacement is supplied. The batch source separately supports the correction."`
}

func (c MemoryContent) write(key string, source Source) Write {
	if c.Source != nil {
		source = *c.Source
	}
	out := Write{RequestKey: key, Text: c.Text, OccurredAt: c.OccurredAt, ValidFrom: c.ValidFrom, ValidTo: c.ValidTo, Source: source}
	if c.Tags != nil {
		out.Tags = *c.Tags
	}
	for _, e := range c.Entities {
		out.Entities = append(out.Entities, Entity{ID: e.ID, Name: e.Name, Kind: e.Kind, Role: e.Role})
	}
	return out
}
