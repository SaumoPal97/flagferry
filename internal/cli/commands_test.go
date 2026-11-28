package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/SaumoPal97/flagferry/internal/flagsmith"
	"github.com/SaumoPal97/flagferry/internal/flagsmithtest"
)

// result is what one flagferry invocation printed and returned.
type result struct {
	stdout, stderr string
	code           int
}

// flagferry runs the CLI against the fake Flagsmith, as a user would in a shell.
func flagferry(t *testing.T, srv *flagsmithtest.Server, args ...string) result {
	t.Helper()
	var stdout, stderr bytes.Buffer
	args = append([]string{"--api-url", srv.URL, "--api-key", flagsmithtest.Key}, args...)
	code := Execute(context.Background(), args, &stdout, &stderr)
	return result{stdout.String(), stderr.String(), code}
}

func TestDiffShowsHowManyFlagsDriftedFromTheSource(t *testing.T) {
	// Given
	srv := flagsmithtest.New(t)

	// When
	got := flagferry(t, srv, "diff")

	// Then
	if got.code != ExitOK {
		t.Fatalf("exit %d, stderr: %s", got.code, got.stderr)
	}
	for _, want := range []string{"Demo Shop", "DEVELOPMENT (source)", "new_checkout", "dark_mode", "⚠ 3 of 4 flags differ from Development."} {
		if !strings.Contains(got.stdout, want) {
			t.Errorf("grid is missing %q:\n%s", want, got.stdout)
		}
	}
	if strings.Contains(got.stdout, "old_banner") {
		t.Errorf("archived features must not be listed:\n%s", got.stdout)
	}
}

func TestDiffFailsCIWhenEnvironmentsHaveDrifted(t *testing.T) {
	// Given
	srv := flagsmithtest.New(t)

	// When
	got := flagferry(t, srv, "diff", "--fail-on-drift", "--only-drift")

	// Then
	if got.code != ExitDrift {
		t.Fatalf("exit %d, want %d", got.code, ExitDrift)
	}
	if !strings.Contains(got.stderr, "drift: 3 flags differ from Development") {
		t.Errorf("stderr = %q", got.stderr)
	}
	if strings.Contains(got.stdout, "dark_mode") {
		t.Errorf("--only-drift must hide flags that are in sync:\n%s", got.stdout)
	}
}

func TestDiffPassesCIWhenEnvironmentsMatch(t *testing.T) {
	// Given
	srv := flagsmithtest.New(t)

	// When
	got := flagferry(t, srv, "diff", "dark_mode", "--fail-on-drift")

	// Then
	if got.code != ExitOK {
		t.Fatalf("exit %d, stderr: %s", got.code, got.stderr)
	}
	if !strings.Contains(got.stdout, "✓ dark_mode in sync") {
		t.Errorf("stdout = %q", got.stdout)
	}
}

func TestDiffOfOneFlagListsEveryChangeTheTargetNeeds(t *testing.T) {
	// Given
	srv := flagsmithtest.New(t)

	// When
	got := flagferry(t, srv, "diff", "new_checkout", "--from", "Development", "--to", "Production")

	// Then
	if got.code != ExitOK {
		t.Fatalf("exit %d, stderr: %s", got.code, got.stderr)
	}
	for _, want := range []string{
		"Development → Production  5 changes",
		`default · value         "v1" → "v2"`,
		`segment internal_staff  add  on "v2-debug"`,
		`segment india           add  on "v2-upi-first"`,
		"⚠ 1 of 1 flag differs from Development.",
	} {
		if !strings.Contains(got.stdout, want) {
			t.Errorf("detail is missing %q:\n%s", want, got.stdout)
		}
	}
}

func TestDiffAsJSONForScripts(t *testing.T) {
	// Given
	srv := flagsmithtest.New(t)

	// When
	got := flagferry(t, srv, "diff", "--json", "--envs", "Staging,Production")

	// Then
	var report struct {
		Source  string `json:"source"`
		Drifted int    `json:"drifted"`
		Flags   []struct {
			Feature string `json:"feature"`
			InSync  bool   `json:"in_sync"`
		} `json:"flags"`
	}
	if err := json.Unmarshal([]byte(got.stdout), &report); err != nil {
		t.Fatalf("not JSON: %v\n%s", err, got.stdout)
	}
	if report.Source != "Staging" || report.Drifted != 3 || len(report.Flags) != 4 {
		t.Errorf("report = %+v", report)
	}
}

func TestDiffExplainsUnknownNames(t *testing.T) {
	// Given
	srv := flagsmithtest.New(t)

	for name, tc := range map[string]struct {
		args []string
		want string
	}{
		"unknown feature":     {[]string{"diff", "nope"}, `unknown feature(s) in project "Demo Shop": nope`},
		"unknown environment": {[]string{"diff", "--to", "QA"}, `no environment "QA"`},
		"one environment":     {[]string{"diff", "--envs", "Staging"}, "need at least two environments"},
	} {
		t.Run(name, func(t *testing.T) {
			// When
			got := flagferry(t, srv, tc.args...)

			// Then
			if got.code != ExitError || !strings.Contains(got.stderr, tc.want) {
				t.Errorf("exit %d, stderr %q, want %q", got.code, got.stderr, tc.want)
			}
		})
	}
}

func TestWrongAPIKeyIsExplained(t *testing.T) {
	// Given
	srv := flagsmithtest.New(t)

	// When
	var stdout, stderr bytes.Buffer
	code := Execute(context.Background(), []string{"diff", "--api-url", srv.URL, "--api-key", "wrong"}, &stdout, &stderr)

	// Then
	if code != ExitError || !strings.Contains(stderr.String(), "check FLAGSMITH_API_KEY is an organisation Admin API key") {
		t.Errorf("exit %d, stderr %q", code, stderr.String())
	}
}

func TestProjectMustBeChosenWhenTheKeySeesSeveral(t *testing.T) {
	// Given
	srv := flagsmithtest.New(t)
	srv.AddProject(2, "Other Shop")

	// When
	unspecified := flagferry(t, srv, "diff")
	chosen := flagferry(t, srv, "diff", "--project", "Demo Shop")

	// Then
	if unspecified.code != ExitError || !strings.Contains(unspecified.stderr, `pick one with --project: "Demo Shop" (id 1), "Other Shop" (id 2)`) {
		t.Errorf("exit %d, stderr %q", unspecified.code, unspecified.stderr)
	}
	if chosen.code != ExitOK {
		t.Errorf("exit %d, stderr %q", chosen.code, chosen.stderr)
	}
}

func TestPromoteDryRunWritesNothing(t *testing.T) {
	// Given
	srv := flagsmithtest.New(t)

	// When
	got := flagferry(t, srv, "promote", "new_checkout", "--to", "Production", "--from", "Development", "--dry-run")

	// Then
	if got.code != ExitOK {
		t.Fatalf("exit %d, stderr: %s", got.code, got.stderr)
	}
	if !strings.Contains(got.stdout, "Dry run: 1 flag would change in Production. Nothing was written.") {
		t.Errorf("stdout = %q", got.stdout)
	}
	if srv.Puts() != 0 {
		t.Errorf("%d writes on a dry run", srv.Puts())
	}
}

func TestPromoteRefusesToWriteWithoutATerminalOrYes(t *testing.T) {
	// Given
	srv := flagsmithtest.New(t)

	// When
	got := flagferry(t, srv, "promote", "new_checkout", "--to", "Production", "--from", "Development")

	// Then
	if got.code != ExitError || !strings.Contains(got.stderr, "re-run with --yes") {
		t.Errorf("exit %d, stderr %q", got.code, got.stderr)
	}
	if srv.Puts() != 0 {
		t.Errorf("%d writes without confirmation", srv.Puts())
	}
}

func TestPromoteCopiesTheWholeFlagAndCanBeUndone(t *testing.T) {
	// Given
	srv := flagsmithtest.New(t)
	backups := t.TempDir()
	before := srv.Flag(flagsmithtest.Prod, flagsmithtest.NewCheckout)

	// When
	got := flagferry(t, srv, "promote", "new_checkout", "--from", "Development", "--to", "Production", "--yes", "--backup-dir", backups)

	// Then
	if got.code != ExitOK {
		t.Fatalf("exit %d, stderr: %s", got.code, got.stderr)
	}
	if !strings.Contains(got.stdout, "✓ new_checkout  updated in Production and verified") {
		t.Errorf("stdout = %q", got.stdout)
	}
	prod := srv.Flag(flagsmithtest.Prod, flagsmithtest.NewCheckout)
	dev := srv.Flag(flagsmithtest.Dev, flagsmithtest.NewCheckout)
	if !prod.EnvironmentDefault.Enabled || prod.EnvironmentDefault.Value.Value != "v2" || len(prod.SegmentOverrides) != 3 {
		t.Errorf("Production = %+v, want Development's %+v", prod, dev)
	}
	undo := regexp.MustCompile(`Undo with: flagferry import (\S+) --env "Production"`).FindStringSubmatch(got.stdout)
	if undo == nil {
		t.Fatalf("no undo command in:\n%s", got.stdout)
	}

	// When
	restored := flagferry(t, srv, "import", undo[1], "--env", "Production", "--yes", "--no-backup")

	// Then
	if restored.code != ExitOK {
		t.Fatalf("undo: exit %d, stderr: %s", restored.code, restored.stderr)
	}
	after := srv.Flag(flagsmithtest.Prod, flagsmithtest.NewCheckout)
	if after.EnvironmentDefault.Enabled != before.EnvironmentDefault.Enabled ||
		after.EnvironmentDefault.Value.Value != before.EnvironmentDefault.Value.Value ||
		len(after.SegmentOverrides) != 0 {
		t.Errorf("after undo Production = %+v, want %+v", after, before)
	}
}

func TestPromoteTakesTheSourceFromThePreviousEnvironment(t *testing.T) {
	// Given
	srv := flagsmithtest.New(t)

	// When
	got := flagferry(t, srv, "promote", "new_checkout", "--to", "Staging", "--yes", "--no-backup")

	// Then
	if got.code != ExitOK {
		t.Fatalf("exit %d, stderr: %s", got.code, got.stderr)
	}
	if !strings.Contains(got.stdout, "Demo Shop Development → Staging") {
		t.Errorf("stdout = %q", got.stdout)
	}
	if n := len(srv.Flag(flagsmithtest.Stg, flagsmithtest.NewCheckout).SegmentOverrides); n != 3 {
		t.Errorf("Staging has %d overrides, want 3", n)
	}
}

func TestPromoteAllOnlyWritesTheFlagsThatDiffer(t *testing.T) {
	// Given
	srv := flagsmithtest.New(t)

	// When
	got := flagferry(t, srv, "promote", "--all", "--from", "Development", "--to", "Production", "--yes", "--no-backup")
	check := flagferry(t, srv, "diff", "--from", "Development", "--to", "Production", "--fail-on-drift")

	// Then
	if got.code != ExitOK {
		t.Fatalf("exit %d, stderr: %s", got.code, got.stderr)
	}
	if srv.Puts() != 3 {
		t.Errorf("%d writes, want 3 (new_checkout, pricing_page_experiment, search_results_limit)", srv.Puts())
	}
	if check.code != ExitOK {
		t.Errorf("Production still differs:\n%s", check.stdout)
	}
	again := flagferry(t, srv, "promote", "--all", "--from", "Development", "--to", "Production", "--yes")
	if !strings.Contains(again.stdout, "✓ Every flag in Production already matches Development.") {
		t.Errorf("second run stdout = %q", again.stdout)
	}
}

func TestPromoteCopiesABTestWeights(t *testing.T) {
	// Given
	srv := flagsmithtest.New(t)

	// When
	got := flagferry(t, srv, "promote", "pricing_page_experiment", "--from", "Development", "--to", "Production", "--yes", "--no-backup")

	// Then
	if got.code != ExitOK {
		t.Fatalf("exit %d, stderr: %s", got.code, got.stderr)
	}
	weights := map[int]float64{}
	for _, v := range srv.Flag(flagsmithtest.Prod, flagsmithtest.Pricing).EnvironmentDefault.Variants {
		weights[v.ID] = v.Weight
	}
	if weights[flagsmithtest.AnnualFirst] != 34 || weights[flagsmithtest.MonthlyFirst] != 33 {
		t.Errorf("Production weights = %v, want annual_first 34, monthly_first 33", weights)
	}
}

func TestPromoteNeedsATargetAndFlags(t *testing.T) {
	// Given
	srv := flagsmithtest.New(t)

	for name, tc := range map[string]struct {
		args []string
		want string
	}{
		"no target":           {[]string{"promote", "new_checkout"}, "--to is required"},
		"no flags":            {[]string{"promote", "--to", "Production"}, "pass --all"},
		"first environment":   {[]string{"promote", "new_checkout", "--to", "Development"}, "Development is the first environment"},
		"unknown environment": {[]string{"promote", "new_checkout", "--to", "QA"}, `no environment "QA"`},
	} {
		t.Run(name, func(t *testing.T) {
			// When
			got := flagferry(t, srv, tc.args...)

			// Then
			if got.code != ExitError || !strings.Contains(got.stderr, tc.want) {
				t.Errorf("exit %d, stderr %q, want %q", got.code, got.stderr, tc.want)
			}
		})
	}
}

func TestCheckCatchesProductionDriftingFromItsManifest(t *testing.T) {
	// Given
	srv := flagsmithtest.New(t)
	file := filepath.Join(t.TempDir(), "production.yaml")
	exported := flagferry(t, srv, "export", "--env", "Production", "-o", file)
	if exported.code != ExitOK || !strings.Contains(exported.stderr, "Exported 4 flags from Production to "+file) {
		t.Fatalf("export: exit %d, stderr %q", exported.code, exported.stderr)
	}

	// When
	inSync := flagferry(t, srv, "check", file, "--env", "Production")

	// Then
	if inSync.code != ExitOK || !strings.Contains(inSync.stdout, "✓ Production matches "+file+".") {
		t.Fatalf("exit %d, stdout %q", inSync.code, inSync.stdout)
	}

	// Given someone changes Production by hand
	edited := srv.Flag(flagsmithtest.Prod, flagsmithtest.SearchLimit)
	edited.EnvironmentDefault.Value = &flagsmith.FlagValue{Type: "integer", Value: "99"}
	srv.SetFlag(flagsmithtest.Prod, flagsmithtest.SearchLimit, edited)

	// When
	drifted := flagferry(t, srv, "check", file, "--env", "Production")

	// Then
	if drifted.code != ExitDrift || !strings.Contains(drifted.stderr, "⚠ 1 flag differs in Production from "+file+".") {
		t.Fatalf("exit %d, stderr %q", drifted.code, drifted.stderr)
	}
	if !strings.Contains(drifted.stdout, "default · value   99 → 20") {
		t.Errorf("stdout = %q", drifted.stdout)
	}

	// When
	restored := flagferry(t, srv, "import", file, "--env", "Production", "--yes", "--no-backup")

	// Then
	if restored.code != ExitOK {
		t.Fatalf("import: exit %d, stderr %q", restored.code, restored.stderr)
	}
	if got := srv.Flag(flagsmithtest.Prod, flagsmithtest.SearchLimit).EnvironmentDefault.Value.Value; got != "20" {
		t.Errorf("search_results_limit = %s after import, want 20", got)
	}
}

func TestExportWritesTheManifestToStdout(t *testing.T) {
	// Given
	srv := flagsmithtest.New(t)

	// When
	got := flagferry(t, srv, "export", "--env", "Development", "new_checkout")

	// Then
	if got.code != ExitOK {
		t.Fatalf("exit %d, stderr: %s", got.code, got.stderr)
	}
	for _, want := range []string{"environment: Development", "- feature: new_checkout", "- segment: internal_staff", "value: v2-debug"} {
		if !strings.Contains(got.stdout, want) {
			t.Errorf("manifest is missing %q:\n%s", want, got.stdout)
		}
	}
}

func TestImportRefusesManifestsThatDontMatchTheProject(t *testing.T) {
	// Given
	srv := flagsmithtest.New(t)
	dir := t.TempDir()
	unknown := filepath.Join(dir, "unknown.yaml")
	invalid := filepath.Join(dir, "invalid.yaml")
	if err := os.WriteFile(unknown, []byte("version: 1\nflags:\n  - feature: nope\n    enabled: true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(invalid, []byte("version: 1\nflags:\n  - feature: dark_mode\n    colour: blue\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	for name, tc := range map[string]struct {
		args []string
		want string
	}{
		"unknown feature": {[]string{"import", unknown, "--env", "Production", "--yes"}, "1 flag could not be planned"},
		"invalid file":    {[]string{"check", invalid, "--env", "Production"}, "field colour not found"},
		"missing env":     {[]string{"import", unknown}, "--env is required"},
		"missing file":    {[]string{"check", filepath.Join(dir, "missing.yaml"), "--env", "Production"}, "missing.yaml"},
	} {
		t.Run(name, func(t *testing.T) {
			// When
			got := flagferry(t, srv, tc.args...)

			// Then
			if got.code != ExitError || !strings.Contains(got.stderr, tc.want) {
				t.Errorf("exit %d, stderr %q, want %q", got.code, got.stderr, tc.want)
			}
			if srv.Puts() != 0 {
				t.Errorf("%d writes", srv.Puts())
			}
		})
	}
}

func TestVersionIsPrinted(t *testing.T) {
	// Given
	var stdout, stderr bytes.Buffer

	// When
	code := Execute(context.Background(), []string{"--version"}, &stdout, &stderr)

	// Then
	if code != ExitOK || stdout.String() != "flagferry version dev\n" {
		t.Errorf("exit %d, stdout %q", code, stdout.String())
	}
}

func TestDiffMarksFlagsThatAreInAnExperiment(t *testing.T) {
	// Given
	srv := flagsmithtest.New(t)
	srv.StartExperiment(flagsmithtest.Stg, flagsmithtest.Pricing, "Annual or monthly first")

	// When
	grid := flagferry(t, srv, "diff")
	detail := flagferry(t, srv, "diff", "pricing_page_experiment")
	asJSON := flagferry(t, srv, "diff", "pricing_page_experiment", "--json")

	// Then
	for _, want := range []string{"⚗ experiment", "⚗ = an experiment is running on the flag there."} {
		if !strings.Contains(grid.stdout, want) {
			t.Errorf("grid is missing %q:\n%s", want, grid.stdout)
		}
	}
	if want := `⚗ Staging is running the experiment "Annual or monthly first" on this flag.`; !strings.Contains(detail.stdout, want) {
		t.Errorf("detail is missing %q:\n%s", want, detail.stdout)
	}
	if strings.Contains(detail.stdout, "segment-") {
		t.Errorf("the experiment's rollout override must not show as a difference:\n%s", detail.stdout)
	}
	if !strings.Contains(asJSON.stdout, `"experiment": "Annual or monthly first"`) {
		t.Errorf("JSON is missing the experiment:\n%s", asJSON.stdout)
	}
}

func TestPromoteRefusesAFlagInAnExperiment(t *testing.T) {
	// Given
	srv := flagsmithtest.New(t)
	srv.StartExperiment(flagsmithtest.Stg, flagsmithtest.Pricing, "Annual or monthly first")

	// When
	into := flagferry(t, srv, "promote", "pricing_page_experiment", "--to", "Staging", "--yes")
	out := flagferry(t, srv, "promote", "pricing_page_experiment", "--from", "Staging", "--to", "Production", "--yes")

	// Then
	if into.code != ExitError || !strings.Contains(into.stdout, "spoil the results") {
		t.Errorf("into Staging: exit %d\n%s", into.code, into.stdout)
	}
	if out.code != ExitError || !strings.Contains(out.stdout, "then promote the winner") {
		t.Errorf("out of Staging: exit %d\n%s", out.code, out.stdout)
	}
	if srv.Puts() != 0 {
		t.Errorf("%d writes, want none", srv.Puts())
	}
}

func TestExportNotesAFlagInAnExperiment(t *testing.T) {
	// Given
	srv := flagsmithtest.New(t)
	srv.StartExperiment(flagsmithtest.Stg, flagsmithtest.Pricing, "Annual or monthly first")

	// When
	got := flagferry(t, srv, "export", "--env", "Staging", "pricing_page_experiment")

	// Then
	if got.code != ExitOK || !strings.Contains(got.stderr, `Note: pricing_page_experiment is in the experiment "Annual or monthly first" in Staging`) {
		t.Errorf("exit %d, stderr: %s", got.code, got.stderr)
	}
}

func TestAReleaseHoldsBackOnlyTheFlagInAnExperiment(t *testing.T) {
	// Given Production runs an experiment on pricing_page_experiment
	srv := flagsmithtest.New(t)
	srv.StartExperiment(flagsmithtest.Prod, flagsmithtest.Pricing, "Annual or monthly first")

	// When everything that differs is promoted to Production
	got := flagferry(t, srv, "promote", "--all", "--from", "Development", "--to", "Production", "--yes", "--no-backup")

	// Then the release goes ahead and the experiment's flag is left alone
	if got.code != ExitOK {
		t.Fatalf("exit %d\n%s\n%s", got.code, got.stdout, got.stderr)
	}
	want := `⚗ pricing_page_experiment  held back: Production is running the experiment "Annual or monthly first" on it`
	if !strings.Contains(got.stdout, want) || !strings.Contains(got.stdout, "1 flag held back") {
		t.Errorf("stdout is missing the held-back flag:\n%s", got.stdout)
	}
	if srv.Puts() != 2 {
		t.Errorf("%d writes, want 2 (new_checkout, search_results_limit)", srv.Puts())
	}
	if strings.Contains(got.stdout, "pricing_page_experiment  updated") {
		t.Errorf("the experiment's flag was written:\n%s", got.stdout)
	}
}
