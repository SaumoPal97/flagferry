package tui

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"github.com/charmbracelet/bubbles/spinner"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/SaumoPal97/flagferry/internal/flagsmith"
	"github.com/SaumoPal97/flagferry/internal/flagsmithtest"
	"github.com/SaumoPal97/flagferry/internal/workspace"
)

// opened is the interactive view after it has loaded the fake Demo Shop.
// Features are listed alphabetically: dark_mode, new_checkout,
// pricing_page_experiment, search_results_limit.
func opened(t *testing.T) (model, *flagsmithtest.Server, string) {
	t.Helper()
	return openedWith(t, func(*flagsmithtest.Server) {})
}

// openedWith is opened, after setting up the fake Flagsmith first.
func openedWith(t *testing.T, setup func(*flagsmithtest.Server)) (model, *flagsmithtest.Server, string) {
	t.Helper()
	lipgloss.SetColorProfile(termenv.Ascii)
	srv := flagsmithtest.New(t)
	setup(srv)
	backups := t.TempDir()
	open := func(ctx context.Context) (*workspace.Workspace, error) {
		client, err := flagsmith.New(srv.URL, flagsmithtest.Key)
		if err != nil {
			return nil, err
		}
		return workspace.Open(ctx, client, "")
	}
	m := newModel(context.Background(), Options{Open: open, BackupDir: backups}, &bridge{})
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 34})
	m = settle(next.(model), m.Init())
	if m.mode != modeGrid {
		t.Fatalf("view did not load: mode %d, status %q", m.mode, m.status)
	}
	return m, srv, backups
}

// press sends keys the way a user types them and runs whatever they start.
func press(m model, keys ...string) model {
	for _, k := range keys {
		var msg tea.KeyMsg
		switch k {
		case "right":
			msg = tea.KeyMsg{Type: tea.KeyRight}
		case "left":
			msg = tea.KeyMsg{Type: tea.KeyLeft}
		case "down":
			msg = tea.KeyMsg{Type: tea.KeyDown}
		case "space":
			msg = tea.KeyMsg{Type: tea.KeySpace, Runes: []rune{' '}}
		case "enter":
			msg = tea.KeyMsg{Type: tea.KeyEnter}
		case "esc":
			msg = tea.KeyMsg{Type: tea.KeyEsc}
		case "ctrl+u":
			msg = tea.KeyMsg{Type: tea.KeyCtrlU}
		default:
			msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		}
		next, cmd := m.Update(msg)
		m = settle(next.(model), cmd)
	}
	return m
}

// settle runs commands to completion, skipping spinner animation frames.
func settle(m model, cmd tea.Cmd) model {
	if cmd == nil {
		return m
	}
	switch msg := cmd().(type) {
	case tea.BatchMsg:
		for _, c := range msg {
			m = settle(m, c)
		}
	case spinner.TickMsg, tea.QuitMsg, nil:
	default:
		next, more := m.Update(msg)
		m = settle(next.(model), more)
	}
	return m
}

func TestGridShowsWhatDriftedFromTheSource(t *testing.T) {
	// Given
	m, _, _ := opened(t)

	// When
	view := m.View()

	// Then
	if path := os.Getenv("FLAGFERRY_SNAPSHOT"); path != "" {
		_ = os.WriteFile(path, []byte(view), 0o644)
	}
	for _, want := range []string{"Demo Shop", "★ DEVELOPMENT", "▸ STAGING", "dark_mode", "≠ OFF \"v1\"", "⚠ 3 of 4 flags differ from Development"} {
		if !strings.Contains(view, want) {
			t.Errorf("view missing %q:\n%s", want, view)
		}
	}
}

func TestDetailPaneListsTheChangesTheTargetNeeds(t *testing.T) {
	// Given
	m, _, _ := opened(t)

	// When
	m = press(m, "down", "right")

	// Then
	for _, want := range []string{"new_checkout", "Development → Production", "5 difference(s)", "To match, Production needs:", `segment internal_staff`} {
		if !strings.Contains(m.View(), want) {
			t.Errorf("detail pane missing %q:\n%s", want, m.View())
		}
	}
}

func TestMarkingEveryDriftedFlagTogglesOnAndOff(t *testing.T) {
	// Given
	m, _, _ := opened(t)

	// When
	marked := press(m, "right", "a")
	cleared := press(marked, "a")

	// Then
	if len(marked.marked) != 3 || marked.marked["dark_mode"] {
		t.Errorf("marks = %v, want the 3 drifted flags", marked.marked)
	}
	if len(cleared.marked) != 0 || cleared.status != "Cleared marks." {
		t.Errorf("marks = %v, status %q", cleared.marked, cleared.status)
	}
}

func TestInteractiveViewPromotesEveryMarkedFlagAndVerifies(t *testing.T) {
	// Given
	m, srv, backups := opened(t)

	// When
	m = press(m, "right", "a", "p")

	// Then
	if m.mode != modeConfirm || !strings.Contains(m.View(), "Promote 3 flag(s) from Development to Production?") {
		t.Fatalf("no confirmation:\n%s", m.View())
	}

	// When
	m = press(m, "y")

	// Then
	if !strings.HasPrefix(m.status, "✓ Promoted 3 flag(s) to Production and verified.  Undo: flagferry import "+backups) {
		t.Errorf("status = %q", m.status)
	}
	if n := len(srv.Flag(flagsmithtest.Prod, flagsmithtest.NewCheckout).SegmentOverrides); n != 3 {
		t.Errorf("Production new_checkout has %d overrides, want 3", n)
	}
	if files, _ := os.ReadDir(backups); len(files) != 1 {
		t.Errorf("%d backups saved, want 1", len(files))
	}
	if !strings.Contains(m.View(), "⚠ 1 of 4 flags differs from Development") {
		t.Errorf("only Staging's new_checkout should still differ:\n%s", m.View())
	}
}

func TestInteractiveViewCancelWritesNothing(t *testing.T) {
	// Given
	m, srv, _ := opened(t)

	// When
	m = press(m, "right", "a", "p", "n")

	// Then
	if m.status != "Cancelled. Nothing was written." || srv.Puts() != 0 {
		t.Errorf("status %q, %d writes", m.status, srv.Puts())
	}
}

func TestInteractiveViewLeavesUnmarkedFlagsAlone(t *testing.T) {
	// Given
	m, srv, _ := opened(t)

	// When
	m = press(m, "right", "a", "down", "space", "p", "y")

	// Then
	if !strings.HasPrefix(m.status, "✓ Promoted 2 flag(s) to Production") {
		t.Errorf("status = %q", m.status)
	}
	if prod := srv.Flag(flagsmithtest.Prod, flagsmithtest.NewCheckout); prod.EnvironmentDefault.Enabled {
		t.Errorf("unmarked new_checkout was promoted: %+v", prod)
	}
}

func TestInteractiveViewPromotesFromProductionBackToDevelopment(t *testing.T) {
	// Given
	m, srv, _ := opened(t)

	// When
	m = press(m, "right", "s")

	// Then
	if m.status != "Source is now Production. Cells show what differs from it." || !strings.Contains(m.View(), "★ PRODUCTION") {
		t.Fatalf("status %q\n%s", m.status, m.View())
	}

	// When
	m = press(m, "down", "p", "y")

	// Then
	if !strings.HasPrefix(m.status, "✓ Promoted 1 flag(s) to Development") {
		t.Errorf("status = %q", m.status)
	}
	if dev := srv.Flag(flagsmithtest.Dev, flagsmithtest.NewCheckout); dev.EnvironmentDefault.Enabled || len(dev.SegmentOverrides) != 0 {
		t.Errorf("Development new_checkout = %+v, want Production's (off, no overrides)", dev)
	}
}

func TestInteractiveViewRefusesToOverwriteAFlagChangedSinceThePreview(t *testing.T) {
	// Given
	m, srv, _ := opened(t)
	m = press(m, "right", "down", "p")
	srv.SetFlag(flagsmithtest.Prod, flagsmithtest.NewCheckout, flagsmith.Flag{
		EnvironmentDefault: flagsmith.FlagState{Enabled: true, Value: &flagsmith.FlagValue{Type: "string", Value: "hotfix"}},
	})

	// When
	m = press(m, "y")

	// Then
	if !strings.HasPrefix(m.status, "✗ 1 failed (new_checkout: target flag changed since the preview") || !m.statusBad {
		t.Errorf("status = %q", m.status)
	}
	if got := srv.Flag(flagsmithtest.Prod, flagsmithtest.NewCheckout).EnvironmentDefault.Value.Value; got != "hotfix" {
		t.Errorf("the hotfix was overwritten with %q", got)
	}
}

func TestInteractiveViewSaysWhenTheTargetAlreadyMatches(t *testing.T) {
	// Given
	m, srv, _ := opened(t)

	// When
	m = press(m, "p")

	// Then
	if m.status != "✓ Already in sync: Staging matches Development." || srv.Puts() != 0 {
		t.Errorf("status %q, %d writes", m.status, srv.Puts())
	}
}

func TestInteractiveViewFiltersHelpsAndReloads(t *testing.T) {
	// Given
	m, _, _ := opened(t)

	// When
	filtered := press(m, "f")
	help := press(m, "?")
	back := press(help, "x")
	reloaded := press(m, "right", "r")

	// Then
	if strings.Contains(filtered.View(), "dark_mode") {
		t.Errorf("filter kept an in-sync flag:\n%s", filtered.View())
	}
	if !strings.Contains(help.View(), "mark / unmark the flag for a batch promotion") {
		t.Errorf("help:\n%s", help.View())
	}
	if back.mode != modeGrid {
		t.Errorf("any key should leave help, mode %d", back.mode)
	}
	if reloaded.mode != modeGrid || reloaded.dstEnv().Name != "Production" {
		t.Errorf("reload lost the chosen target: mode %d, target %s", reloaded.mode, reloaded.dstEnv().Name)
	}
}

func TestInteractiveViewShowsLoadingProgress(t *testing.T) {
	// Given
	lipgloss.SetColorProfile(termenv.Ascii)
	m := newModel(context.Background(), Options{}, &bridge{})

	// When
	connecting := m.View()
	next, _ := m.Update(progressMsg{done: 3, total: 12})

	// Then
	if !strings.Contains(connecting, "Connecting to Flagsmith…") {
		t.Errorf("view:\n%s", connecting)
	}
	if !strings.Contains(next.(model).View(), "Loading flags… 3/12") {
		t.Errorf("view:\n%s", next.(model).View())
	}
}

func TestInteractiveViewExitsWithTheConnectionError(t *testing.T) {
	// Given
	failure := errors.New("dial tcp: connection refused")
	m := newModel(context.Background(), Options{Open: func(context.Context) (*workspace.Workspace, error) { return nil, failure }}, &bridge{})

	// When
	m = settle(m, m.load())

	// Then
	if !errors.Is(m.fatal, failure) {
		t.Errorf("fatal = %v", m.fatal)
	}
}

func TestToggleTurnsAFlagOffInTheTargetEnvironment(t *testing.T) {
	// Given dark_mode is on everywhere
	m, srv, backups := opened(t)
	m = press(m, "right")

	// When
	m = press(m, "t")

	// Then
	if m.mode != modeConfirm || !strings.Contains(m.View(), "Turn dark_mode off in Production?") || !strings.Contains(m.View(), "default · enabled  on → off") {
		t.Fatalf("no confirmation:\n%s", m.View())
	}

	// When
	m = press(m, "y")

	// Then
	if !strings.HasPrefix(m.status, "✓ Turned dark_mode off in Production and verified.  Undo: flagferry import "+backups) {
		t.Errorf("status = %q", m.status)
	}
	if srv.Flag(flagsmithtest.Prod, flagsmithtest.DarkMode).EnvironmentDefault.Enabled {
		t.Error("dark_mode is still on in Production")
	}
	if !srv.Flag(flagsmithtest.Stg, flagsmithtest.DarkMode).EnvironmentDefault.Enabled {
		t.Error("only the target environment may change")
	}
	if !strings.Contains(m.View(), "≠ OFF") {
		t.Errorf("grid should show Production now differs:\n%s", m.View())
	}
}

func TestToggleTurnsAnOffFlagOnAndKeepsItsOverrides(t *testing.T) {
	// Given new_checkout is off in Production
	m, srv, _ := opened(t)

	// When
	m = press(m, "right", "down", "t", "y")

	// Then
	if !strings.HasPrefix(m.status, "✓ Turned new_checkout on in Production and verified.") {
		t.Errorf("status = %q", m.status)
	}
	prod := srv.Flag(flagsmithtest.Prod, flagsmithtest.NewCheckout)
	if !prod.EnvironmentDefault.Enabled || prod.EnvironmentDefault.Value.Value != "v1" || srv.Puts() != 1 {
		t.Errorf("Production = %+v after %d writes, want on with its value unchanged", prod, srv.Puts())
	}
}

func TestCancellingAToggleWritesNothing(t *testing.T) {
	// Given
	m, srv, _ := opened(t)

	// When
	m = press(m, "t", "n")

	// Then
	if m.status != "Cancelled. Nothing was written." || srv.Puts() != 0 {
		t.Errorf("status %q, %d writes", m.status, srv.Puts())
	}
}

func TestEditSetsANewValueInTheTargetEnvironment(t *testing.T) {
	// Given new_checkout serves "v1" in Production
	m, srv, _ := opened(t)

	// When
	m = press(m, "right", "down", "e")

	// Then
	if m.mode != modeEdit || !strings.Contains(m.View(), "Set the value of new_checkout in Production") || !strings.Contains(m.View(), "> v1") {
		t.Fatalf("no editor:\n%s", m.View())
	}

	// When
	m = press(m, "ctrl+u", "v3", "enter")

	// Then
	if m.mode != modeConfirm || !strings.Contains(m.View(), `Set new_checkout to "v3" in Production?`) || !strings.Contains(m.View(), `"v1" → "v3"`) {
		t.Fatalf("no confirmation:\n%s", m.View())
	}

	// When
	m = press(m, "y")

	// Then
	if !strings.HasPrefix(m.status, `✓ Set new_checkout to "v3" in Production and verified.  Undo: flagferry import `) {
		t.Errorf("status = %q", m.status)
	}
	prod := srv.Flag(flagsmithtest.Prod, flagsmithtest.NewCheckout).EnvironmentDefault
	if prod.Value.Value != "v3" || prod.Enabled {
		t.Errorf("Production = %+v, want off with value v3", prod)
	}
}

func TestEditKeepsNumbersAsNumbers(t *testing.T) {
	// Given search_results_limit is the integer 20 in Production
	m, srv, _ := opened(t)

	// When
	m = press(m, "right", "down", "down", "down", "e", "ctrl+u", "35", "enter", "y")

	// Then
	got := srv.Flag(flagsmithtest.Prod, flagsmithtest.SearchLimit).EnvironmentDefault.Value
	if got.Type != "integer" || got.Value != "35" {
		t.Errorf("value = %+v, want integer 35 (status %q)", got, m.status)
	}
}

func TestEditWithoutChangingTheValueWritesNothing(t *testing.T) {
	// Given
	m, srv, _ := opened(t)

	// When
	m = press(m, "right", "down", "e", "enter")

	// Then
	if m.mode != modeGrid || m.status != `✓ Nothing to change: new_checkout already serves "v1" in Production.` || srv.Puts() != 0 {
		t.Errorf("mode %d, status %q, %d writes", m.mode, m.status, srv.Puts())
	}
}

func TestEscCancelsAnEditAndKeysAreTypedNotObeyed(t *testing.T) {
	// Given
	m, srv, _ := opened(t)

	// When
	typing := press(m, "e", "ctrl+u", "q")
	cancelled := press(typing, "esc")

	// Then
	if typing.mode != modeEdit || typing.input.Value() != "q" {
		t.Errorf("q should be typed into the value, mode %d, value %q", typing.mode, typing.input.Value())
	}
	if cancelled.mode != modeGrid || cancelled.status != "Edit cancelled. Nothing was written." || srv.Puts() != 0 {
		t.Errorf("mode %d, status %q, %d writes", cancelled.mode, cancelled.status, srv.Puts())
	}
}

func TestAFlagInAnExperimentIsMarkedAndLeftAlone(t *testing.T) {
	// Given Staging, the target, runs an experiment on pricing_page_experiment
	m, srv, _ := openedWith(t, func(srv *flagsmithtest.Server) {
		srv.StartExperiment(flagsmithtest.Stg, flagsmithtest.Pricing, "Annual or monthly first")
	})
	m = press(m, "down", "down")

	// Then the cell and the detail pane say so
	view := m.View()
	for _, want := range []string{"⚗ ON", `⚗ Staging is running the experiment "Annual or monthly first" on this flag.`} {
		if !strings.Contains(view, want) {
			t.Errorf("view is missing %q:\n%s", want, view)
		}
	}

	for _, key := range []string{"p", "t", "e"} {
		// When
		m = press(m, key)

		// Then
		if m.mode != modeGrid || !strings.Contains(m.status, "spoil the results") {
			t.Errorf("%s: mode %d, status %q", key, m.mode, m.status)
		}
	}
	if srv.Puts() != 0 {
		t.Errorf("%d writes, want none", srv.Puts())
	}
}

func TestPromotingEverythingHoldsBackTheFlagInAnExperiment(t *testing.T) {
	// Given Production runs an experiment on pricing_page_experiment
	m, srv, _ := openedWith(t, func(srv *flagsmithtest.Server) {
		srv.StartExperiment(flagsmithtest.Prod, flagsmithtest.Pricing, "Annual or monthly first")
	})

	// When every flag that differs in Production is marked and previewed
	m = press(m, "right", "a", "p")

	// Then the preview says the flag is held back
	if view := m.View(); !strings.Contains(view, `⚗ pricing_page_experiment  held back: Production is running the experiment "Annual or monthly first" on it`) {
		t.Errorf("preview is missing the held-back flag:\n%s", view)
	}

	// When the promotion is applied
	m = press(m, "y")

	// Then the rest is promoted and the experiment's flag is left alone
	if !strings.HasPrefix(m.status, "✓ Promoted 2 flag(s) to Production and verified. ⚗ Held back, in an experiment: pricing_page_experiment.") {
		t.Errorf("status = %q", m.status)
	}
	if srv.Puts() != 2 {
		t.Errorf("%d writes, want 2", srv.Puts())
	}
}
