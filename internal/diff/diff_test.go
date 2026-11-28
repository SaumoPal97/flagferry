package diff

import (
	"strings"
	"testing"

	"github.com/SaumoPal97/flagferry/internal/model"
)

func on(v *model.Value, variants ...model.Variant) model.State {
	return model.State{Enabled: true, Value: v, Variants: variants}
}

func ov(seg string, s model.State) model.Override { return model.Override{Segment: seg, State: s} }

func render(cs []Change) string {
	var lines []string
	for _, c := range cs {
		lines = append(lines, c.String())
	}
	return strings.Join(lines, "\n")
}

func TestIdenticalFlagsHaveNoChanges(t *testing.T) {
	// Given
	a := &model.Flag{Feature: "f", Default: on(model.StringValue("x")), Overrides: []model.Override{ov("beta", on(nil))}}
	b := &model.Flag{Feature: "f", Default: on(model.StringValue("x")), Overrides: []model.Override{ov("beta", on(nil))}}

	// When
	cs := Compare(a, b)

	// Then
	if len(cs) != 0 || !Equal(a, b) {
		t.Fatalf("expected no changes, got:\n%s", render(cs))
	}
}

func TestOnOffAndValueChangesAreListed(t *testing.T) {
	// Given
	cur := &model.Flag{Feature: "f", Default: model.State{Enabled: false, Value: model.StringValue("v1")}}
	want := &model.Flag{Feature: "f", Default: model.State{Enabled: true, Value: model.StringValue("v2")}}

	// When
	got := render(Compare(cur, want))

	// Then
	expect := "~ default enabled: off → on\n~ default value: \"v1\" → \"v2\""
	if got != expect {
		t.Fatalf("got:\n%s\nwant:\n%s", got, expect)
	}
}

func TestAStringIsNotTheSameValueAsANumber(t *testing.T) {
	// Given
	cur := &model.Flag{Default: on(model.StringValue("50"))}
	want := &model.Flag{Default: on(model.IntValue(50))}

	// When
	cs := Compare(cur, want)

	// Then
	if len(cs) != 1 || cs[0].Field != "value" || cs[0].From != `"50"` || cs[0].To != "50" {
		t.Fatalf("got:\n%s", render(cs))
	}
}

func TestSegmentOverridesAddedRemovedAndChanged(t *testing.T) {
	// Given
	cur := &model.Flag{Default: on(nil), Overrides: []model.Override{
		ov("beta", on(model.StringValue("old"))),
		ov("legacy", on(nil)),
	}}
	want := &model.Flag{Default: on(nil), Overrides: []model.Override{
		ov("staff", on(model.StringValue("debug"))),
		ov("beta", on(model.StringValue("new"))),
	}}

	// When
	got := render(Compare(cur, want))

	// Then
	for _, line := range []string{
		`+ segment staff: add (on "debug")`,
		`~ segment beta value: "old" → "new"`,
		`- segment legacy: remove (was on)`,
	} {
		if !strings.Contains(got, line) {
			t.Errorf("missing %q in:\n%s", line, got)
		}
	}
	if strings.Contains(got, "order") {
		t.Errorf("only one common segment, there is no order change:\n%s", got)
	}
}

func TestOverridePriorityChangesAreReported(t *testing.T) {
	// Given
	cur := &model.Flag{Overrides: []model.Override{ov("a", on(nil)), ov("b", on(nil))}}
	want := &model.Flag{Overrides: []model.Override{ov("b", on(nil)), ov("a", on(nil))}}

	// When
	cs := Compare(cur, want)

	// Then
	if len(cs) != 1 || cs[0].Op != Reorder || cs[0].From != "a › b" || cs[0].To != "b › a" {
		t.Fatalf("got:\n%s", render(cs))
	}
}

func TestABWeightChangesIgnoreRoundingNoise(t *testing.T) {
	// Given
	cur := &model.Flag{Default: on(nil, model.Variant{Key: "a", Weight: 50}, model.Variant{Key: "b", Weight: 0})}
	want := &model.Flag{Default: on(nil, model.Variant{Key: "a", Weight: 50.0000000001}, model.Variant{Key: "b", Weight: 25})}
	sparse := &model.Flag{Default: on(nil, model.Variant{Key: "a", Weight: 50})}

	// When
	cs := Compare(cur, want)
	missing := Compare(cur, sparse)

	// Then
	if len(cs) != 1 || cs[0].Field != "variant b" || cs[0].From != "0%" || cs[0].To != "25%" || cs[0].Op.Symbol() != "~" {
		t.Fatalf("got:\n%s", render(cs))
	}
	if len(missing) != 0 { // a variant missing on one side weighs 0%
		t.Fatalf("missing variant should equal 0%%, got:\n%s", render(missing))
	}
}

func TestAFlagMissingFromTheTargetIsAnAddition(t *testing.T) {
	// Given / When
	cs := Compare(nil, &model.Flag{Default: on(nil)})

	// Then
	if len(cs) != 1 || cs[0].Op != Add || cs[0].Field != "flag" {
		t.Fatalf("got %+v", cs)
	}
}
