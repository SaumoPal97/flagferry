// Package flagsmith is a small client for the parts of the Flagsmith Admin API
// flagferry needs: listing projects, environments, features and segments, and
// reading / replacing a flag's full state through the __future__ flag API
// (Flagsmith 2.263+).
package flagsmith

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// DefaultBaseURL is where the demo stack (and a default self-hosted install) listens.
const DefaultBaseURL = "http://localhost:8000"

// Client talks to one Flagsmith instance with one credential.
type Client struct {
	base       *url.URL
	authHeader string
	http       *http.Client
	userAgent  string
	maxRetries int
}

// Option customises a Client.
type Option func(*Client)

// WithHTTPClient replaces the underlying HTTP client.
func WithHTTPClient(h *http.Client) Option { return func(c *Client) { c.http = h } }

// WithUserAgent sets the User-Agent header.
func WithUserAgent(ua string) Option { return func(c *Client) { c.userAgent = ua } }

// New creates a client. baseURL may include a trailing /api/v1 (as some
// tools expect); it is stripped. apiKey is an organisation Admin API key
// ("Api-Key" auth). A value prefixed with "Token " is sent as a user token.
func New(baseURL, apiKey string, opts ...Option) (*Client, error) {
	if strings.TrimSpace(apiKey) == "" {
		return nil, errors.New("missing Flagsmith Admin API key (set FLAGSMITH_API_KEY or pass --api-key)")
	}
	u, err := NormalizeBaseURL(baseURL)
	if err != nil {
		return nil, err
	}
	auth := "Api-Key " + apiKey
	if strings.HasPrefix(apiKey, "Token ") {
		auth = apiKey
	}
	c := &Client{
		base:       u,
		authHeader: auth,
		http:       &http.Client{Timeout: 30 * time.Second},
		userAgent:  "flagferry",
		maxRetries: 3,
	}
	for _, o := range opts {
		o(c)
	}
	return c, nil
}

// NormalizeBaseURL parses a Flagsmith URL and reduces it to the instance root.
func NormalizeBaseURL(raw string) (*url.URL, error) {
	if strings.TrimSpace(raw) == "" {
		raw = DefaultBaseURL
	}
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return nil, fmt.Errorf("invalid Flagsmith URL %q (expected e.g. %s)", raw, DefaultBaseURL)
	}
	p := strings.TrimRight(u.Path, "/")
	p = strings.TrimSuffix(p, "/api/v1")
	u.Path = strings.TrimRight(p, "/")
	u.RawQuery, u.Fragment = "", ""
	return u, nil
}

// BaseURL returns the instance root the client talks to.
func (c *Client) BaseURL() string { return c.base.String() }

// ---------------------------------------------------------------------------
// Errors
// ---------------------------------------------------------------------------

// APIError is a non-2xx response from Flagsmith.
type APIError struct {
	Method string
	Path   string
	Status int
	Body   string
}

func (e *APIError) Error() string {
	msg := summarizeErrorBody(e.Body)
	switch {
	case e.Status == http.StatusUnauthorized || e.Status == http.StatusForbidden:
		return fmt.Sprintf("Flagsmith rejected the credentials (%d) for %s %s — check FLAGSMITH_API_KEY is an organisation Admin API key", e.Status, e.Method, e.Path)
	case e.Status == http.StatusNotFound && strings.Contains(e.Path, "/api/__future__/") && msg == "":
		return fmt.Sprintf("%s %s returned 404 — flagferry needs Flagsmith 2.263 or newer", e.Method, e.Path)
	case msg != "":
		return fmt.Sprintf("%s %s: %d %s", e.Method, e.Path, e.Status, msg)
	default:
		return fmt.Sprintf("%s %s: HTTP %d", e.Method, e.Path, e.Status)
	}
}

// IsNotFound reports whether err is a 404 from Flagsmith.
func IsNotFound(err error) bool {
	var apiErr *APIError
	return errors.As(err, &apiErr) && apiErr.Status == http.StatusNotFound
}

// summarizeErrorBody turns Flagsmith/DRF error payloads into one line.
func summarizeErrorBody(body string) string {
	body = strings.TrimSpace(body)
	if body == "" || strings.HasPrefix(body, "<") {
		return ""
	}
	var v any
	if json.Unmarshal([]byte(body), &v) != nil {
		if len(body) > 200 {
			body = body[:200] + "…"
		}
		return body
	}
	if m, ok := v.(map[string]any); ok {
		if s, ok := m["message"].(string); ok {
			return s
		}
		if s, ok := m["detail"].(string); ok {
			return s
		}
	}
	var parts []string
	flattenErrors("", v, &parts)
	return strings.Join(parts, "; ")
}

func flattenErrors(prefix string, v any, out *[]string) {
	switch t := v.(type) {
	case map[string]any:
		for k, child := range t {
			p := k
			if prefix != "" {
				p = prefix + "." + k
			}
			flattenErrors(p, child, out)
		}
	case []any:
		for _, child := range t {
			flattenErrors(prefix, child, out)
		}
	case string:
		if prefix != "" {
			*out = append(*out, prefix+": "+t)
		} else {
			*out = append(*out, t)
		}
	}
}

// ---------------------------------------------------------------------------
// Transport
// ---------------------------------------------------------------------------

func (c *Client) resolve(path string) string {
	ref, err := url.Parse(path)
	if err != nil {
		return c.base.String() + path
	}
	// Absolute "next" links from pagination may carry the server's idea of its
	// own host (FLAGSMITH_DOMAIN); always go back to the host we were given.
	u := *c.base
	u.Path = ref.Path
	alreadyPrefixed := ref.IsAbs() && c.base.Path != "" && strings.HasPrefix(ref.Path, c.base.Path+"/")
	if !alreadyPrefixed {
		u.Path = c.base.Path + ref.Path
	}
	u.RawQuery = ref.RawQuery
	return u.String()
}

func (c *Client) do(ctx context.Context, method, path string, body, out any) error {
	var payload []byte
	if body != nil {
		var err error
		if payload, err = json.Marshal(body); err != nil {
			return fmt.Errorf("encoding request: %w", err)
		}
	}

	var lastErr error
	for attempt := 0; attempt <= c.maxRetries; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-time.After(time.Duration(attempt*attempt) * 300 * time.Millisecond):
			}
		}

		req, err := http.NewRequestWithContext(ctx, method, c.resolve(path), bytes.NewReader(payload))
		if err != nil {
			return err
		}
		req.Header.Set("Authorization", c.authHeader)
		req.Header.Set("Accept", "application/json")
		req.Header.Set("User-Agent", c.userAgent)
		if body != nil {
			req.Header.Set("Content-Type", "application/json")
		}

		resp, err := c.http.Do(req)
		if err != nil {
			lastErr = fmt.Errorf("%s %s: %w", method, path, err)
			if ctx.Err() != nil {
				return ctx.Err()
			}
			continue // network error: retry
		}
		data, readErr := io.ReadAll(resp.Body)
		resp.Body.Close()
		if readErr != nil {
			lastErr = readErr
			continue
		}

		if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
			lastErr = &APIError{Method: method, Path: path, Status: resp.StatusCode, Body: string(data)}
			// Writes are only retried when the server certainly did not apply them.
			if method != http.MethodGet && resp.StatusCode != http.StatusTooManyRequests && resp.StatusCode != http.StatusServiceUnavailable {
				return lastErr
			}
			continue
		}
		if resp.StatusCode >= 300 {
			return &APIError{Method: method, Path: path, Status: resp.StatusCode, Body: string(data)}
		}
		if out == nil || len(data) == 0 {
			return nil
		}
		if err := json.Unmarshal(data, out); err != nil {
			return fmt.Errorf("%s %s: decoding response: %w", method, path, err)
		}
		return nil
	}
	return lastErr
}

// page is a Django REST Framework paginated response.
type page[T any] struct {
	Next    *string `json:"next"`
	Results []T     `json:"results"`
}

// list fetches every item from an endpoint that returns either a plain JSON
// array or DRF pages, following "next" links.
func list[T any](ctx context.Context, c *Client, path string) ([]T, error) {
	var all []T
	for path != "" {
		var raw json.RawMessage
		if err := c.do(ctx, http.MethodGet, path, nil, &raw); err != nil {
			return nil, err
		}
		trimmed := bytes.TrimSpace(raw)
		if len(trimmed) > 0 && trimmed[0] == '[' {
			var items []T
			if err := json.Unmarshal(trimmed, &items); err != nil {
				return nil, fmt.Errorf("GET %s: %w", path, err)
			}
			return append(all, items...), nil
		}
		var p page[T]
		if err := json.Unmarshal(trimmed, &p); err != nil {
			return nil, fmt.Errorf("GET %s: %w", path, err)
		}
		all = append(all, p.Results...)
		path = ""
		if p.Next != nil && *p.Next != "" {
			path = *p.Next
		}
	}
	return all, nil
}

// ---------------------------------------------------------------------------
// Endpoints
// ---------------------------------------------------------------------------

// ListProjects returns the projects the credential can see.
func (c *Client) ListProjects(ctx context.Context) ([]Project, error) {
	return list[Project](ctx, c, "/api/v1/projects/")
}

// ListEnvironments returns a project's environments.
func (c *Client) ListEnvironments(ctx context.Context, projectID int) ([]Environment, error) {
	return list[Environment](ctx, c, "/api/v1/environments/?project="+strconv.Itoa(projectID))
}

// ListFeatures returns a project's features (archived ones included).
func (c *Client) ListFeatures(ctx context.Context, projectID int) ([]Feature, error) {
	return list[Feature](ctx, c, fmt.Sprintf("/api/v1/projects/%d/features/?page_size=100", projectID))
}

// ListSegments returns a project's segments, including feature-specific ones.
func (c *Client) ListSegments(ctx context.Context, projectID int) ([]Segment, error) {
	return list[Segment](ctx, c, fmt.Sprintf("/api/v1/projects/%d/segments/?include_feature_specific=true&page_size=100", projectID))
}

// ListExperiments returns an environment's experiments. Flagsmith answers 403
// when Experimentation is turned off and 404 when it predates it; both mean
// there are no experiments, so they return an empty list.
func (c *Client) ListExperiments(ctx context.Context, envKey string) ([]Experiment, error) {
	exps, err := list[Experiment](ctx, c, fmt.Sprintf("/api/v1/environments/%s/experiments/?page_size=100", url.PathEscape(envKey)))
	var apiErr *APIError
	if errors.As(err, &apiErr) && (apiErr.Status == http.StatusForbidden || apiErr.Status == http.StatusNotFound) {
		return nil, nil
	}
	return exps, err
}

func flagPath(envKey string, featureID int) string {
	return fmt.Sprintf("/api/__future__/environments/%s/features/%d/", url.PathEscape(envKey), featureID)
}

// GetFlag reads a feature's full state (default + segment overrides) in an environment.
func (c *Client) GetFlag(ctx context.Context, envKey string, featureID int) (*Flag, error) {
	var f Flag
	if err := c.do(ctx, http.MethodGet, flagPath(envKey, featureID), nil, &f); err != nil {
		return nil, err
	}
	return &f, nil
}

// ReplaceFlag replaces a feature's full state in an environment in one
// transaction: segment overrides not listed are removed. Returns the new state.
func (c *Client) ReplaceFlag(ctx context.Context, envKey string, featureID int, flag *Flag) (*Flag, error) {
	body := *flag
	if body.SegmentOverrides == nil {
		body.SegmentOverrides = []SegmentOverride{} // "[]" means "no overrides"; null would be rejected
	}
	var out Flag
	if err := c.do(ctx, http.MethodPut, flagPath(envKey, featureID), body, &out); err != nil {
		return nil, err
	}
	return &out, nil
}
