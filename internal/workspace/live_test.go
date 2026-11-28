//go:build integration

package workspace

import (
	"context"
	"os"
	"testing"

	"github.com/SaumoPal97/flagferry/internal/diff"
	"github.com/SaumoPal97/flagferry/internal/flagsmith"
)

// Run against the demo stack:
//
//	set -a; source demo/out/flagferry.env; set +a
//	go test -tags integration ./internal/workspace -run Live -v
func TestLiveDemoWorkspace(t *testing.T) {
	c, err := flagsmith.New(os.Getenv("FLAGSMITH_API_URL"), os.Getenv("FLAGSMITH_API_KEY"))
	if err != nil {
		t.Skip(err)
	}
	ctx := context.Background()
	w, err := Open(ctx, c, "Demo Shop")
	if err != nil {
		t.Fatal(err)
	}
	if err := w.LoadFlags(ctx, nil); err != nil {
		t.Fatal(err)
	}
	dev, _ := w.Env("development")
	prod, _ := w.Env("Production")
	for _, name := range w.FeatureNames() {
		changes := diff.Compare(w.Flag(prod, name), w.Flag(dev, name))
		t.Logf("%-26s %d change(s) Development → Production", name, len(changes))
		for _, ch := range changes {
			t.Logf("    %s", ch)
		}
	}
	if diff.Equal(w.Flag(prod, "new_checkout"), w.Flag(dev, "new_checkout")) {
		t.Error("demo data should have new_checkout drifted")
	}
	if !diff.Equal(w.Flag(prod, "dark_mode"), w.Flag(dev, "dark_mode")) {
		t.Error("dark_mode should be in sync")
	}
}
