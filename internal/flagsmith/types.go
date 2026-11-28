package flagsmith

import (
	"strconv"
)

// Project is a Flagsmith project. Features and segments belong to a project;
// flag states belong to an environment within it.
type Project struct {
	ID           int    `json:"id"`
	Name         string `json:"name"`
	Organisation int    `json:"organisation"`
}

// Environment is one copy of a project's flags (Development, Production…).
// APIKey is the client-side environment key, which is also how the Admin API
// addresses an environment.
type Environment struct {
	ID      int    `json:"id"`
	Name    string `json:"name"`
	APIKey  string `json:"api_key"`
	Project int    `json:"project"`
}

// Feature is a project-level feature definition.
type Feature struct {
	ID                  int        `json:"id"`
	Name                string     `json:"name"`
	Type                string     `json:"type"` // STANDARD or MULTIVARIATE
	Description         *string    `json:"description"`
	IsArchived          bool       `json:"is_archived"`
	MultivariateOptions []MVOption `json:"multivariate_options"`
}

// IsMultivariate reports whether the feature has A/B variants.
func (f Feature) IsMultivariate() bool {
	return f.Type == "MULTIVARIATE" || len(f.MultivariateOptions) > 0
}

// MVOption is one variant of a multivariate feature.
type MVOption struct {
	ID           int     `json:"id"`
	Type         string  `json:"type"` // unicode, int or bool
	StringValue  *string `json:"string_value"`
	IntegerValue *int64  `json:"integer_value"`
	BooleanValue *bool   `json:"boolean_value"`
	Key          *string `json:"key"`
}

// Label is a stable, human-readable name for the variant: its key when set,
// otherwise its value.
func (o MVOption) Label() string {
	if o.Key != nil && *o.Key != "" {
		return *o.Key
	}
	switch {
	case o.StringValue != nil:
		return *o.StringValue
	case o.IntegerValue != nil:
		return strconv.FormatInt(*o.IntegerValue, 10)
	case o.BooleanValue != nil:
		return strconv.FormatBool(*o.BooleanValue)
	}
	return "variant-" + strconv.Itoa(o.ID)
}

// Segment is a project-level group of identities. Feature-specific segments
// carry the id of the feature they are scoped to.
type Segment struct {
	ID      int    `json:"id"`
	Name    string `json:"name"`
	Feature *int   `json:"feature"`
}

// ---------------------------------------------------------------------------
// Flag: the shape of GET/PUT /api/__future__/environments/{key}/features/{id}/
// ---------------------------------------------------------------------------

// FlagValue is a typed flag value. Type is "string", "integer" or "boolean";
// Value is always transported as a string.
type FlagValue struct {
	Type  string `json:"type"`
	Value string `json:"value"`
}

// Variant is the weight (0–100) a multivariate option is served with.
type Variant struct {
	ID     int     `json:"id"`
	Weight float64 `json:"weight"`
}

// FlagState is what a flag serves: enabled, value and variant weights.
// Variants must be omitted (not empty) for non-multivariate features, which
// is why the field is omitempty. Value is a pointer so nil encodes as an
// explicit null ("no value").
type FlagState struct {
	Enabled  bool       `json:"enabled"`
	Value    *FlagValue `json:"value"`
	Variants []Variant  `json:"variants,omitempty"`
}

// SegmentRef points at a segment by id.
type SegmentRef struct {
	ID int `json:"id"`
}

// SegmentOverride is what a flag serves to one segment. Lower priority wins.
type SegmentOverride struct {
	Segment  SegmentRef `json:"segment"`
	Priority int        `json:"priority"`
	FlagState
}

// Flag is a feature's complete configuration in one environment.
type Flag struct {
	EnvironmentDefault FlagState         `json:"environment_default"`
	SegmentOverrides   []SegmentOverride `json:"segment_overrides"`
}

// ---------------------------------------------------------------------------
// Experiment: an A/B test run with Flagsmith Experimentation
// ---------------------------------------------------------------------------

// Experiment statuses.
const (
	ExperimentCreated   = "created"
	ExperimentRunning   = "running"
	ExperimentPaused    = "paused"
	ExperimentCompleted = "completed"
)

// ExperimentFeature is the feature an experiment tests.
type ExperimentFeature struct {
	ID   int    `json:"id"`
	Name string `json:"name"`
}

// Experiment is an A/B test on one multivariate feature in one environment.
// Until it is completed, Flagsmith manages that flag's split there: it moves
// the variant weights into an override on a hidden "rollout" segment.
type Experiment struct {
	ID      int               `json:"id"`
	Name    string            `json:"name"`
	Status  string            `json:"status"`
	Feature ExperimentFeature `json:"feature"`
}

// Active reports whether the experiment still manages its flag.
func (e Experiment) Active() bool { return e.Status != ExperimentCompleted }
