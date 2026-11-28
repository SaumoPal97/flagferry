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

// ErrExperiment is wrapped by every ExperimentError.
var ErrExperiment = errors.New("flag is in an experiment")

// ExperimentError means a flag cannot be promoted because an experiment
// manages it in the source or target environment.
type ExperimentError struct {
	Feature    string
	Env        string
	Experiment flagsmith.Experiment
	Source     bool // the experiment is in the source environment
}

func (e *ExperimentError) Error() string {
	where := fmt.Sprintf("%s is running the experiment %q on this flag", e.Env, e.Experiment.Name)
	switch e.Experiment.Status {
	case flagsmith.ExperimentPaused:
		where = fmt.Sprintf("%s has the paused experiment %q on this flag", e.Env, e.Experiment.Name)
	case flagsmith.ExperimentCreated:
		where = fmt.Sprintf("%s has the experiment %q, not started yet, on this flag", e.Env, e.Experiment.Name)
	}
	if e.Source {
		return where + ", so it serves the experiment's split, not the flag's own configuration. End the experiment in Flagsmith first, then promote the winner"
	}
	return where + ": changing the flag there now would spoil the results. End the experiment in Flagsmith first"
}

func (e *ExperimentError) Unwrap() error { return ErrExperiment }

// Reason says in a few words why the flag is held back.
func (e *ExperimentError) Reason() string {
	switch e.Experiment.Status {
	case flagsmith.ExperimentPaused:
		return fmt.Sprintf("held back: %s has the paused experiment %q on it", e.Env, e.Experiment.Name)
	case flagsmith.ExperimentCreated:
		return fmt.Sprintf("held back: %s has the experiment %q on it, not started yet", e.Env, e.Experiment.Name)
	}
	return fmt.Sprintf("held back: %s is running the experiment %q on it", e.Env, e.Experiment.Name)
}

// HeldBack reports whether err means a flag was left alone because an
// experiment manages it. That is deliberate, not a failure: the rest of a
// promotion goes ahead.
func HeldBack(err error) bool { return errors.Is(err, ErrExperiment) }

// HeldReason is the short reason for a held-back flag, or err's message.
func HeldReason(err error) string {
	var e *ExperimentError
	if errors.As(err, &e) {
		return e.Reason()
	}
	return err.Error()
}

func experimentErr(w *workspace.Workspace, feature string, env flagsmith.Environment, source bool) error {
	if exp, ok := w.Experiment(env, feature); ok {
		return &ExperimentError{Feature: feature, Env: env.Name, Experiment: exp, Source: source}
	}
	return nil
}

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

// Held reports whether the flag is held back because an experiment manages it.
func (p *Plan) Held() bool { return p.Err != nil && HeldBack(p.Err) }

// Between plans promoting a feature from one loaded environment to another.
func Between(w *workspace.Workspace, feature string, from, to flagsmith.Environment) *Plan {
	if from.APIKey == to.APIKey {
		return &Plan{Feature: feature, Source: from.Name, Target: to, Err: fmt.Errorf("source and target are both %q", to.Name)}
	}
	if err := experimentErr(w, feature, from, true); err != nil {
		return &Plan{Feature: feature, Source: from.Name, Target: to, Err: err}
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
	if p.Err = experimentErr(w, desired.Feature, to, false); p.Err != nil {
		return p
	}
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

	// Optimistic concurrency: make sure nobody started an experiment on the
	// flag or edited it in the target since the user looked at the preview.
	if err := w.RefreshExperiments(ctx, p.Target); err != nil {
		r.Err = err
		return r
	}
	if r.Err = experimentErr(w, p.Feature, p.Target, false); r.Err != nil {
		return r
	}
	live, err := w.Client.GetFlag(ctx, p.Target.APIKey, p.featureID)
	if err != nil {
		r.Err = err
		return r
	}
	feature, _ := w.Catalog.Feature(p.Feature)
	if !diff.Equal(w.ToModel(p.Target, feature, live), p.Current) {
		w.SetFlag(p.Target, w.ToModel(p.Target, feature, live))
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
		w.SetFlag(p.Target, w.ToModel(p.Target, feature, written))
		r.Err = fmt.Errorf("applied, but could not read it back: %w", err)
		return r
	}
	r.Remaining = diff.Compare(w.Flag(p.Target, p.Feature), p.Desired)
	r.Verified = len(r.Remaining) == 0
	return r
}
