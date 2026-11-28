package workspace

import (
	"context"
	"testing"

	"github.com/SaumoPal97/flagferry/internal/flagsmith"
	"github.com/SaumoPal97/flagferry/internal/flagsmithtest"
)

func load(t *testing.T, srv *flagsmithtest.Server) *Workspace {
	t.Helper()
	client, err := flagsmith.New(srv.URL, flagsmithtest.Key)
	if err != nil {
		t.Fatal(err)
	}
	w, err := Open(context.Background(), client, "")
	if err != nil {
		t.Fatal(err)
	}
	if err := w.LoadFlags(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	return w
}

func TestAnExperimentsRolloutOverrideIsNotPartOfTheFlag(t *testing.T) {
	// Given
	srv := flagsmithtest.New(t)
	srv.StartExperiment(flagsmithtest.Stg, flagsmithtest.Pricing, "Annual or monthly first")

	// When
	w := load(t, srv)

	// Then
	stg, _ := w.Env("Staging")
	exp, ok := w.Experiment(stg, "pricing_page_experiment")
	if !ok || exp.Name != "Annual or monthly first" || exp.Status != flagsmith.ExperimentRunning {
		t.Fatalf("experiment = %+v, %v", exp, ok)
	}
	if f := w.Flag(stg, "pricing_page_experiment"); len(f.Overrides) != 0 {
		t.Errorf("overrides = %+v, want the rollout override left out", f.Overrides)
	}
	dev, _ := w.Env("Development")
	if _, ok := w.Experiment(dev, "pricing_page_experiment"); ok {
		t.Error("the experiment only runs in Staging")
	}
}

func TestACompletedExperimentNoLongerManagesTheFlag(t *testing.T) {
	// Given
	srv := flagsmithtest.New(t)
	srv.StartExperiment(flagsmithtest.Stg, flagsmithtest.Pricing, "Annual or monthly first")
	srv.EndExperiment(flagsmithtest.Stg, flagsmithtest.Pricing, flagsmithtest.AnnualFirst)

	// When
	w := load(t, srv)

	// Then
	stg, _ := w.Env("Staging")
	if _, ok := w.Experiment(stg, "pricing_page_experiment"); ok {
		t.Error("a completed experiment must not count as active")
	}
}

func TestFlagsLoadWhenExperimentationIsTurnedOff(t *testing.T) {
	// Given
	srv := flagsmithtest.New(t)
	srv.ExperimentationOff = true

	// When
	w := load(t, srv)

	// Then
	stg, _ := w.Env("Staging")
	if _, ok := w.Experiment(stg, "pricing_page_experiment"); ok || w.Flag(stg, "pricing_page_experiment") == nil {
		t.Error("flags should load, with no experiments")
	}
}
