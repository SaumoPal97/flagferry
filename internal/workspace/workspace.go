// Package workspace loads one Flagsmith project — its environments, features,
// segments and every flag's state per environment — into memory.
package workspace

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"

	"golang.org/x/sync/errgroup"

	"github.com/SaumoPal97/flagferry/internal/flagsmith"
	"github.com/SaumoPal97/flagferry/internal/model"
)

// Workspace is a loaded project.
type Workspace struct {
	Client  *flagsmith.Client
	Catalog *Catalog
	Envs    []flagsmith.Environment // selected environments, in display order

	all []flagsmith.Environment // every environment of the project

	mu          sync.RWMutex
	flags       map[string]map[string]*model.Flag          // env api key → feature name → flag
	experiments map[string]map[string]flagsmith.Experiment // env api key → feature name → active experiment
}

// Open resolves the project (by name or id; optional when only one exists),
// and loads its catalog and environments. Flags are loaded by LoadFlags.
func Open(ctx context.Context, c *flagsmith.Client, projectSel string) (*Workspace, error) {
	projects, err := c.ListProjects(ctx)
	if err != nil {
		return nil, err
	}
	project, err := pickProject(projects, projectSel)
	if err != nil {
		return nil, err
	}

	var (
		features []flagsmith.Feature
		segments []flagsmith.Segment
		envs     []flagsmith.Environment
	)
	g, gctx := errgroup.WithContext(ctx)
	g.Go(func() (err error) { features, err = c.ListFeatures(gctx, project.ID); return })
	g.Go(func() (err error) { segments, err = c.ListSegments(gctx, project.ID); return })
	g.Go(func() (err error) { envs, err = c.ListEnvironments(gctx, project.ID); return })
	if err := g.Wait(); err != nil {
		return nil, err
	}
	if len(envs) == 0 {
		return nil, fmt.Errorf("project %q has no environments", project.Name)
	}
	// Creation order is usually the promotion order (Development → … → Production).
	sort.Slice(envs, func(i, j int) bool { return envs[i].ID < envs[j].ID })

	return New(c, NewCatalog(project, features, segments), envs), nil
}

// New builds a workspace from already-loaded parts (no network calls).
func New(c *flagsmith.Client, catalog *Catalog, envs []flagsmith.Environment) *Workspace {
	return &Workspace{
		Client:  c,
		Catalog: catalog,
		Envs:    append([]flagsmith.Environment(nil), envs...),
		all:     envs,
		flags:   map[string]map[string]*model.Flag{},

		experiments: map[string]map[string]flagsmith.Experiment{},
	}
}

func pickProject(projects []flagsmith.Project, sel string) (flagsmith.Project, error) {
	if len(projects) == 0 {
		return flagsmith.Project{}, fmt.Errorf("the API key can't see any projects")
	}
	if sel == "" {
		if len(projects) == 1 {
			return projects[0], nil
		}
		return flagsmith.Project{}, fmt.Errorf("several projects available, pick one with --project: %s", projectNames(projects))
	}
	id, idErr := strconv.Atoi(sel)
	var matches []flagsmith.Project
	for _, p := range projects {
		if (idErr == nil && p.ID == id) || strings.EqualFold(p.Name, sel) {
			matches = append(matches, p)
		}
	}
	switch len(matches) {
	case 1:
		return matches[0], nil
	case 0:
		return flagsmith.Project{}, fmt.Errorf("no project %q (available: %s)", sel, projectNames(projects))
	default:
		return flagsmith.Project{}, fmt.Errorf("project name %q is ambiguous — use its id", sel)
	}
}

func projectNames(ps []flagsmith.Project) string {
	var names []string
	for _, p := range ps {
		names = append(names, fmt.Sprintf("%q (id %d)", p.Name, p.ID))
	}
	return strings.Join(names, ", ")
}

// SelectEnvs narrows and orders the environments, matching by name
// (case-insensitive) or environment key.
func (w *Workspace) SelectEnvs(names []string) error {
	if len(names) == 0 {
		return nil
	}
	var picked []flagsmith.Environment
	for _, n := range names {
		env, err := w.Env(n)
		if err != nil {
			return err
		}
		picked = append(picked, env)
	}
	w.Envs = picked
	return nil
}

// Env finds a selected-or-not environment of the project by name or key.
func (w *Workspace) Env(sel string) (flagsmith.Environment, error) {
	sel = strings.TrimSpace(sel)
	for _, e := range w.allEnvs() {
		if strings.EqualFold(e.Name, sel) || e.APIKey == sel {
			return e, nil
		}
	}
	var names []string
	for _, e := range w.allEnvs() {
		names = append(names, e.Name)
	}
	return flagsmith.Environment{}, fmt.Errorf("no environment %q in project %q (available: %s)", sel, w.Catalog.Project.Name, strings.Join(names, ", "))
}

// allEnvs is the full environment list, kept separately from the selection.
func (w *Workspace) allEnvs() []flagsmith.Environment {
	if w.all == nil { // workspaces built in tests
		return w.Envs
	}
	return w.all
}

// LoadFlags fetches every feature's state in every selected environment,
// concurrently, after the environments' running experiments. progress, if
// set, is called after each flag.
func (w *Workspace) LoadFlags(ctx context.Context, progress func(done, total int)) error {
	eg, ectx := errgroup.WithContext(ctx)
	for _, env := range w.Envs {
		eg.Go(func() error {
			if err := w.RefreshExperiments(ectx, env); err != nil {
				return fmt.Errorf("%s experiments: %w", env.Name, err)
			}
			return nil
		})
	}
	if err := eg.Wait(); err != nil {
		return err
	}

	features := w.Catalog.Features()
	total := len(features) * len(w.Envs)
	var (
		done int
		pmu  sync.Mutex
	)
	g, gctx := errgroup.WithContext(ctx)
	g.SetLimit(8)
	for _, env := range w.Envs {
		for _, feature := range features {
			g.Go(func() error {
				if err := w.RefreshFlag(gctx, env, feature.Name); err != nil {
					return fmt.Errorf("%s / %s: %w", env.Name, feature.Name, err)
				}
				if progress != nil {
					pmu.Lock()
					done++
					progress(done, total)
					pmu.Unlock()
				}
				return nil
			})
		}
	}
	return g.Wait()
}

// RefreshFlag re-reads one flag from the server.
func (w *Workspace) RefreshFlag(ctx context.Context, env flagsmith.Environment, featureName string) error {
	feature, ok := w.Catalog.Feature(featureName)
	if !ok {
		return fmt.Errorf("no feature %q in project %q", featureName, w.Catalog.Project.Name)
	}
	raw, err := w.Client.GetFlag(ctx, env.APIKey, feature.ID)
	if err != nil {
		return err
	}
	w.SetFlag(env, w.ToModel(env, feature, raw))
	return nil
}

// ToModel converts a flag read from an environment into the model. While an
// experiment runs on the flag there, the override on its hidden rollout
// segment is left out: it belongs to the experiment, not to the flag's
// configuration, and Flagsmith keeps it whatever flagferry writes.
func (w *Workspace) ToModel(env flagsmith.Environment, feature flagsmith.Feature, raw *flagsmith.Flag) *model.Flag {
	if _, ok := w.Experiment(env, feature.Name); ok {
		own := *raw
		own.SegmentOverrides = nil
		for _, o := range raw.SegmentOverrides {
			if w.Catalog.KnownSegment(o.Segment.ID) {
				own.SegmentOverrides = append(own.SegmentOverrides, o)
			}
		}
		raw = &own
	}
	return w.Catalog.ToModel(feature, raw)
}

// RefreshExperiments re-reads which flags have an active experiment in an
// environment.
func (w *Workspace) RefreshExperiments(ctx context.Context, env flagsmith.Environment) error {
	exps, err := w.Client.ListExperiments(ctx, env.APIKey)
	if err != nil {
		return err
	}
	active := map[string]flagsmith.Experiment{}
	for _, e := range exps {
		if e.Active() {
			active[e.Feature.Name] = e
		}
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.experiments[env.APIKey] = active
	return nil
}

// Experiment returns the active experiment on a flag in an environment, if any.
func (w *Workspace) Experiment(env flagsmith.Environment, feature string) (flagsmith.Experiment, bool) {
	w.mu.RLock()
	defer w.mu.RUnlock()
	e, ok := w.experiments[env.APIKey][feature]
	return e, ok
}

// SetFlag stores a flag state for an environment.
func (w *Workspace) SetFlag(env flagsmith.Environment, f *model.Flag) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.flags[env.APIKey] == nil {
		w.flags[env.APIKey] = map[string]*model.Flag{}
	}
	w.flags[env.APIKey][f.Feature] = f
}

// Flag returns a loaded flag (nil if not loaded).
func (w *Workspace) Flag(env flagsmith.Environment, feature string) *model.Flag {
	w.mu.RLock()
	defer w.mu.RUnlock()
	return w.flags[env.APIKey][feature]
}

// FeatureNames lists the project's live features, sorted.
func (w *Workspace) FeatureNames() []string {
	var out []string
	for _, f := range w.Catalog.Features() {
		out = append(out, f.Name)
	}
	return out
}
