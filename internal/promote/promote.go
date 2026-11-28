// Package promote copies a flag's full configuration into an environment:
// plan (diff + request body), apply (one atomic replace per flag), verify
// (read back and re-diff).
package promote

import (
	"context"
	"errors"
	"fmt"

	"github.com/SaumoPal97/flagferry/internal/diff"
	"github.com/SaumoPal97/flagferry/internal/flagsmith"
	"github.com/SaumoPal97/flagferry/internal/model"
	"github.com/SaumoPal97/flagferry/internal/workspace"
)

// ErrStale means the target changed between preview and apply.
var ErrStale = errors.New("target flag changed since the preview — re-run to see the new diff")

// Plan is what promoting one flag into one environment would do.
type Plan struct {
	Feature string
	Source  string // where the desired state comes from: an environment name or a file
	Target  flagsmith.Environment
	Desired *model.Flag
	Current *model.Flag
	Changes []diff.Change
	Err     error // the flag cannot be promoted (e.g. a segment is missing in the target)

	featureID int
	body      *flagsmith.Flag
}

// NoOp reports whether the target already matches.
func (p *Plan) NoOp() bool { return p.Err == nil && len(p.Changes) == 0 }

// Between plans promoting a feature from one loaded environment to another.
func Between(w *workspace.Workspace, feature string, from, to flagsmith.Environment) *Plan {
	if from.APIKey == to.APIKey {
		return &Plan{Feature: feature, Source: from.Name, Target: to, Err: fmt.Errorf("source and target are both %q", to.Name)}
	}
	desired := w.Flag(from, feature)
	if desired == nil {
		return &Plan{Feature: feature, Source: from.Name, Target: to, Err: fmt.Errorf("flag %q not loaded for %s", feature, from.Name)}
	}
	return To(w, desired, from.Name, to)
}

// To plans making the target environment serve exactly the desired flag.
func To(w *workspace.Workspace, desired *model.Flag, source string, to flagsmith.Environment) *Plan {
	p := &Plan{Feature: desired.Feature, Source: source, Target: to, Desired: desired, Current: w.Flag(to, desired.Feature)}
	feature, body, err := w.Catalog.ToAPI(desired)
	if err != nil {
		p.Err = err
		return p
	}
	if p.Current == nil {
		p.Err = fmt.Errorf("flag %q not loaded for %s", desired.Feature, to.Name)
		return p
	}
	p.featureID, p.body = feature.ID, body
	p.Changes = diff.Compare(p.Current, desired)
	return p
}

// Result is the outcome of applying one plan.
type Result struct {
	Plan      *Plan
	Applied   bool
	Verified  bool
	Remaining []diff.Change // differences still present after applying (should be none)
	Err       error
}

// Apply executes plans one at a time, in order. Plans that are no-ops or
// could not be planned are skipped (their Result carries Plan.Err).
func Apply(ctx context.Context, w *workspace.Workspace, plans []*Plan) []Result {
	results := make([]Result, 0, len(plans))
	for _, p := range plans {
		results = append(results, applyOne(ctx, w, p))
	}
	return results
}

func applyOne(ctx context.Context, w *workspace.Workspace, p *Plan) Result {
	r := Result{Plan: p}
	switch {
	case p.Err != nil:
		r.Err = p.Err
		return r
	case p.NoOp():
		r.Verified = true
		return r
	}

	// Optimistic concurrency: make sure nobody edited the target since the
	// user looked at the preview.
	live, err := w.Client.GetFlag(ctx, p.Target.APIKey, p.featureID)
	if err != nil {
		r.Err = err
		return r
	}
	feature, _ := w.Catalog.Feature(p.Feature)
	if !diff.Equal(w.Catalog.ToModel(feature, live), p.Current) {
		w.SetFlag(p.Target, w.Catalog.ToModel(feature, live))
		r.Err = ErrStale
		return r
	}

	written, err := w.Client.ReplaceFlag(ctx, p.Target.APIKey, p.featureID, p.body)
	if err != nil {
		r.Err = err
		return r
	}
	r.Applied = true

	// Verify with a fresh read rather than trusting the PUT response.
	if err := w.RefreshFlag(ctx, p.Target, p.Feature); err != nil {
		w.SetFlag(p.Target, w.Catalog.ToModel(feature, written))
		r.Err = fmt.Errorf("applied, but could not read it back: %w", err)
		return r
	}
	r.Remaining = diff.Compare(w.Flag(p.Target, p.Feature), p.Desired)
	r.Verified = len(r.Remaining) == 0
	return r
}
