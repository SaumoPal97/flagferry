package model

import "testing"

func TestDriftSummaryAgreesWithTheCounts(t *testing.T) {
	for want, counts := range map[string][2]int{
		"1 of 1 flag differs":  {1, 1},
		"1 of 9 flags differs": {1, 9},
		"3 of 9 flags differ":  {3, 9},
	} {
		// Given / When
		got := DriftSummary(counts[0], counts[1])

		// Then
		if got != want {
			t.Errorf("DriftSummary(%d, %d) = %q, want %q", counts[0], counts[1], got, want)
		}
	}
}

func TestStateSummaryDescribesOnOffValueAndWeights(t *testing.T) {
	// Given
	s := State{Enabled: true, Value: StringValue("v2"), Variants: []Variant{{Key: "a", Weight: 50}, {Key: "b", Weight: 12.5}}}

	// When
	got := s.Summary()

	// Then
	if got != `on "v2" [a 50%, b 12.5%]` {
		t.Errorf("Summary() = %q", got)
	}
}

func TestValuesOfDifferentTypesAreNotEqual(t *testing.T) {
	// Given
	s, i, b := StringValue("1"), IntValue(1), BoolValue(true)

	// When / Then
	if s.Equal(i) || i.Equal(b) || !i.Equal(IntValue(1)) || (*Value)(nil).Equal(s) || !(*Value)(nil).Equal(nil) {
		t.Error("typed equality is wrong")
	}
	if Format(s) != `"1"` || Format(i) != "1" || Format(b) != "true" || Format(nil) != "(none)" {
		t.Error("Format is wrong")
	}
}

func TestTypedValuesKeepTheFlagsType(t *testing.T) {
	for name, tc := range map[string]struct {
		text    string
		current *Value
		want    *Value
	}{
		"number on a string flag":   {"50", StringValue("v1"), StringValue("50")},
		"empty on a string flag":    {"", StringValue("v1"), StringValue("")},
		"number on an integer flag": {" 75 ", IntValue(50), IntValue(75)},
		"text on an integer flag":   {"many", IntValue(50), StringValue("many")},
		"boolean flag":              {"False", BoolValue(true), BoolValue(false)},
		"empty on an integer flag":  {"", IntValue(50), nil},
		"new number":                {"20", nil, IntValue(20)},
		"new boolean":               {"true", nil, BoolValue(true)},
		"new text":                  {"v2", nil, StringValue("v2")},
		"nothing":                   {"  ", nil, nil},
	} {
		t.Run(name, func(t *testing.T) {
			// Given / When
			got := ParseValue(tc.text, tc.current)

			// Then
			if !got.Equal(tc.want) {
				t.Errorf("ParseValue(%q, %v) = %v, want %v", tc.text, tc.current, got, tc.want)
			}
		})
	}
}
