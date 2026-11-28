// Package manifest is flagferry's YAML file format: a Git-friendly snapshot
// of flags (defaults, variant weights and segment overrides) by name.
//
//	version: 1
//	project: Demo Shop
//	environment: Development
//	flags:
//	  - feature: new_checkout
//	    enabled: true
//	    value: v2
//	    segments:
//	      - segment: beta_testers
//	        enabled: true
//	        value: v2
package manifest

import (
	"bytes"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"gopkg.in/yaml.v3"

	"github.com/SaumoPal97/flagferry/internal/model"
)

// Version is the current file format version.
const Version = 1

// File is a manifest document.
type File struct {
	Version     int        `yaml:"version"`
	Project     string     `yaml:"project,omitempty"`
	Environment string     `yaml:"environment,omitempty"`
	ExportedAt  string     `yaml:"exported_at,omitempty"`
	Flags       []FlagSpec `yaml:"flags"`
}

// FlagSpec is one feature's configuration.
type FlagSpec struct {
	Feature   string `yaml:"feature"`
	StateSpec `yaml:",inline"`
	Segments  []OverrideSpec `yaml:"segments,omitempty"`
}

// OverrideSpec is a segment override, listed in priority order.
type OverrideSpec struct {
	Segment   string `yaml:"segment"`
	StateSpec `yaml:",inline"`
}

// StateSpec is what a flag serves.
type StateSpec struct {
	Enabled  bool               `yaml:"enabled"`
	Value    *ValueSpec         `yaml:"value,omitempty"`
	Variants map[string]float64 `yaml:"variants,omitempty"`
}

// ValueSpec is a typed value that round-trips through YAML: strings stay
// strings ("50" is quoted), integers and booleans stay bare.
type ValueSpec struct{ model.Value }

// MarshalYAML emits the value with its natural YAML type.
func (v ValueSpec) MarshalYAML() (any, error) {
	switch v.Type {
	case model.TypeInteger:
		n, err := strconv.ParseInt(v.Raw, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("integer value %q: %w", v.Raw, err)
		}
		return n, nil
	case model.TypeBoolean:
		return v.Raw == "true", nil
	default:
		return v.Raw, nil
	}
}

// UnmarshalYAML reads the value's type from its YAML tag.
func (v *ValueSpec) UnmarshalYAML(node *yaml.Node) error {
	if node.Kind != yaml.ScalarNode {
		return fmt.Errorf("line %d: a flag value must be a string, integer or boolean", node.Line)
	}
	switch node.ShortTag() {
	case "!!str":
		v.Value = model.Value{Type: model.TypeString, Raw: node.Value}
	case "!!int":
		n, err := strconv.ParseInt(node.Value, 0, 64)
		if err != nil {
			return fmt.Errorf("line %d: %w", node.Line, err)
		}
		v.Value = model.Value{Type: model.TypeInteger, Raw: strconv.FormatInt(n, 10)}
	case "!!bool":
		var b bool
		if err := node.Decode(&b); err != nil {
			return fmt.Errorf("line %d: %w", node.Line, err)
		}
		v.Value = model.Value{Type: model.TypeBoolean, Raw: strconv.FormatBool(b)}
	case "!!null":
		v.Value = model.Value{} // treated as "no value" by toState
	default:
		return fmt.Errorf("line %d: unsupported value %q (Flagsmith values are strings, integers or booleans — quote it to make it a string)", node.Line, node.Value)
	}
	return nil
}

// FromFlags builds a manifest from flags.
func FromFlags(project, environment string, flags []*model.Flag, now time.Time) *File {
	f := &File{Version: Version, Project: project, Environment: environment}
	if !now.IsZero() {
		f.ExportedAt = now.UTC().Format(time.RFC3339)
	}
	for _, flag := range flags {
		spec := FlagSpec{Feature: flag.Feature, StateSpec: fromState(flag.Default)}
		for _, o := range flag.Overrides {
			spec.Segments = append(spec.Segments, OverrideSpec{Segment: o.Segment, StateSpec: fromState(o.State)})
		}
		f.Flags = append(f.Flags, spec)
	}
	return f
}

func fromState(s model.State) StateSpec {
	out := StateSpec{Enabled: s.Enabled}
	if s.Value != nil {
		out.Value = &ValueSpec{*s.Value}
	}
	if len(s.Variants) > 0 {
		out.Variants = map[string]float64{}
		for _, v := range s.Variants {
			out.Variants[v.Key] = v.Weight
		}
	}
	return out
}

// ToFlags converts the manifest into model flags, validating it.
func (f *File) ToFlags() ([]*model.Flag, error) {
	if f.Version != Version {
		return nil, fmt.Errorf("unsupported manifest version %d (this flagferry reads version %d)", f.Version, Version)
	}
	var errs []error
	seen := map[string]bool{}
	var out []*model.Flag
	for i, spec := range f.Flags {
		where := fmt.Sprintf("flags[%d]", i)
		if spec.Feature == "" {
			errs = append(errs, fmt.Errorf("%s: missing feature name", where))
			continue
		}
		where = fmt.Sprintf("flag %q", spec.Feature)
		if seen[spec.Feature] {
			errs = append(errs, fmt.Errorf("%s: listed twice", where))
		}
		seen[spec.Feature] = true

		def, err := toState(spec.StateSpec)
		if err != nil {
			errs = append(errs, fmt.Errorf("%s: %w", where, err))
		}
		flag := &model.Flag{Feature: spec.Feature, Default: def}
		segSeen := map[string]bool{}
		for _, o := range spec.Segments {
			if o.Segment == "" {
				errs = append(errs, fmt.Errorf("%s: segment override without a segment name", where))
				continue
			}
			if segSeen[o.Segment] {
				errs = append(errs, fmt.Errorf("%s: segment %q listed twice", where, o.Segment))
			}
			segSeen[o.Segment] = true
			st, err := toState(o.StateSpec)
			if err != nil {
				errs = append(errs, fmt.Errorf("%s segment %q: %w", where, o.Segment, err))
			}
			flag.Overrides = append(flag.Overrides, model.Override{Segment: o.Segment, State: st})
		}
		out = append(out, flag)
	}
	return out, errors.Join(errs...)
}

func toState(s StateSpec) (model.State, error) {
	out := model.State{Enabled: s.Enabled}
	if s.Value != nil && s.Value.Type != "" {
		v := s.Value.Value
		out.Value = &v
	}
	total := 0.0
	for k, w := range s.Variants {
		if w < 0 || w > 100 {
			return out, fmt.Errorf("variant %q weight %v must be between 0 and 100", k, w)
		}
		total += w
		out.Variants = append(out.Variants, model.Variant{Key: k, Weight: w})
	}
	if total > 100+1e-6 {
		return out, fmt.Errorf("variant weights add up to %v%%, more than 100%%", total)
	}
	model.SortVariants(out.Variants)
	return out, nil
}

// Marshal renders the manifest as YAML with a short header comment.
func Marshal(f *File) ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteString("# flagferry manifest — apply with: flagferry import <this file> --env <environment>\n")
	enc := yaml.NewEncoder(&buf)
	enc.SetIndent(2)
	if err := enc.Encode(f); err != nil {
		return nil, err
	}
	if err := enc.Close(); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

// Parse reads a manifest, rejecting unknown keys so typos don't silently
// drop configuration.
func Parse(data []byte) (*File, error) {
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true)
	var f File
	if err := dec.Decode(&f); err != nil {
		return nil, fmt.Errorf("reading manifest: %s", strings.TrimPrefix(err.Error(), "yaml: "))
	}
	return &f, nil
}
