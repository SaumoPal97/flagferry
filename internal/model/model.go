// Package model is flagferry's ID-free view of a flag: features, segments and
// variants are referred to by name, so the same flag can be compared across
// environments, projects and YAML files.
package model

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
)

// Value types, matching the Flagsmith flag API.
const (
	TypeString  = "string"
	TypeInteger = "integer"
	TypeBoolean = "boolean"
)

// Value is a typed flag value. A nil *Value means "no value".
type Value struct {
	Type string
	Raw  string
}

// StringValue, IntValue and BoolValue are convenience constructors.
func StringValue(s string) *Value { return &Value{Type: TypeString, Raw: s} }
func IntValue(i int64) *Value     { return &Value{Type: TypeInteger, Raw: strconv.FormatInt(i, 10)} }
func BoolValue(b bool) *Value     { return &Value{Type: TypeBoolean, Raw: strconv.FormatBool(b)} }

// Equal compares two possibly-nil values.
func (v *Value) Equal(o *Value) bool {
	if v == nil || o == nil {
		return v == nil && o == nil
	}
	return v.Type == o.Type && v.Raw == o.Raw
}

// Format renders a value for humans: strings quoted, numbers and booleans bare.
func Format(v *Value) string {
	if v == nil {
		return "(none)"
	}
	if v.Type == TypeString {
		return strconv.Quote(v.Raw)
	}
	return v.Raw
}

// Variant is the weight (percentage, 0–100) of one multivariate option,
// identified by its label (option key, or value when no key is set).
type Variant struct {
	Key    string
	Weight float64
}

// State is what a flag serves somewhere: on/off, a value, and variant weights.
type State struct {
	Enabled  bool
	Value    *Value
	Variants []Variant // sorted by Key
}

// Override is what a flag serves to one segment.
type Override struct {
	Segment string
	State   State
}

// Flag is a feature's full configuration in one environment.
// Overrides are in evaluation order: the first matching segment wins.
type Flag struct {
	Feature   string
	Default   State
	Overrides []Override
}

// SortVariants orders variants by key so states can be compared positionally.
func SortVariants(vs []Variant) {
	sort.SliceStable(vs, func(i, j int) bool { return vs[i].Key < vs[j].Key })
}

// WeightsEqual compares two percentages with a tolerance for float noise.
func WeightsEqual(a, b float64) bool { return math.Abs(a-b) < 1e-6 }

// FormatWeight renders a percentage without trailing zeros.
func FormatWeight(w float64) string {
	return strconv.FormatFloat(w, 'f', -1, 64) + "%"
}

// Summary describes a state in a few words: `on "v2" [a 50% b 50%]`.
func (s State) Summary() string {
	parts := []string{"off"}
	if s.Enabled {
		parts[0] = "on"
	}
	if s.Value != nil {
		parts = append(parts, Format(s.Value))
	}
	if len(s.Variants) > 0 {
		var ws []string
		for _, v := range s.Variants {
			ws = append(ws, fmt.Sprintf("%s %s", v.Key, FormatWeight(v.Weight)))
		}
		parts = append(parts, "["+strings.Join(ws, ", ")+"]")
	}
	return strings.Join(parts, " ")
}

// Segments returns the overridden segment names in order.
func (f *Flag) Segments() []string {
	out := make([]string, len(f.Overrides))
	for i, o := range f.Overrides {
		out[i] = o.Segment
	}
	return out
}

// Override returns the override for a segment, if any.
func (f *Flag) Override(segment string) (Override, bool) {
	for _, o := range f.Overrides {
		if o.Segment == segment {
			return o, true
		}
	}
	return Override{}, false
}

// Brief is a compact one-line summary of a flag, e.g. `ON "v2" A/B +3 seg`.
func Brief(f *Flag) string {
	if f == nil {
		return "?"
	}
	parts := []string{"OFF"}
	if f.Default.Enabled {
		parts[0] = "ON"
	}
	if v := f.Default.Value; v != nil && (v.Type != TypeString || v.Raw != "") {
		parts = append(parts, truncate(Format(v), 18))
	}
	if len(f.Default.Variants) > 0 {
		parts = append(parts, "A/B")
	}
	if n := len(f.Overrides); n > 0 {
		parts = append(parts, fmt.Sprintf("+%d seg", n))
	}
	return strings.Join(parts, " ")
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}

// DriftSummary reads "1 of 9 flags differs" or "3 of 9 flags differ": the noun
// follows the total and the verb follows the number that differ.
func DriftSummary(drifted, total int) string {
	noun, verb := "flags", "differ"
	if total == 1 {
		noun = "flag"
	}
	if drifted == 1 {
		verb = "differs"
	}
	return fmt.Sprintf("%d of %d %s %s", drifted, total, noun, verb)
}

// ParseValue reads a value a user typed. The value keeps current's type when
// the text fits it, so "50" stays a string on a string flag. Otherwise whole
// numbers become integers, true/false booleans, and anything else a string.
// Empty text means no value, except on a string flag, where it is "".
func ParseValue(text string, current *Value) *Value {
	trimmed := strings.TrimSpace(text)
	if current != nil {
		switch current.Type {
		case TypeString:
			return StringValue(text)
		case TypeInteger:
			if i, err := strconv.ParseInt(trimmed, 10, 64); err == nil {
				return IntValue(i)
			}
		case TypeBoolean:
			if b, ok := parseBool(trimmed); ok {
				return BoolValue(b)
			}
		}
	}
	if trimmed == "" {
		return nil
	}
	if i, err := strconv.ParseInt(trimmed, 10, 64); err == nil {
		return IntValue(i)
	}
	if b, ok := parseBool(trimmed); ok {
		return BoolValue(b)
	}
	return StringValue(text)
}

func parseBool(s string) (bool, bool) {
	switch strings.ToLower(s) {
	case "true":
		return true, true
	case "false":
		return false, true
	}
	return false, false
}
