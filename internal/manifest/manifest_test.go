package manifest

import (
	"strings"
	"testing"
	"time"

	"github.com/SaumoPal97/flagferry/internal/diff"
	"github.com/SaumoPal97/flagferry/internal/model"
)

func TestExportedFlagsReadBackExactlyWithTheirTypes(t *testing.T) {
	// Given
	flags := []*model.Flag{
		{Feature: "string_that_looks_numeric", Default: model.State{Enabled: true, Value: model.StringValue("50")}},
		{Feature: "string_that_looks_boolean", Default: model.State{Value: model.StringValue("true")}},
		{Feature: "integer", Default: model.State{Value: model.IntValue(50)}},
		{Feature: "boolean", Default: model.State{Value: model.BoolValue(false)}},
		{Feature: "empty_string", Default: model.State{Value: model.StringValue("")}},
		{Feature: "no_value", Default: model.State{Enabled: true}},
		{Feature: "unicode", Default: model.State{Value: model.StringValue("Flat 50% off · ₹ cashback\nline2")}},
		{
			Feature: "experiment",
			Default: model.State{Enabled: true, Value: model.StringValue("control"),
				Variants: []model.Variant{{Key: "a", Weight: 33.5}, {Key: "b", Weight: 0}}},
			Overrides: []model.Override{
				{Segment: "staff", State: model.State{Enabled: true, Variants: []model.Variant{{Key: "a", Weight: 100}}}},
				{Segment: "beta", State: model.State{Enabled: false, Value: model.StringValue("x")}},
			},
		},
	}
	// When
	data, err := Marshal(FromFlags("Demo", "Development", flags, time.Date(2026, 11, 28, 0, 0, 0, 0, time.UTC)))
	if err != nil {
		t.Fatal(err)
	}
	file, err := Parse(data)
	if err != nil {
		t.Fatal(err)
	}
	got, err := file.ToFlags()
	if err != nil {
		t.Fatal(err)
	}

	// Then
	text := string(data)
	for _, want := range []string{`value: "50"`, `value: "true"`, "value: 50\n", "value: false\n", `value: ""`} {
		if !strings.Contains(text, want) {
			t.Errorf("YAML missing %q:\n%s", want, text)
		}
	}
	if len(got) != len(flags) {
		t.Fatalf("got %d flags", len(got))
	}
	for i := range flags {
		if cs := diff.Compare(got[i], flags[i]); len(cs) != 0 {
			t.Errorf("%s changed in round trip: %v", flags[i].Feature, cs)
		}
	}
	if file.Project != "Demo" || file.Environment != "Development" || file.ExportedAt != "2026-11-28T00:00:00Z" {
		t.Errorf("header = %+v", file)
	}
}

func TestHandWrittenManifestsAreAccepted(t *testing.T) {
	// Given
	doc := []byte(`
version: 1
flags:
  - feature: checkout
    enabled: true
    value: null
    segments:
      - segment: beta
        enabled: true
`)

	// When
	file, err := Parse(doc)
	if err != nil {
		t.Fatal(err)
	}
	flags, err := file.ToFlags()

	// Then
	if err != nil {
		t.Fatal(err)
	}
	if flags[0].Default.Value != nil || flags[0].Overrides[0].Segment != "beta" {
		t.Errorf("got %+v", flags[0])
	}
}

func TestMalformedManifestsAreRejected(t *testing.T) {
	cases := map[string]string{
		"not a bool":  "version: 1\nflags:\n  - feature: a\n    enabled: yes_please\n",
		"unknown key": "version: 1\nflags:\n  - feature: a\n    enabeld: true\n",
		"float value": "version: 1\nflags:\n  - feature: a\n    value: 1.5\n",
		"list value":  "version: 1\nflags:\n  - feature: a\n    value: [1]\n",
	}
	for name, doc := range cases {
		// Given / When
		_, err := Parse([]byte(doc))

		// Then
		if err == nil {
			t.Errorf("%s: expected parse error", name)
		}
	}
}

func TestInconsistentManifestsAreExplained(t *testing.T) {
	semantic := map[string]string{
		"version":                    "version: 2\nflags: []\n",
		"listed twice":               "version: 1\nflags:\n  - feature: a\n  - feature: a\n",
		"between 0":                  "version: 1\nflags:\n  - feature: a\n    variants: {x: 120}\n",
		"more than 100":              "version: 1\nflags:\n  - feature: a\n    variants: {x: 60, y: 50}\n",
		"segment \"s\" listed twice": "version: 1\nflags:\n  - feature: a\n    segments:\n      - segment: s\n      - segment: s\n",
		"missing feature name":       "version: 1\nflags:\n  - enabled: true\n",
	}
	for want, doc := range semantic {
		// Given
		f, err := Parse([]byte(doc))
		if err != nil {
			t.Fatalf("%s: parse: %v", want, err)
		}

		// When
		_, err = f.ToFlags()

		// Then
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("want error containing %q, got %v", want, err)
		}
	}
}
