// Package diff compares two flags and explains, change by change, what would
// have to happen to one to make it match the other.
package diff

import (
	"fmt"
	"strings"

	"github.com/SaumoPal97/flagferry/internal/model"
)

// Op is the kind of a change.
type Op int

const (
	Modify  Op = iota // a field differs
	Add               // a segment override (or the whole flag) is missing in the target
	Remove            // the target has a segment override the source does not
	Reorder           // same overrides, different priority order
)

// Symbol is the one-character marker used when printing a change.
func (o Op) Symbol() string {
	switch o {
	case Add:
		return "+"
	case Remove:
		return "-"
	case Reorder:
		return "↕"
	default:
		return "~"
	}
}

// Change is one difference between the current state of a flag (From) and
// the desired state (To).
type Change struct {
	Op      Op
	Segment string // empty for the environment default
	Field   string // "enabled", "value", "variant <key>", "override", "order", "flag"
	From    string
	To      string
}

// Scope is where the change applies: "default" or "segment <name>".
func (c Change) Scope() string {
	switch {
	case c.Field == "order":
		return "segment order"
	case c.Segment == "":
		return "default"
	default:
		return "segment " + c.Segment
	}
}

func (c Change) String() string {
	switch c.Op {
	case Add:
		return fmt.Sprintf("+ %s: add (%s)", c.Scope(), c.To)
	case Remove:
		return fmt.Sprintf("- %s: remove (was %s)", c.Scope(), c.From)
	case Reorder:
		return fmt.Sprintf("↕ %s: %s → %s", c.Scope(), c.From, c.To)
	default:
		return fmt.Sprintf("~ %s %s: %s → %s", c.Scope(), c.Field, c.From, c.To)
	}
}

// Compare returns the changes that turn current into desired. An empty
// result means the two flags are equivalent. A nil current means the flag
// does not exist on the target side.
func Compare(current, desired *model.Flag) []Change {
	if desired == nil {
		return nil
	}
	if current == nil {
		return []Change{{Op: Add, Field: "flag", From: "(missing)", To: desired.Default.Summary()}}
	}

	changes := compareState("", current.Default, desired.Default)

	// Per-segment comparison, in the desired order.
	for _, want := range desired.Overrides {
		have, ok := current.Override(want.Segment)
		if !ok {
			changes = append(changes, Change{Op: Add, Segment: want.Segment, Field: "override", To: want.State.Summary()})
			continue
		}
		changes = append(changes, compareState(want.Segment, have.State, want.State)...)
	}
	for _, have := range current.Overrides {
		if _, ok := desired.Override(have.Segment); !ok {
			changes = append(changes, Change{Op: Remove, Segment: have.Segment, Field: "override", From: have.State.Summary()})
		}
	}

	// Priority order of the segments both sides have.
	common := func(from, other *model.Flag) []string {
		var out []string
		for _, s := range from.Segments() {
			if _, ok := other.Override(s); ok {
				out = append(out, s)
			}
		}
		return out
	}
	haveOrder, wantOrder := common(current, desired), common(desired, current)
	if strings.Join(haveOrder, "\x00") != strings.Join(wantOrder, "\x00") {
		changes = append(changes, Change{
			Op: Reorder, Field: "order",
			From: strings.Join(haveOrder, " › "),
			To:   strings.Join(wantOrder, " › "),
		})
	}
	return changes
}

// Equal reports whether two flags serve exactly the same thing.
func Equal(a, b *model.Flag) bool { return len(Compare(a, b)) == 0 }

func compareState(segment string, have, want model.State) []Change {
	var out []Change
	if have.Enabled != want.Enabled {
		out = append(out, Change{Op: Modify, Segment: segment, Field: "enabled",
			From: onOff(have.Enabled), To: onOff(want.Enabled)})
	}
	if !have.Value.Equal(want.Value) {
		out = append(out, Change{Op: Modify, Segment: segment, Field: "value",
			From: model.Format(have.Value), To: model.Format(want.Value)})
	}

	weights := func(vs []model.Variant) map[string]float64 {
		m := make(map[string]float64, len(vs))
		for _, v := range vs {
			m[v.Key] = v.Weight
		}
		return m
	}
	haveW, wantW := weights(have.Variants), weights(want.Variants)
	keys := orderedKeys(want.Variants, have.Variants)
	for _, k := range keys {
		// A variant absent on one side is served to nobody there: weight 0.
		hw, ww := haveW[k], wantW[k]
		if model.WeightsEqual(hw, ww) {
			continue
		}
		out = append(out, Change{Op: Modify, Segment: segment, Field: "variant " + k,
			From: model.FormatWeight(hw), To: model.FormatWeight(ww)})
	}
	return out
}

func orderedKeys(lists ...[]model.Variant) []string {
	seen := map[string]bool{}
	var keys []string
	for _, l := range lists {
		for _, v := range l {
			if !seen[v.Key] {
				seen[v.Key] = true
				keys = append(keys, v.Key)
			}
		}
	}
	return keys
}

func onOff(b bool) string {
	if b {
		return "on"
	}
	return "off"
}
