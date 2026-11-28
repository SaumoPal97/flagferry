package tui

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/SaumoPal97/flagferry/internal/flagsmith"
	"github.com/SaumoPal97/flagferry/internal/workspace"
)

// fake serves the __future__ flag API from memory.
type fake struct {
	mu    sync.Mutex
	flags map[string]*flagsmith.Flag
}

func (f *fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	p := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	key := p[3] + "/" + p[5]
	if r.Method == http.MethodPut {
		var body flagsmith.Flag
		json.NewDecoder(r.Body).Decode(&body)
		f.flags[key] = &body
	}
	json.NewEncoder(w).Encode(f.flags[key])
}

func val(s string) *flagsmith.FlagValue { return &flagsmith.FlagValue{Type: "string", Value: s} }

func loadedModel(t *testing.T) model {
	t.Helper()
	lipgloss.SetColorProfile(termenv.Ascii)
	srv := httptest.NewServer(&fake{flags: map[string]*flagsmith.Flag{
		"DEV/1": {EnvironmentDefault: flagsmith.FlagState{Enabled: true, Value: val("v2")}, SegmentOverrides: []flagsmith.SegmentOverride{{Segment: flagsmith.SegmentRef{ID: 1}, FlagState: flagsmith.FlagState{Enabled: true}}}},
		"STG/1": {EnvironmentDefault: flagsmith.FlagState{Enabled: true, Value: val("v2")}, SegmentOverrides: []flagsmith.SegmentOverride{{Segment: flagsmith.SegmentRef{ID: 1}, FlagState: flagsmith.FlagState{Enabled: true}}}},
		"PRD/1": {EnvironmentDefault: flagsmith.FlagState{Enabled: false, Value: val("v1")}, SegmentOverrides: []flagsmith.SegmentOverride{}},
		"DEV/2": {EnvironmentDefault: flagsmith.FlagState{Enabled: true}, SegmentOverrides: []flagsmith.SegmentOverride{}},
		"STG/2": {EnvironmentDefault: flagsmith.FlagState{Enabled: true}, SegmentOverrides: []flagsmith.SegmentOverride{}},
		"PRD/2": {EnvironmentDefault: flagsmith.FlagState{Enabled: true}, SegmentOverrides: []flagsmith.SegmentOverride{}},
	}})
	t.Cleanup(srv.Close)
	client, _ := flagsmith.New(srv.URL, "key")
	envs := []flagsmith.Environment{{ID: 1, Name: "Development", APIKey: "DEV"}, {ID: 2, Name: "Staging", APIKey: "STG"}, {ID: 3, Name: "Production", APIKey: "PRD"}}
	catalog := workspace.NewCatalog(flagsmith.Project{ID: 1, Name: "Demo Shop"},
		[]flagsmith.Feature{{ID: 1, Name: "new_checkout"}, {ID: 2, Name: "dark_mode"}},
		[]flagsmith.Segment{{ID: 1, Name: "beta_testers"}})
	w := workspace.New(client, catalog, envs)
	if err := w.LoadFlags(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	m := newModel(context.Background(), Options{BackupDir: t.TempDir()}, &bridge{})
	mm, _ := m.Update(tea.WindowSizeMsg{Width: 110, Height: 30})
	mm, _ = mm.Update(loadedMsg{w})
	return mm.(model)
}

func press(t *testing.T, m model, keys ...string) model {
	t.Helper()
	for _, k := range keys {
		var msg tea.KeyMsg
		switch k {
		case "right":
			msg = tea.KeyMsg{Type: tea.KeyRight}
		case "down":
			msg = tea.KeyMsg{Type: tea.KeyDown}
		case "esc":
			msg = tea.KeyMsg{Type: tea.KeyEsc}
		default:
			msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(k)}
		}
		next, _ := m.Update(msg)
		m = next.(model)
	}
	return m
}

func TestGridShowsDrift(t *testing.T) {
	m := loadedModel(t)
	view := m.View()
	if os.Getenv("FLAGFERRY_SNAPSHOT") != "" {
		os.WriteFile(os.Getenv("FLAGFERRY_SNAPSHOT"), []byte(view), 0o644)
	}
	for _, want := range []string{"Demo Shop", "★ DEVELOPMENT", "▸ STAGING", "dark_mode", "new_checkout", "≠ OFF \"v1\"", "1 of 2 flags differ"} {
		if !strings.Contains(view, want) {
			t.Errorf("view missing %q:\n%s", want, view)
		}
	}
}

func TestPromoteFlow(t *testing.T) {
	m := loadedModel(t)
	// rows are sorted: dark_mode, new_checkout. Move to new_checkout, target Production.
	m = press(t, m, "down", "right")
	if m.dstEnv().Name != "Production" {
		t.Fatalf("target = %s", m.dstEnv().Name)
	}
	if !strings.Contains(m.View(), "To match, Production needs:") {
		t.Fatalf("detail pane missing:\n%s", m.View())
	}
	m = press(t, m, "p")
	if m.mode != modeConfirm || !strings.Contains(m.View(), "Promote 1 flag(s) from Development to Production?") {
		t.Fatalf("confirm not shown:\n%s", m.View())
	}
	m = press(t, m, "n")
	if m.mode != modeGrid || !strings.Contains(m.status, "Cancelled") {
		t.Fatalf("cancel failed: %v %q", m.mode, m.status)
	}

	m = press(t, m, "p")
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("y")})
	m = next.(model)
	if m.mode != modeApplying {
		t.Fatalf("mode = %v", m.mode)
	}
	// Run the apply command synchronously (skip the spinner tick in the batch).
	var applied appliedMsg
	for _, c := range cmd().(tea.BatchMsg) {
		if msg, ok := c().(appliedMsg); ok {
			applied = msg
		}
	}
	next, _ = m.Update(applied)
	m = next.(model)
	if m.statusBad || !strings.Contains(m.status, "Promoted 1 flag(s) to Production and verified") || !strings.Contains(m.status, "Undo: flagferry import") {
		t.Fatalf("status = %q", m.status)
	}
	if !strings.Contains(m.View(), "✓ all 2 flags match Development") {
		t.Errorf("after promotion everything should match:\n%s", m.View())
	}
}

func TestSourceSwitchAndMarks(t *testing.T) {
	m := loadedModel(t)
	m = press(t, m, "right", "s") // Production becomes the source
	if m.srcEnv().Name != "Production" || m.dstEnv().Name == "Production" {
		t.Fatalf("src=%s dst=%s", m.srcEnv().Name, m.dstEnv().Name)
	}
	m = press(t, m, "a")
	if !m.marked["new_checkout"] || m.marked["dark_mode"] {
		t.Fatalf("marks = %v", m.marked)
	}
	m = press(t, m, "a")
	if len(m.marked) != 0 {
		t.Fatalf("second 'a' should clear marks: %v", m.marked)
	}
	m = press(t, m, "f")
	if got := m.features(); len(got) != 1 || got[0] != "new_checkout" {
		t.Fatalf("only-drifted filter = %v", got)
	}
}
