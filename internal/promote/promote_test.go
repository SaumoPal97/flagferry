package promote

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/SaumoPal97/flagferry/internal/flagsmith"
	"github.com/SaumoPal97/flagferry/internal/workspace"
)

// fakeFlagsmith serves GET/PUT for the __future__ flag API from memory.
type fakeFlagsmith struct {
	mu    sync.Mutex
	flags map[string]*flagsmith.Flag // "envKey/featureID"
	puts  int
}

func (f *fakeFlagsmith) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	// api / __future__ / environments / {key} / features / {id}
	key := parts[3] + "/" + parts[5]
	switch r.Method {
	case http.MethodGet:
		json.NewEncoder(w).Encode(f.flags[key])
	case http.MethodPut:
		var body flagsmith.Flag
		json.NewDecoder(r.Body).Decode(&body)
		f.flags[key] = &body
		f.puts++
		json.NewEncoder(w).Encode(body)
	}
}

func setup(t *testing.T) (*workspace.Workspace, *fakeFlagsmith, flagsmith.Environment, flagsmith.Environment) {
	t.Helper()
	dev := flagsmith.Environment{ID: 1, Name: "Development", APIKey: "DEV"}
	prod := flagsmith.Environment{ID: 2, Name: "Production", APIKey: "PROD"}
	fake := &fakeFlagsmith{flags: map[string]*flagsmith.Flag{
		"DEV/10": {
			EnvironmentDefault: flagsmith.FlagState{Enabled: true, Value: &flagsmith.FlagValue{Type: "string", Value: "v2"}},
			SegmentOverrides: []flagsmith.SegmentOverride{
				{Segment: flagsmith.SegmentRef{ID: 1}, Priority: 0, FlagState: flagsmith.FlagState{Enabled: true}},
			},
		},
		"PROD/10": {EnvironmentDefault: flagsmith.FlagState{Enabled: false}},
	}}
	srv := httptest.NewServer(fake)
	t.Cleanup(srv.Close)
	client, err := flagsmith.New(srv.URL, "key")
	if err != nil {
		t.Fatal(err)
	}
	catalog := workspace.NewCatalog(flagsmith.Project{ID: 1, Name: "Demo"},
		[]flagsmith.Feature{{ID: 10, Name: "checkout", Type: "STANDARD"}},
		[]flagsmith.Segment{{ID: 1, Name: "beta"}})
	w := workspace.New(client, catalog, []flagsmith.Environment{dev, prod})
	if err := w.LoadFlags(context.Background(), nil); err != nil {
		t.Fatal(err)
	}
	return w, fake, dev, prod
}

func TestPromoteAppliesAndVerifies(t *testing.T) {
	w, fake, dev, prod := setup(t)
	plan := Between(w, "checkout", dev, prod)
	if plan.Err != nil || plan.NoOp() {
		t.Fatalf("plan = %+v", plan)
	}
	if len(plan.Changes) != 3 { // enabled, value, + segment beta
		t.Fatalf("changes = %v", plan.Changes)
	}
	res := Apply(context.Background(), w, []*Plan{plan})[0]
	if res.Err != nil || !res.Applied || !res.Verified {
		t.Fatalf("result = %+v", res)
	}
	if fake.puts != 1 {
		t.Errorf("puts = %d", fake.puts)
	}
	// Promoting again is a no-op and does not write.
	again := Between(w, "checkout", dev, prod)
	if !again.NoOp() {
		t.Fatalf("expected no-op, got %v", again.Changes)
	}
	Apply(context.Background(), w, []*Plan{again})
	if fake.puts != 1 {
		t.Errorf("no-op promote wrote to the server")
	}
}

func TestPromoteRefusesStaleTarget(t *testing.T) {
	w, fake, dev, prod := setup(t)
	plan := Between(w, "checkout", dev, prod)

	// Someone flips the flag in the dashboard after the preview.
	fake.mu.Lock()
	fake.flags["PROD/10"] = &flagsmith.Flag{EnvironmentDefault: flagsmith.FlagState{Enabled: true}}
	fake.mu.Unlock()

	res := Apply(context.Background(), w, []*Plan{plan})[0]
	if !errors.Is(res.Err, ErrStale) || res.Applied {
		t.Fatalf("result = %+v", res)
	}
	if fake.puts != 0 {
		t.Error("stale plan must not write")
	}
	// The workspace now holds the fresh state, so a re-plan sees the edit.
	if w.Flag(prod, "checkout").Default.Enabled != true {
		t.Error("workspace not refreshed after stale detection")
	}
}

func TestPlanErrors(t *testing.T) {
	w, _, dev, _ := setup(t)
	if p := Between(w, "checkout", dev, dev); p.Err == nil {
		t.Error("same source and target should fail")
	}
	if p := Between(w, "missing", dev, flagsmith.Environment{Name: "X", APIKey: "X"}); p.Err == nil {
		t.Error("unknown flag should fail")
	}
}
