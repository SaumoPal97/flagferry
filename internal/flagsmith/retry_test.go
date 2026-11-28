package flagsmith

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
)

// flaky answers with the given statuses in turn, then succeeds.
func flaky(t *testing.T, calls *atomic.Int32, statuses ...int) *Client {
	t.Helper()
	return newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		n := int(calls.Add(1))
		if n <= len(statuses) {
			w.WriteHeader(statuses[n-1])
			_, _ = w.Write([]byte(`{"detail": "try later"}`))
			return
		}
		if r.Method == http.MethodPut {
			_, _ = w.Write([]byte(`{"environment_default": {"enabled": true}, "segment_overrides": []}`))
			return
		}
		_, _ = w.Write([]byte(`[]`))
	})
}

func TestReadsAreRetriedAfterAServerError(t *testing.T) {
	// Given
	var calls atomic.Int32
	c := flaky(t, &calls, http.StatusBadGateway)

	// When
	_, err := c.ListProjects(context.Background())

	// Then
	if err != nil || calls.Load() != 2 {
		t.Errorf("err %v after %d calls, want success after 2", err, calls.Load())
	}
}

func TestWritesAreNotRetriedWhenTheServerMayHaveAppliedThem(t *testing.T) {
	// Given
	var calls atomic.Int32
	c := flaky(t, &calls, http.StatusInternalServerError)

	// When
	_, err := c.ReplaceFlag(context.Background(), "env", 1, &Flag{})

	// Then
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Status != http.StatusInternalServerError || calls.Load() != 1 {
		t.Errorf("err %v after %d calls, want one failed attempt", err, calls.Load())
	}
}

func TestWritesAreRetriedWhenRateLimited(t *testing.T) {
	// Given
	var calls atomic.Int32
	c := flaky(t, &calls, http.StatusTooManyRequests)

	// When
	_, err := c.ReplaceFlag(context.Background(), "env", 1, &Flag{})

	// Then
	if err != nil || calls.Load() != 2 {
		t.Errorf("err %v after %d calls, want success after 2", err, calls.Load())
	}
}

func TestGivingUpReturnsTheLastServerError(t *testing.T) {
	// Given
	var calls atomic.Int32
	c := flaky(t, &calls, http.StatusServiceUnavailable, http.StatusServiceUnavailable)

	// When
	_, err := c.ListProjects(context.Background())

	// Then
	if err == nil || !strings.Contains(err.Error(), "503 try later") || calls.Load() != 2 {
		t.Errorf("err %v after %d calls", err, calls.Load())
	}
}

func TestCancellingStopsRetrying(t *testing.T) {
	// Given
	var calls atomic.Int32
	c := flaky(t, &calls, http.StatusServiceUnavailable, http.StatusServiceUnavailable)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	// When
	_, err := c.ListProjects(ctx)

	// Then
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
}

func TestRequestsIdentifyFlagferry(t *testing.T) {
	// Given
	var agent string
	srv := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		agent = r.Header.Get("User-Agent")
		_, _ = w.Write([]byte(`[]`))
	})
	c, err := New(srv.BaseURL(), "secret", WithUserAgent("flagferry/v1.2.3"), WithHTTPClient(&http.Client{}))
	if err != nil {
		t.Fatal(err)
	}

	// When
	_, err = c.ListProjects(context.Background())

	// Then
	if err != nil || agent != "flagferry/v1.2.3" {
		t.Errorf("err %v, User-Agent %q", err, agent)
	}
}

func TestUnreadableResponsesAreReported(t *testing.T) {
	// Given
	c := newTestClient(t, func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`<html>proxy error</html>`))
	})

	// When
	_, err := c.GetFlag(context.Background(), "env", 1)

	// Then
	if err == nil || !strings.Contains(err.Error(), "decoding response") {
		t.Errorf("err = %v", err)
	}
}
