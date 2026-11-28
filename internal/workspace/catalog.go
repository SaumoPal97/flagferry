package workspace

import (
	"fmt"
	"sort"
	"strings"

	"github.com/SaumoPal97/flagferry/internal/flagsmith"
	"github.com/SaumoPal97/flagferry/internal/model"
)

// Catalog maps between a project's ids and the names the model uses.
type Catalog struct {
	Project flagsmith.Project

	features     []flagsmith.Feature // non-archived, sorted by name
	featureByNm  map[string]flagsmith.Feature
	segmentName  map[int]string
	segmentsByNm map[string][]flagsmith.Segment
}

// NewCatalog indexes a project's features and segments.
func NewCatalog(project flagsmith.Project, features []flagsmith.Feature, segments []flagsmith.Segment) *Catalog {
	c := &Catalog{
		Project:      project,
		featureByNm:  map[string]flagsmith.Feature{},
		segmentName:  map[int]string{},
		segmentsByNm: map[string][]flagsmith.Segment{},
	}
	for _, f := range features {
		if f.IsArchived {
			continue
		}
		c.features = append(c.features, f)
		c.featureByNm[f.Name] = f
	}
	sort.Slice(c.features, func(i, j int) bool { return c.features[i].Name < c.features[j].Name })
	for _, s := range segments {
		c.segmentName[s.ID] = s.Name
		c.segmentsByNm[s.Name] = append(c.segmentsByNm[s.Name], s)
	}
	return c
}

// Features returns the project's live features sorted by name.
func (c *Catalog) Features() []flagsmith.Feature { return c.features }

// Feature looks a feature up by name.
func (c *Catalog) Feature(name string) (flagsmith.Feature, bool) {
	f, ok := c.featureByNm[name]
	return f, ok
}

// KnownSegment reports whether a segment id is one of the project's own
// segments. Flagsmith leaves the segments it manages itself, such as an
// experiment's rollout segment, out of the project's list.
func (c *Catalog) KnownSegment(id int) bool {
	_, ok := c.segmentName[id]
	return ok
}

// segmentID resolves a segment name for a feature. Project-wide segments and
// segments scoped to this feature qualify; anything else is ambiguous.
func (c *Catalog) segmentID(name string, featureID int) (int, error) {
	var ids []int
	for _, s := range c.segmentsByNm[name] {
		if s.Feature == nil || *s.Feature == featureID {
			ids = append(ids, s.ID)
		}
	}
	switch len(ids) {
	case 0:
		return 0, fmt.Errorf("segment %q does not exist in project %q", name, c.Project.Name)
	case 1:
		return ids[0], nil
	default:
		return 0, fmt.Errorf("segment name %q is ambiguous in project %q (ids %v) — rename one of them", name, c.Project.Name, ids)
	}
}

// ToModel converts an API flag into the name-based model.
func (c *Catalog) ToModel(feature flagsmith.Feature, f *flagsmith.Flag) *model.Flag {
	labels := map[int]string{}
	for _, o := range feature.MultivariateOptions {
		labels[o.ID] = o.Label()
	}
	state := func(s flagsmith.FlagState) model.State {
		out := model.State{Enabled: s.Enabled}
		if s.Value != nil {
			out.Value = &model.Value{Type: s.Value.Type, Raw: s.Value.Value}
		}
		for _, v := range s.Variants {
			label, ok := labels[v.ID]
			if !ok {
				label = fmt.Sprintf("variant-%d", v.ID)
			}
			out.Variants = append(out.Variants, model.Variant{Key: label, Weight: v.Weight})
		}
		model.SortVariants(out.Variants)
		return out
	}

	overrides := append([]flagsmith.SegmentOverride(nil), f.SegmentOverrides...)
	sort.SliceStable(overrides, func(i, j int) bool { return overrides[i].Priority < overrides[j].Priority })

	out := &model.Flag{Feature: feature.Name, Default: state(f.EnvironmentDefault)}
	for _, o := range overrides {
		name, ok := c.segmentName[o.Segment.ID]
		if !ok {
			name = fmt.Sprintf("segment-%d", o.Segment.ID)
		}
		out.Overrides = append(out.Overrides, model.Override{Segment: name, State: state(o.FlagState)})
	}
	return out
}

// ToAPI converts a desired model flag into a replace request for this
// project, resolving names to ids. It fails if anything the flag refers to
// does not exist here.
func (c *Catalog) ToAPI(desired *model.Flag) (flagsmith.Feature, *flagsmith.Flag, error) {
	feature, ok := c.Feature(desired.Feature)
	if !ok {
		return feature, nil, fmt.Errorf("feature %q does not exist in project %q", desired.Feature, c.Project.Name)
	}

	optionByLabel := map[string]int{}
	for _, o := range feature.MultivariateOptions {
		optionByLabel[o.Label()] = o.ID
	}
	state := func(where string, s model.State) (flagsmith.FlagState, error) {
		out := flagsmith.FlagState{Enabled: s.Enabled}
		if s.Value != nil {
			out.Value = &flagsmith.FlagValue{Type: s.Value.Type, Value: s.Value.Raw}
		}
		if !feature.IsMultivariate() {
			if len(s.Variants) > 0 {
				return out, fmt.Errorf("%s: feature %q has no variants in project %q", where, feature.Name, c.Project.Name)
			}
			return out, nil
		}
		weights := map[string]float64{}
		var unknown []string
		for _, v := range s.Variants {
			if _, ok := optionByLabel[v.Key]; !ok {
				unknown = append(unknown, v.Key)
			}
			weights[v.Key] = v.Weight
		}
		if len(unknown) > 0 {
			return out, fmt.Errorf("%s: variant(s) %s do not exist on feature %q in project %q", where, strings.Join(unknown, ", "), feature.Name, c.Project.Name)
		}
		// Send every option so the replace is complete (missing ones get 0%).
		for _, o := range feature.MultivariateOptions {
			out.Variants = append(out.Variants, flagsmith.Variant{ID: o.ID, Weight: weights[o.Label()]})
		}
		return out, nil
	}

	def, err := state("default", desired.Default)
	if err != nil {
		return feature, nil, err
	}
	body := &flagsmith.Flag{EnvironmentDefault: def, SegmentOverrides: []flagsmith.SegmentOverride{}}
	for i, o := range desired.Overrides {
		id, err := c.segmentID(o.Segment, feature.ID)
		if err != nil {
			return feature, nil, err
		}
		st, err := state("segment "+o.Segment, o.State)
		if err != nil {
			return feature, nil, err
		}
		body.SegmentOverrides = append(body.SegmentOverrides, flagsmith.SegmentOverride{
			Segment: flagsmith.SegmentRef{ID: id}, Priority: i, FlagState: st,
		})
	}
	return feature, body, nil
}
