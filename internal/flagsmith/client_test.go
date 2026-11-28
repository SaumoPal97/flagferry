package flagsmith

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func newTestClient(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c, err := New(srv.URL+"/api/v1/", "secret")
	if err != nil {
		t.Fatal(err)
	}
	c.maxRetries = 1
	return c
}

func TestFlagsmithURLsAreReducedToTheInstanceRoot(t *testing.T) {
	cases := map[string]string{
		"":                                 "http://localhost:8000",
		"http://localhost:8000/":           "http://localhost:8000",
		"https://flags.example.com/api/v1": "https://flags.example.com",
		"https://x.dev/flagsmith/api/v1/":  "https://x.dev/flagsmith",
	}
	for in, want := range cases {
		// Given / When
		u, err := NormalizeBaseURL(in)

		// Then
		if err != nil {
			t.Fatalf("%q: %v", in, err)
		}
		if u.String() != want {
			t.Errorf("NormalizeBaseURL(%q) = %q, want %q", in, u, want)
		}
	}
	if _, err := NormalizeBaseURL("not a url"); err == nil { // Given / When / Then
		t.Error("expected error for invalid URL")
	}
}

func TestListsFollowEveryPageOnTheConfiguredHost(t *testing.T) {
	// Given
	var host string
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if got := r.Header.Get("Authorization"); got != "Api-Key secret" {
			t.Errorf("Authorization = %q", got)
		}
		switch r.URL.Query().Get("page") {
		case "":
			// Absolute next link pointing at a *different* host, like a
			// misconfigured FLAGSMITH_DOMAIN would produce.
			json.NewEncoder(w).Encode(map[string]any{
				"next":    "http://wrong-host:9999/api/v1/projects/1/features/?page=2",
				"results": []Feature{{ID: 1, Name: "a"}},
			})
		case "2":
			host = r.Host
			json.NewEncoder(w).Encode(map[string]any{"next": nil, "results": []Feature{{ID: 2, Name: "b"}}})
		}
	})

	// When
	got, err := c.ListFeatures(context.Background(), 1)

	// Then
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[1].Name != "b" {
		t.Fatalf("got %+v", got)
	}
	if strings.Contains(host, "wrong-host") {
		t.Error("followed next link to the wrong host")
	}
}

func TestUnpaginatedListsAreRead(t *testing.T) {
	// Given
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		w.Write([]byte(`[{"id":3,"name":"Demo","organisation":1}]`))
	})

	// When
	got, err := c.ListProjects(context.Background())

	// Then
	if err != nil || len(got) != 1 || got[0].Name != "Demo" {
		t.Fatalf("got %+v, %v", got, err)
	}
}

func TestWritesSendTheShapeTheFlagAPIExpects(t *testing.T) {
	// Given
	var body map[string]any
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPut || r.URL.Path != "/api/__future__/environments/ENV/features/7/" {
			t.Errorf("unexpected %s %s", r.Method, r.URL.Path)
		}
		data, _ := io.ReadAll(r.Body)
		json.Unmarshal(data, &body)
		w.Write(data)
	})

	// When
	_, err := c.ReplaceFlag(context.Background(), "ENV", 7, &Flag{
		EnvironmentDefault: FlagState{Enabled: true},
	})

	// Then
	if err != nil {
		t.Fatal(err)
	}
	def := body["environment_default"].(map[string]any)
	if _, has := def["variants"]; has {
		t.Error("variants must be omitted for standard features")
	}
	if v, has := def["value"]; !has || v != nil {
		t.Error("value must be sent as explicit null")
	}
	if so, ok := body["segment_overrides"].([]any); !ok || len(so) != 0 {
		t.Errorf("segment_overrides must be [], got %#v", body["segment_overrides"])
	}
}

func TestServerErrorsAreExplained(t *testing.T) {
	// Given
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.Contains(r.URL.Path, "/features/1/"):
			w.WriteHeader(400)
			w.Write([]byte(`{"environment_default":{"variants":["Feature is not multivariate."]}}`))
		case strings.Contains(r.URL.Path, "/features/2/"):
			w.WriteHeader(404)
			w.Write([]byte(`<html>Not Found</html>`))
		default:
			w.WriteHeader(401)
		}
	})

	// When
	_, invalid := c.GetFlag(context.Background(), "ENV", 1)
	_, missing := c.GetFlag(context.Background(), "ENV", 2)
	_, unauthorised := c.ListProjects(context.Background())

	// Then
	if err := invalid; err == nil || !strings.Contains(err.Error(), "environment_default.variants: Feature is not multivariate.") {
		t.Errorf("400 error = %v", err)
	}
	if err := missing; err == nil || !strings.Contains(err.Error(), "2.263") || !IsNotFound(err) {
		t.Errorf("404 error = %v", err)
	}
	if err := unauthorised; err == nil || !strings.Contains(err.Error(), "Admin API key") {
		t.Errorf("401 error = %v", err)
	}
}

func TestVariantsAreNamedByKeyThenValue(t *testing.T) {
	// Given
	s, k, empty := "annual_first", "annual", ""

	// When / Then
	if got := (MVOption{StringValue: &s}).Label(); got != "annual_first" {
		t.Error(got)
	}
	if got := (MVOption{StringValue: &s, Key: &k}).Label(); got != "annual" {
		t.Error(got)
	}
	if got := (MVOption{ID: 9, Key: &empty}).Label(); got != "variant-9" {
		t.Error(got)
	}
}

func TestExperimentsAreEmptyWhenFlagsmithHasNoExperimentation(t *testing.T) {
	for name, status := range map[string]int{"turned off": http.StatusForbidden, "older Flagsmith": http.StatusNotFound} {
		t.Run(name, func(t *testing.T) {
			// Given
			c := newTestClient(t, func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) })

			// When
			exps, err := c.ListExperiments(context.Background(), "ENV")

			// Then
			if err != nil || len(exps) != 0 {
				t.Errorf("experiments %v, err %v", exps, err)
			}
		})
	}
}

func TestExperimentsAreListedWithTheirFeature(t *testing.T) {
	// Given
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/environments/ENV/experiments/" {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = io.WriteString(w, `{"count":2,"next":null,"results":[
			{"id":1,"name":"Plan order","status":"running","feature":{"id":7,"name":"pricing"}},
			{"id":2,"name":"Old test","status":"completed","feature":{"id":7,"name":"pricing"}}]}`)
	})

	// When
	exps, err := c.ListExperiments(context.Background(), "ENV")

	// Then
	if err != nil || len(exps) != 2 || exps[0].Feature.Name != "pricing" || !exps[0].Active() || exps[1].Active() {
		t.Errorf("experiments %+v, err %v", exps, err)
	}
}
