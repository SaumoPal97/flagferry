//go:build integration

package tui

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/muesli/termenv"

	"github.com/SaumoPal97/flagferry/internal/flagsmith"
	"github.com/SaumoPal97/flagferry/internal/workspace"
)

// Renders the view against the demo stack into $FLAGFERRY_SNAPSHOT_DIR.
func TestLiveSnapshots(t *testing.T) {
	dir := os.Getenv("FLAGFERRY_SNAPSHOT_DIR")
	c, err := flagsmith.New(os.Getenv("FLAGSMITH_API_URL"), os.Getenv("FLAGSMITH_API_KEY"))
	if err != nil || dir == "" {
		t.Skip("needs FLAGSMITH_API_KEY and FLAGFERRY_SNAPSHOT_DIR")
	}
	lipgloss.SetColorProfile(termenv.Ascii)
	w, err := workspace.Open(context.Background(), c, "Demo Shop")
	if err != nil {
		t.Fatal(err)
	}
	if err := w.LoadFlags(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	m := newModel(context.Background(), Options{BackupDir: t.TempDir()}, &bridge{})
	mm, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 34})
	mm, _ = mm.Update(loadedMsg{w})
	m = mm.(model)
	snap := func(name string) {
		os.WriteFile(filepath.Join(dir, name+".txt"), []byte(m.View()), 0o644)
	}
	snap("1-grid")
	m = press(t, m, "down", "down", "down", "down", "down", "right")
	snap("2-new_checkout-production")
	m = press(t, m, "a", "p")
	snap("3-confirm-all")
	m = press(t, m, "n", "?")
	snap("4-help")
}
