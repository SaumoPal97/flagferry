// Package flagsmithtest is an in-memory Flagsmith for tests. It serves the
// Admin API endpoints flagferry reads and the __future__ flag API with its
// replace semantics, seeded with a small "Demo Shop" project.
package flagsmithtest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/SaumoPal97/flagferry/internal/flagsmith"
)

// Key is the Admin API key the server accepts.
const Key = "test-admin-key"

// Seeded ids.
const (
	ProjectID = 1

	NewCheckout  = 10 // standard, string value, segment overrides
	Pricing      = 11 // multivariate
	DarkMode     = 12 // standard, no value, in sync everywhere
	SearchLimit  = 13 // standard, integer value
	ArchivedFlag = 14 // archived: ignored by flagferry

	BetaTesters   = 1
	India         = 2
	InternalStaff = 3

	AnnualFirst  = 101
	MonthlyFirst = 102

	// RolloutSegment is the hidden segment an experiment serves its split
	// through. Like Flagsmith's system segments, it is not in the project's
	// segment list.
	RolloutSegment = 90
)

// Seeded environment keys, in creation order.
const (
	Dev  = "DEV-KEY"
	Stg  = "STG-KEY"
	Prod = "PROD-KEY"
)

// Server is a running fake Flagsmith.
type Server struct {
	*httptest.Server

	mu       sync.Mutex
	projects []flagsmith.Project
	envs     []flagsmith.Environment
	features []flagsmith.Feature
	segments []flagsmith.Segment
	flags    map[string]flagsmith.Flag // "envKey/featureID"
	puts     int

	experiments map[string][]flagsmith.Experiment // envKey → experiments

	// ExperimentationOff makes the experiments endpoint answer 403, as
	// Flagsmith does when Experimentation is turned off.
	ExperimentationOff bool
}

// New starts a fake Flagsmith seeded with the Demo Shop project; it is closed
// when the test ends.
func New(t testing.TB) *Server {
	t.Helper()
	s := &Server{flags: map[string]flagsmith.Flag{}, experiments: map[string][]flagsmith.Experiment{}}
	s.seed()
	s.Server = httptest.NewServer(s)
	t.Cleanup(s.Close)
	return s
}

// Flag returns the stored configuration of a feature in an environment.
func (s *Server) Flag(envKey string, featureID int) flagsmith.Flag {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.flags[flagKey(envKey, featureID)]
}

// SetFlag replaces a stored flag, as someone editing the dashboard would.
func (s *Server) SetFlag(envKey string, featureID int, f flagsmith.Flag) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.flags[flagKey(envKey, featureID)] = f
}

// Puts is how many flag writes the server accepted.
func (s *Server) Puts() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.puts
}

// AddProject adds an empty project, e.g. to test project selection.
func (s *Server) AddProject(id int, name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.projects = append(s.projects, flagsmith.Project{ID: id, Name: name, Organisation: 1})
}

// StartExperiment starts an experiment on a multivariate feature, as
// Flagsmith does: the default's variant weights drop to 0 (everyone outside
// the experiment gets control) and the split moves to an override on the
// hidden rollout segment.
func (s *Server) StartExperiment(envKey string, featureID int, name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	k := flagKey(envKey, featureID)
	f := s.flags[k]
	rollout := override(RolloutSegment, len(f.SegmentOverrides), true, f.EnvironmentDefault.Value)
	rollout.Variants = f.EnvironmentDefault.Variants
	f.EnvironmentDefault.Variants = nil
	for _, v := range rollout.Variants {
		f.EnvironmentDefault.Variants = append(f.EnvironmentDefault.Variants, flagsmith.Variant{ID: v.ID})
	}
	f.SegmentOverrides = append(append([]flagsmith.SegmentOverride(nil), f.SegmentOverrides...), rollout)
	s.flags[k] = f
	s.experiments[envKey] = append(s.experiments[envKey], flagsmith.Experiment{
		ID: len(s.experiments[envKey]) + 1, Name: name, Status: flagsmith.ExperimentRunning,
		Feature: flagsmith.ExperimentFeature{ID: featureID, Name: s.featureName(featureID)},
	})
}

// EndExperiment completes a feature's experiment and rolls the winning
// variant out to everyone, as Flagsmith does.
func (s *Server) EndExperiment(envKey string, featureID, winner int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, e := range s.experiments[envKey] {
		if e.Feature.ID == featureID {
			s.experiments[envKey][i].Status = flagsmith.ExperimentCompleted
		}
	}
	k := flagKey(envKey, featureID)
	f := s.flags[k]
	f.EnvironmentDefault.Enabled = true
	for i, v := range f.EnvironmentDefault.Variants {
		f.EnvironmentDefault.Variants[i].Weight = 0
		if v.ID == winner {
			f.EnvironmentDefault.Variants[i].Weight = 100
		}
	}
	f.SegmentOverrides = withoutSystem(f.SegmentOverrides)
	s.flags[k] = f
}

func (s *Server) featureName(id int) string {
	for _, ft := range s.features {
		if ft.ID == id {
			return ft.Name
		}
	}
	return ""
}

func withoutSystem(overrides []flagsmith.SegmentOverride) []flagsmith.SegmentOverride {
	out := []flagsmith.SegmentOverride{}
	for _, o := range overrides {
		if o.Segment.ID != RolloutSegment {
			out = append(out, o)
		}
	}
	return out
}

func flagKey(envKey string, featureID int) string { return envKey + "/" + strconv.Itoa(featureID) }

func str(v string) *flagsmith.FlagValue { return &flagsmith.FlagValue{Type: "string", Value: v} }
func integer(v int) *flagsmith.FlagValue {
	return &flagsmith.FlagValue{Type: "integer", Value: strconv.Itoa(v)}
}

func override(segment, priority int, enabled bool, v *flagsmith.FlagValue) flagsmith.SegmentOverride {
	return flagsmith.SegmentOverride{
		Segment:   flagsmith.SegmentRef{ID: segment},
		Priority:  priority,
		FlagState: flagsmith.FlagState{Enabled: enabled, Value: v},
	}
}

func (s *Server) seed() {
	key := func(k string) *string { return &k }
	s.projects = []flagsmith.Project{{ID: ProjectID, Name: "Demo Shop", Organisation: 1}}
	s.envs = []flagsmith.Environment{
		{ID: 1, Name: "Development", APIKey: Dev, Project: ProjectID},
		{ID: 2, Name: "Staging", APIKey: Stg, Project: ProjectID},
		{ID: 3, Name: "Production", APIKey: Prod, Project: ProjectID},
	}
	s.features = []flagsmith.Feature{
		{ID: NewCheckout, Name: "new_checkout", Type: "STANDARD"},
		{ID: Pricing, Name: "pricing_page_experiment", Type: "MULTIVARIATE", MultivariateOptions: []flagsmith.MVOption{
			{ID: AnnualFirst, Type: "unicode", StringValue: key("annual"), Key: key("annual_first")},
			{ID: MonthlyFirst, Type: "unicode", StringValue: key("monthly"), Key: key("monthly_first")},
		}},
		{ID: DarkMode, Name: "dark_mode", Type: "STANDARD"},
		{ID: SearchLimit, Name: "search_results_limit", Type: "STANDARD"},
		{ID: ArchivedFlag, Name: "old_banner", Type: "STANDARD", IsArchived: true},
	}
	s.segments = []flagsmith.Segment{
		{ID: BetaTesters, Name: "beta_testers"},
		{ID: India, Name: "india"},
		{ID: InternalStaff, Name: "internal_staff"},
	}

	on := func(v *flagsmith.FlagValue, o ...flagsmith.SegmentOverride) flagsmith.Flag {
		return flagsmith.Flag{EnvironmentDefault: flagsmith.FlagState{Enabled: true, Value: v}, SegmentOverrides: o}
	}
	ab := func(enabled bool, annual, monthly float64) flagsmith.Flag {
		return flagsmith.Flag{EnvironmentDefault: flagsmith.FlagState{
			Enabled: enabled, Value: str("control"),
			Variants: []flagsmith.Variant{{ID: AnnualFirst, Weight: annual}, {ID: MonthlyFirst, Weight: monthly}},
		}}
	}
	for k, f := range map[string]flagsmith.Flag{
		flagKey(Dev, NewCheckout): on(str("v2"),
			override(InternalStaff, 0, true, str("v2-debug")),
			override(BetaTesters, 1, true, str("v2")),
			override(India, 2, true, str("v2-upi-first"))),
		flagKey(Stg, NewCheckout):  on(str("v2"), override(BetaTesters, 0, true, str("v2"))),
		flagKey(Prod, NewCheckout): {EnvironmentDefault: flagsmith.FlagState{Enabled: false, Value: str("v1")}},

		flagKey(Dev, Pricing):  ab(true, 34, 33),
		flagKey(Stg, Pricing):  ab(true, 34, 33),
		flagKey(Prod, Pricing): ab(false, 0, 0),

		flagKey(Dev, DarkMode):  on(nil),
		flagKey(Stg, DarkMode):  on(nil),
		flagKey(Prod, DarkMode): on(nil),

		flagKey(Dev, SearchLimit):  on(integer(50)),
		flagKey(Stg, SearchLimit):  on(integer(50)),
		flagKey(Prod, SearchLimit): on(integer(20)),

		flagKey(Dev, ArchivedFlag):  on(nil),
		flagKey(Stg, ArchivedFlag):  on(nil),
		flagKey(Prod, ArchivedFlag): on(nil),
	} {
		s.flags[k] = f
	}
}

// ServeHTTP implements the subset of the Flagsmith API flagferry uses.
func (s *Server) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	w.Header().Set("Content-Type", "application/json")
	if r.Header.Get("Authorization") != "Api-Key "+Key {
		reply(w, http.StatusUnauthorized, map[string]string{"detail": "Invalid API key."})
		return
	}
	parts := strings.Split(strings.Trim(r.URL.Path, "/"), "/")
	switch {
	case r.URL.Path == "/api/v1/projects/":
		reply(w, http.StatusOK, s.projects)
	case r.URL.Path == "/api/v1/environments/":
		project, _ := strconv.Atoi(r.URL.Query().Get("project"))
		var out []flagsmith.Environment
		for _, e := range s.envs {
			if e.Project == project {
				out = append(out, e)
			}
		}
		reply(w, http.StatusOK, out)
	case len(parts) == 5 && parts[2] == "projects" && parts[4] == "features":
		reply(w, http.StatusOK, page(byProject(parts[3], s.features)))
	case len(parts) == 5 && parts[2] == "projects" && parts[4] == "segments":
		reply(w, http.StatusOK, page(byProject(parts[3], s.segments)))
	case len(parts) == 6 && parts[1] == "__future__" && parts[2] == "environments" && parts[4] == "features":
		s.serveFlag(w, r, parts[3], parts[5])
	case len(parts) == 5 && parts[2] == "environments" && parts[4] == "experiments":
		if s.ExperimentationOff {
			reply(w, http.StatusForbidden, map[string]string{"detail": "You do not have permission to perform this action."})
			return
		}
		reply(w, http.StatusOK, page(append([]flagsmith.Experiment{}, s.experiments[parts[3]]...)))
	default:
		reply(w, http.StatusNotFound, map[string]string{"detail": "Not found."})
	}
}

func byProject[T any](id string, items []T) []T {
	if id != strconv.Itoa(ProjectID) {
		return []T{}
	}
	return items
}

func (s *Server) serveFlag(w http.ResponseWriter, r *http.Request, envKey, featureID string) {
	id, _ := strconv.Atoi(featureID)
	k := flagKey(envKey, id)
	current, ok := s.flags[k]
	if !ok {
		reply(w, http.StatusNotFound, map[string]string{"detail": "Not found."})
		return
	}
	switch r.Method {
	case http.MethodGet:
		reply(w, http.StatusOK, current)
	case http.MethodPut:
		var body flagsmith.Flag
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			reply(w, http.StatusBadRequest, map[string]string{"detail": err.Error()})
			return
		}
		if msg := s.validate(id, body); msg != "" {
			reply(w, http.StatusBadRequest, map[string][]string{"non_field_errors": {msg}})
			return
		}
		// Replacing keeps the overrides Flagsmith manages itself.
		for _, o := range current.SegmentOverrides {
			if o.Segment.ID == RolloutSegment {
				body.SegmentOverrides = append(body.SegmentOverrides, o)
			}
		}
		s.flags[k] = body
		s.puts++
		reply(w, http.StatusOK, body)
	default:
		reply(w, http.StatusMethodNotAllowed, map[string]string{"detail": "Method not allowed."})
	}
}

// validate mirrors the API's checks: known segments, and variants only on
// multivariate features.
func (s *Server) validate(featureID int, f flagsmith.Flag) string {
	multivariate := false
	for _, ft := range s.features {
		if ft.ID == featureID {
			multivariate = ft.IsMultivariate()
		}
	}
	states := []flagsmith.FlagState{f.EnvironmentDefault}
	for _, o := range f.SegmentOverrides {
		known := false
		for _, sg := range s.segments {
			known = known || sg.ID == o.Segment.ID
		}
		if !known {
			return fmt.Sprintf("Segment %d does not exist.", o.Segment.ID)
		}
		states = append(states, o.FlagState)
	}
	for _, st := range states {
		if st.Variants != nil && !multivariate {
			return "Feature is not multivariate."
		}
	}
	return ""
}

func page[T any](items []T) map[string]any {
	return map[string]any{"count": len(items), "next": nil, "previous": nil, "results": items}
}

func reply(w http.ResponseWriter, status int, body any) {
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
