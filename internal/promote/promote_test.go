package promote

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/SaumoPal97/flagferry/internal/flagsmith"
	"github.com/SaumoPal97/flagferry/internal/flagsmithtest"
	"github.com/SaumoPal97/flagferry/internal/model"
	"github.com/SaumoPal97/flagferry/internal/workspace"
)

// demoShop is the fake Demo Shop with every flag loaded.
func demoShop(t *testing.T) (*workspace.Workspace, *flagsmithtest.Server, flagsmith.Environment, flagsmith.Environment) {
	t.Helper()
	srv := flagsmithtest.New(t)
	client, err := flagsmith.New(srv.URL, flagsmithtest.Key)
	if err != nil {
		t.Fatal(err)
	}
	w, err := workspace.Open(context.Background(), client, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := w.LoadFlags(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	dev, _ := w.Env("Development")
	prod, _ := w.Env("Production")
	return w, srv, dev, prod
}

func TestPromotingWritesTheFlagOnceAndVerifiesIt(t *testing.T) {
	// Given
	w, srv, dev, prod := demoShop(t)
	plan := Between(w, "new_checkout", dev, prod)

	// When
	res := Apply(context.Background(), w, []*Plan{plan})[0]

	// Then
	if len(plan.Changes) != 5 { // enabled, value, + internal_staff, beta_testers, india
		t.Errorf("changes = %v", plan.Changes)
	}
	if res.Err != nil || !res.Applied || !res.Verified || srv.Puts() != 1 {
		t.Fatalf("result %+v after %d writes", res, srv.Puts())
	}
	if got := srv.Flag(flagsmithtest.Prod, flagsmithtest.NewCheckout).SegmentOverrides; len(got) != 3 || got[0].Segment.ID != flagsmithtest.InternalStaff {
		t.Errorf("Production overrides = %+v, want internal_staff first of 3", got)
	}
}

func TestPromotingAFlagThatAlreadyMatchesWritesNothing(t *testing.T) {
	// Given
	w, srv, dev, prod := demoShop(t)
	plan := Between(w, "dark_mode", dev, prod)

	// When
	res := Apply(context.Background(), w, []*Plan{plan})[0]

	// Then
	if !plan.NoOp() || res.Applied || srv.Puts() != 0 {
		t.Errorf("plan %v, result %+v, %d writes", plan.Changes, res, srv.Puts())
	}
}

func TestPromotingRefusesATargetChangedSinceThePreview(t *testing.T) {
	// Given
	w, srv, dev, prod := demoShop(t)
	plan := Between(w, "new_checkout", dev, prod)
	srv.SetFlag(flagsmithtest.Prod, flagsmithtest.NewCheckout, flagsmith.Flag{EnvironmentDefault: flagsmith.FlagState{Enabled: true}})

	// When
	res := Apply(context.Background(), w, []*Plan{plan})[0]

	// Then
	if !errors.Is(res.Err, ErrStale) || res.Applied || srv.Puts() != 0 {
		t.Fatalf("result %+v after %d writes", res, srv.Puts())
	}
	if !w.Flag(prod, "new_checkout").Default.Enabled {
		t.Error("the workspace should hold the edited state so a re-plan sees it")
	}
}

func TestPlansExplainWhyAFlagCannotBePromoted(t *testing.T) {
	// Given
	w, _, dev, prod := demoShop(t)
	unknownSegment := &model.Flag{Feature: "new_checkout", Overrides: []model.Override{{Segment: "vip"}}}

	for name, tc := range map[string]struct {
		plan *Plan
		want string
	}{
		"same environment": {Between(w, "new_checkout", dev, dev), `source and target are both "Development"`},
		"unknown flag":     {Between(w, "missing", dev, prod), `flag "missing" not loaded for Development`},
		"unknown segment":  {To(w, unknownSegment, "file.yaml", prod), "vip"},
	} {
		t.Run(name, func(t *testing.T) {
			// When
			res := Apply(context.Background(), w, []*Plan{tc.plan})[0]

			// Then
			if tc.plan.Err == nil || !strings.Contains(tc.plan.Err.Error(), tc.want) || res.Applied {
				t.Errorf("err %v, want %q", tc.plan.Err, tc.want)
			}
		})
	}
}

func TestBackupsAreManifestsOfTheTargetsPreviousState(t *testing.T) {
	// Given
	w, _, dev, prod := demoShop(t)
	plans := []*Plan{Between(w, "new_checkout", dev, prod), Between(w, "dark_mode", dev, prod)}
	dir := filepath.Join(t.TempDir(), "backups")
	at := time.Date(2026, 11, 28, 10, 15, 0, 0, time.UTC)

	// When
	path, err := SaveBackup("Demo Shop", prod, plans, dir, at)

	// Then
	if err != nil || filepath.Base(path) != "20261128-101500-demo-shop-production.yaml" {
		t.Fatalf("path %q, err %v", path, err)
	}
	data, _ := os.ReadFile(path)
	for _, want := range []string{"environment: Production", "- feature: new_checkout", "enabled: false", "value: v1"} {
		if !strings.Contains(string(data), want) {
			t.Errorf("backup is missing %q:\n%s", want, data)
		}
	}
	if strings.Contains(string(data), "dark_mode") {
		t.Errorf("flags that won't change must not be backed up:\n%s", data)
	}
}

func TestNothingToBackUpWhenNothingChanges(t *testing.T) {
	// Given
	w, _, dev, prod := demoShop(t)
	dir := t.TempDir()

	// When
	path, err := SaveBackup("Demo Shop", prod, []*Plan{Between(w, "dark_mode", dev, prod)}, dir, time.Now())

	// Then
	if path != "" || err != nil {
		t.Errorf("path %q, err %v", path, err)
	}
}

func TestBackupsGoUnderTheHomeDirectory(t *testing.T) {
	// Given
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)

	// When
	dir := DefaultBackupDir()

	// Then
	if dir != filepath.Join(home, ".flagferry", "backups") {
		t.Errorf("dir = %q", dir)
	}
}

func TestSlugMakesNamesSafeForFiles(t *testing.T) {
	// Given / When
	got := Slug("  Demo Shop / Prod (EU) ")

	// Then
	if got != "demo-shop---prod--eu" {
		t.Errorf("Slug = %q", got)
	}
}

func TestPromotingIntoAnEnvironmentRunningAnExperimentIsRefused(t *testing.T) {
	// Given
	srv := flagsmithtest.New(t)
	srv.StartExperiment(flagsmithtest.Stg, flagsmithtest.Pricing, "Annual or monthly first")
	w, dev, stg := loaded(t, srv, "Development", "Staging")

	// When
	plan := Between(w, "pricing_page_experiment", dev, stg)
	res := Apply(context.Background(), w, []*Plan{plan})[0]

	// Then
	var expErr *ExperimentError
	if !errors.As(plan.Err, &expErr) || expErr.Source || res.Applied || srv.Puts() != 0 {
		t.Fatalf("plan err %v, result %+v after %d writes", plan.Err, res, srv.Puts())
	}
	if want := `Staging is running the experiment "Annual or monthly first" on this flag: changing the flag there now would spoil the results`; !strings.Contains(plan.Err.Error(), want) {
		t.Errorf("err = %q, want it to contain %q", plan.Err, want)
	}
}

func TestPromotingOutOfAnEnvironmentRunningAnExperimentIsRefused(t *testing.T) {
	// Given
	srv := flagsmithtest.New(t)
	srv.StartExperiment(flagsmithtest.Stg, flagsmithtest.Pricing, "Annual or monthly first")
	w, stg, prod := loaded(t, srv, "Staging", "Production")

	// When
	plan := Between(w, "pricing_page_experiment", stg, prod)

	// Then
	var expErr *ExperimentError
	if !errors.As(plan.Err, &expErr) || !expErr.Source || !strings.Contains(plan.Err.Error(), "then promote the winner") {
		t.Fatalf("plan err %v", plan.Err)
	}
}

func TestAnExperimentStartedAfterThePreviewStopsTheWrite(t *testing.T) {
	// Given
	srv := flagsmithtest.New(t)
	w, dev, prod := loaded(t, srv, "Development", "Production")
	plan := Between(w, "pricing_page_experiment", dev, prod)
	srv.StartExperiment(flagsmithtest.Prod, flagsmithtest.Pricing, "Annual or monthly first")

	// When
	res := Apply(context.Background(), w, []*Plan{plan})[0]

	// Then
	if !errors.Is(res.Err, ErrExperiment) || res.Applied || srv.Puts() != 0 {
		t.Fatalf("result %+v after %d writes", res, srv.Puts())
	}
}

func TestTheWinnerOfAFinishedExperimentPromotesLikeAnyFlag(t *testing.T) {
	// Given
	srv := flagsmithtest.New(t)
	srv.StartExperiment(flagsmithtest.Stg, flagsmithtest.Pricing, "Annual or monthly first")
	srv.EndExperiment(flagsmithtest.Stg, flagsmithtest.Pricing, flagsmithtest.AnnualFirst)
	w, stg, prod := loaded(t, srv, "Staging", "Production")

	// When
	plan := Between(w, "pricing_page_experiment", stg, prod)
	res := Apply(context.Background(), w, []*Plan{plan})[0]

	// Then
	if res.Err != nil || !res.Verified {
		t.Fatalf("result %+v", res)
	}
	got := srv.Flag(flagsmithtest.Prod, flagsmithtest.Pricing).EnvironmentDefault
	if !got.Enabled || len(got.Variants) != 2 || got.Variants[0] != (flagsmith.Variant{ID: flagsmithtest.AnnualFirst, Weight: 100}) {
		t.Errorf("Production serves %+v, want annual_first at 100%%", got)
	}
}

// loaded opens the fake Demo Shop with every flag of the named environments loaded.
func loaded(t *testing.T, srv *flagsmithtest.Server, envs ...string) (*workspace.Workspace, flagsmith.Environment, flagsmith.Environment) {
	t.Helper()
	client, err := flagsmith.New(srv.URL, flagsmithtest.Key)
	if err != nil {
		t.Fatal(err)
	}
	w, err := workspace.Open(context.Background(), client, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := w.SelectEnvs(envs); err != nil {
		t.Fatal(err)
	}
	if err := w.LoadFlags(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	return w, w.Envs[0], w.Envs[1]
}
