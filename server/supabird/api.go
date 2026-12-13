// Package supabird talks to the SupaBird REST API (https://api.supabird.io/v1) and runs the /supabird subcommands.
package supabird

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

// APIBase is the SupaBird API.
const APIBase = "https://api.supabird.io"

// KeyPrefix starts every SupaBird API key.
const KeyPrefix = "sb_live_"

// APIError is an error answer from SupaBird.
type APIError struct {
	Status     int
	Code       string
	Message    string
	RetryAfter int
	Body       map[string]any
}

func (e *APIError) Error() string { return fmt.Sprintf("%d %s: %s", e.Status, e.Code, e.Message) }

// Friendly turns an API error into a sentence for the user.
func (e *APIError) Friendly() string {
	switch e.Code {
	case "plan_required":
		return "SupaBird Pro or trial needed. Start a free trial at https://supabird.io, then try again."
	case "credits_exhausted":
		return "Your SupaBird credits have run out. Top up in SupaBird (Profile, then Account) and try again."
	case "missing_credentials", "invalid_api_key", "invalid_token":
		return "SupaBird did not accept the API key. Make a new one in SupaBird (Profile, then API & apps) and run `/supabird connect <key>`."
	case "no_free_slot":
		return "There is no free posting slot in the next 8 days. Pick a time with `at 2026-12-24T10:00Z`, or add slots in SupaBird."
	}
	if e.Status == http.StatusTooManyRequests || e.Code == "rate_limited" {
		wait := e.RetryAfter
		if wait <= 0 {
			wait = 60
		}
		return fmt.Sprintf("SupaBird is limiting requests. Try again in %d seconds.", wait)
	}
	if e.Message != "" {
		return e.Message
	}
	return fmt.Sprintf("SupaBird answered %d.", e.Status)
}

// HTTPDoer is the part of *http.Client the client uses (replaceable in tests).
type HTTPDoer interface {
	Do(req *http.Request) (*http.Response, error)
}

// Client calls the SupaBird API with one key.
type Client struct {
	HTTP HTTPDoer
	Base string
	Key  string
}

// NewClient returns a client with a 25 second timeout.
func NewClient(key string) *Client {
	return &Client{HTTP: &http.Client{Timeout: 25 * time.Second}, Base: APIBase, Key: key}
}

func (c *Client) call(ctx context.Context, method, path string, query url.Values, body any) (int, map[string]any, error) {
	u := c.Base + path
	if len(query) > 0 {
		u += "?" + query.Encode()
	}
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return 0, nil, err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, u, rd)
	if err != nil {
		return 0, nil, err
	}
	req.Header.Set("Authorization", "Bearer "+c.Key)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	res, err := c.HTTP.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer func() { _ = res.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	if err != nil {
		return 0, nil, err
	}
	var data map[string]any
	if json.Unmarshal(raw, &data) != nil {
		// a JSON array (e.g. social sets) is wrapped so callers read it from "data"
		var arr []any
		if json.Unmarshal(raw, &arr) == nil {
			data = map[string]any{"data": arr}
		}
	}
	if res.StatusCode >= 200 && res.StatusCode < 300 {
		return res.StatusCode, data, nil
	}
	ae := &APIError{Status: res.StatusCode, Code: "http_" + strconv.Itoa(res.StatusCode), Body: data}
	if s, ok := data["error"].(string); ok {
		ae.Code = s
	}
	if s, ok := data["message"].(string); ok {
		ae.Message = s
	}
	if ra := res.Header.Get("Retry-After"); ra != "" {
		ae.RetryAfter, _ = strconv.Atoi(strings.TrimSpace(ra))
	}
	return res.StatusCode, data, ae
}

// Me is GET /v1/me, the connection test.
func (c *Client) Me(ctx context.Context) (map[string]any, error) {
	_, d, err := c.call(ctx, http.MethodGet, "/v1/me", nil, nil)
	return d, err
}

// SocialSets is GET /v1/social-sets.
func (c *Client) SocialSets(ctx context.Context) ([]map[string]any, error) {
	_, d, err := c.call(ctx, http.MethodGet, "/v1/social-sets", nil, nil)
	if err != nil {
		return nil, err
	}
	return objects(d["data"]), nil
}

// Schedule is POST /v1/posts with next_slot or scheduled_at. It returns the status code and the body.
func (c *Client) Schedule(ctx context.Context, text, socialSet string, at *time.Time) (int, map[string]any, error) {
	body := map[string]any{"text": text}
	if at != nil {
		body["scheduled_at"] = at.UTC().Format(time.RFC3339)
	} else {
		body["next_slot"] = true
	}
	if socialSet != "" {
		body["social_set"] = socialSet
	}
	return c.call(ctx, http.MethodPost, "/v1/posts", nil, body)
}

// ListScheduled is GET /v1/posts/scheduled.
func (c *Client) ListScheduled(ctx context.Context, socialSet string, limit int) ([]map[string]any, error) {
	q := url.Values{"limit": {strconv.Itoa(limit)}}
	if socialSet != "" {
		q.Set("social_set", socialSet)
	}
	_, d, err := c.call(ctx, http.MethodGet, "/v1/posts/scheduled", q, nil)
	if err != nil {
		return nil, err
	}
	return objects(d["data"]), nil
}

// Unschedule is DELETE /v1/posts/{id}.
func (c *Client) Unschedule(ctx context.Context, id string) error {
	_, _, err := c.call(ctx, http.MethodDelete, "/v1/posts/"+url.PathEscape(id), nil, nil)
	return err
}

// StartIdeas is POST /v1/ideas (always 202) and returns the job id.
func (c *Client) StartIdeas(ctx context.Context, topic, socialSet string, count int) (string, error) {
	body := map[string]any{
		"writing_style":   "myStyle",
		"idea_source":     "user",
		"number_of_posts": count,
		"instructions":    "Ideas about: " + topic,
	}
	if socialSet != "" {
		body["social_set"] = socialSet
	}
	_, d, err := c.call(ctx, http.MethodPost, "/v1/ideas", nil, body)
	if err != nil {
		return "", err
	}
	id, _ := d["job_id"].(string)
	if id == "" {
		return "", fmt.Errorf("SupaBird did not return a job id")
	}
	return id, nil
}

// Job is GET /v1/jobs/{id}.
func (c *Client) Job(ctx context.Context, id string) (map[string]any, error) {
	_, d, err := c.call(ctx, http.MethodGet, "/v1/jobs/"+url.PathEscape(id), nil, nil)
	return d, err
}

func objects(v any) []map[string]any {
	arr, _ := v.([]any)
	out := make([]map[string]any, 0, len(arr))
	for _, x := range arr {
		if m, ok := x.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}
