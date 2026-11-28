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

func TestEqualFlags(t *testing.T) {
	a := &model.Flag{Feature: "f", Default: on(model.StringValue("x")), Overrides: []model.Override{ov("beta", on(nil))}}
	b := &model.Flag{Feature: "f", Default: on(model.StringValue("x")), Overrides: []model.Override{ov("beta", on(nil))}}
	if cs := Compare(a, b); len(cs) != 0 {
		t.Fatalf("expected no changes, got:\n%s", render(cs))
	}
}

func TestDefaultFieldChanges(t *testing.T) {
	cur := &model.Flag{Feature: "f", Default: model.State{Enabled: false, Value: model.StringValue("v1")}}
	want := &model.Flag{Feature: "f", Default: model.State{Enabled: true, Value: model.StringValue("v2")}}
	got := render(Compare(cur, want))
	expect := "~ default enabled: off → on\n~ default value: \"v1\" → \"v2\""
	if got != expect {
		t.Fatalf("got:\n%s\nwant:\n%s", got, expect)
	}
}

func TestValueTypeMatters(t *testing.T) {
	cur := &model.Flag{Default: on(model.StringValue("50"))}
	want := &model.Flag{Default: on(model.IntValue(50))}
	cs := Compare(cur, want)
	if len(cs) != 1 || cs[0].Field != "value" || cs[0].From != `"50"` || cs[0].To != "50" {
		t.Fatalf("got:\n%s", render(cs))
	}
}

func TestSegmentAddRemoveModify(t *testing.T) {
	cur := &model.Flag{Default: on(nil), Overrides: []model.Override{
		ov("beta", on(model.StringValue("old"))),
		ov("legacy", on(nil)),
	}}
	want := &model.Flag{Default: on(nil), Overrides: []model.Override{
		ov("staff", on(model.StringValue("debug"))),
		ov("beta", on(model.StringValue("new"))),
	}}
	got := render(Compare(cur, want))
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

func TestReorder(t *testing.T) {
	cur := &model.Flag{Overrides: []model.Override{ov("a", on(nil)), ov("b", on(nil))}}
	want := &model.Flag{Overrides: []model.Override{ov("b", on(nil)), ov("a", on(nil))}}
	cs := Compare(cur, want)
	if len(cs) != 1 || cs[0].Op != Reorder || cs[0].From != "a › b" || cs[0].To != "b › a" {
		t.Fatalf("got:\n%s", render(cs))
	}
}

func TestVariantWeights(t *testing.T) {
	cur := &model.Flag{Default: on(nil, model.Variant{Key: "a", Weight: 50}, model.Variant{Key: "b", Weight: 0})}
	want := &model.Flag{Default: on(nil, model.Variant{Key: "a", Weight: 50.0000000001}, model.Variant{Key: "b", Weight: 25})}
	cs := Compare(cur, want)
	if len(cs) != 1 || cs[0].Field != "variant b" || cs[0].From != "0%" || cs[0].To != "25%" {
		t.Fatalf("got:\n%s", render(cs))
	}
	// A variant missing on one side is weight 0, not a change by itself.
	sparse := &model.Flag{Default: on(nil, model.Variant{Key: "a", Weight: 50})}
	if cs := Compare(cur, sparse); len(cs) != 0 {
		t.Fatalf("missing variant should equal 0%%, got:\n%s", render(cs))
	}
}

func TestMissingFlag(t *testing.T) {
	cs := Compare(nil, &model.Flag{Default: on(nil)})
	if len(cs) != 1 || cs[0].Op != Add || cs[0].Field != "flag" {
		t.Fatalf("got %+v", cs)
	}
}
