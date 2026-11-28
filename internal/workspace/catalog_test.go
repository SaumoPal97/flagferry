package workspace

import (
	"strings"
	"testing"

	"github.com/SaumoPal97/flagferry/internal/diff"
	"github.com/SaumoPal97/flagferry/internal/flagsmith"
	"github.com/SaumoPal97/flagferry/internal/model"
)

func ptr[T any](v T) *T { return &v }

func testCatalog() *Catalog {
	project := flagsmith.Project{ID: 1, Name: "Demo"}
	features := []flagsmith.Feature{
		{ID: 10, Name: "checkout", Type: "STANDARD"},
		{ID: 11, Name: "pricing", Type: "MULTIVARIATE", MultivariateOptions: []flagsmith.MVOption{
			{ID: 100, StringValue: ptr("annual")},
			{ID: 101, StringValue: ptr("monthly")},
		}},
		{ID: 12, Name: "old", IsArchived: true},
	}
	segments := []flagsmith.Segment{
		{ID: 1, Name: "beta"},
		{ID: 2, Name: "staff"},
		{ID: 3, Name: "scoped", Feature: ptr(11)},
		{ID: 4, Name: "dup"}, {ID: 5, Name: "dup"},
	}
	return NewCatalog(project, features, segments)
}

func TestArchivedFeaturesAreHidden(t *testing.T) {
	// Given / When
	c := testCatalog()

	// Then
	if _, ok := c.Feature("old"); ok {
		t.Error("archived feature should be hidden")
	}
	if n := len(c.Features()); n != 2 {
		t.Errorf("features = %d", n)
	}
}

func TestOverridesAreOrderedByPriorityAndVariantsNamed(t *testing.T) {
	// Given
	c := testCatalog()
	feature, _ := c.Feature("pricing")

	// When
	m := c.ToModel(feature, &flagsmith.Flag{
		EnvironmentDefault: flagsmith.FlagState{Enabled: true, Value: &flagsmith.FlagValue{Type: "string", Value: "control"},
			Variants: []flagsmith.Variant{{ID: 101, Weight: 20}, {ID: 100, Weight: 30}}},
		SegmentOverrides: []flagsmith.SegmentOverride{
			{Segment: flagsmith.SegmentRef{ID: 2}, Priority: 5},
			{Segment: flagsmith.SegmentRef{ID: 1}, Priority: 1},
		},
	})

	// Then
	if got := strings.Join(m.Segments(), ","); got != "beta,staff" {
		t.Errorf("override order = %s", got)
	}
	if m.Default.Variants[0].Key != "annual" || m.Default.Variants[1].Key != "monthly" {
		t.Errorf("variants = %+v", m.Default.Variants)
	}
}

func TestNamesTranslateToIDsAndBack(t *testing.T) {
	// Given
	c := testCatalog()
	desired := &model.Flag{
		Feature: "pricing",
		Default: model.State{Enabled: true, Value: model.StringValue("control"),
			Variants: []model.Variant{{Key: "annual", Weight: 40}}},
		Overrides: []model.Override{
			{Segment: "scoped", State: model.State{Enabled: true}},
			{Segment: "beta", State: model.State{Enabled: false, Variants: []model.Variant{{Key: "monthly", Weight: 100}}}},
		},
	}
	// When
	feature, body, err := c.ToAPI(desired)

	// Then
	if err != nil {
		t.Fatal(err)
	}
	if feature.ID != 11 {
		t.Fatalf("feature id = %d", feature.ID)
	}
	// Every option is sent, priorities follow list order.
	if len(body.EnvironmentDefault.Variants) != 2 || body.EnvironmentDefault.Variants[1].Weight != 0 {
		t.Errorf("default variants = %+v", body.EnvironmentDefault.Variants)
	}
	if body.SegmentOverrides[0].Segment.ID != 3 || body.SegmentOverrides[1].Priority != 1 {
		t.Errorf("overrides = %+v", body.SegmentOverrides)
	}
	// And back again: same flag.
	if cs := diff.Compare(c.ToModel(feature, body), desired); len(cs) != 0 {
		t.Errorf("round trip changed the flag: %v", cs)
	}
}

func TestNamesMissingFromTheProjectAreExplained(t *testing.T) {
	// Given
	c := testCatalog()
	cases := map[string]*model.Flag{
		"does not exist in project": {Feature: "nope"},
		`segment "ghost"`:           {Feature: "checkout", Overrides: []model.Override{{Segment: "ghost"}}},
		"ambiguous":                 {Feature: "checkout", Overrides: []model.Override{{Segment: "dup"}}},
		"has no variants":           {Feature: "checkout", Default: model.State{Variants: []model.Variant{{Key: "a"}}}},
		"do not exist on feature":   {Feature: "pricing", Default: model.State{Variants: []model.Variant{{Key: "weekly"}}}},
		`segment "scoped" does not`: {Feature: "checkout", Overrides: []model.Override{{Segment: "scoped"}}},
	}
	for want, flag := range cases {
		// When
		_, _, err := c.ToAPI(flag)

		// Then
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want error containing %q, got %v", want, err)
		}
	}
}
