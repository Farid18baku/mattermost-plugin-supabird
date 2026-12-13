package supabird

import (
	"context"
	"encoding/json"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type call struct {
	Method string
	Path   string
	Query  string
	Auth   string
	Body   map[string]any
}

// fake is a stand-in SupaBird: routes map "METHOD /path" to a status and a body.
type fake struct {
	routes map[string]func(call) (int, any, http.Header)
	calls  []call
}

func (f *fake) server(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		raw, _ := io.ReadAll(r.Body)
		c := call{Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery, Auth: r.Header.Get("Authorization")}
		if len(raw) > 0 {
			require.NoError(t, json.Unmarshal(raw, &c.Body))
		}
		f.calls = append(f.calls, c)
		h, ok := f.routes[r.Method+" "+r.URL.Path]
		if !ok {
			w.WriteHeader(404)
			_, _ = w.Write([]byte(`{"error":"not_found","message":"nope"}`))
			return
		}
		status, body, hdr := h(c)
		maps.Copy(w.Header(), hdr)
		w.WriteHeader(status)
		_ = json.NewEncoder(w).Encode(body)
	}))
	t.Cleanup(srv.Close)
	return srv
}

func newEnv(base string, store *UserConfig) Env {
	return Env{
		Load: func() (UserConfig, error) { return *store, nil },
		Save: func(c UserConfig) error { *store = c; return nil },
		NewClient: func(key string) *Client {
			return &Client{HTTP: http.DefaultClient, Base: base, Key: key}
		},
		WorkspaceKey: "sb_live_workspace",
		Sleep:        func(time.Duration) {},
	}
}

func ok(body any) func(call) (int, any, http.Header) {
	return func(call) (int, any, http.Header) { return 200, body, nil }
}

func TestParseSchedule(t *testing.T) {
	text, at, problem := ParseSchedule("Hello world at 2026-12-24T10:00Z")
	require.Empty(t, problem)
	assert.Equal(t, "Hello world", text)
	assert.Equal(t, time.Date(2026, 12, 24, 10, 0, 0, 0, time.UTC), *at)

	_, at, _ = ParseSchedule("Hi at 2026-12-24 10:30")
	assert.Equal(t, time.Date(2026, 12, 24, 10, 30, 0, 0, time.UTC), *at)
	_, at, _ = ParseSchedule("Hi at 2026-12-24")
	assert.Equal(t, time.Date(2026, 12, 24, 9, 0, 0, 0, time.UTC), *at)
	_, at, _ = ParseSchedule("Hi at 2026-12-24T10:00:00+02:00")
	assert.Equal(t, time.Date(2026, 12, 24, 8, 0, 0, 0, time.UTC), *at)
	_, at, _ = ParseSchedule("Hi at 2026-12-22T10:11:00.000Z")
	assert.Equal(t, time.Date(2026, 12, 22, 10, 11, 0, 0, time.UTC), *at)

	text, at, problem = ParseSchedule("Meet me at noon")
	require.Empty(t, problem)
	assert.Equal(t, "Meet me at noon", text)
	assert.Nil(t, at)

	_, _, problem = ParseSchedule("   ")
	assert.NotEmpty(t, problem)
	_, _, problem = ParseSchedule("x at 2026-13-45")
	assert.NotEmpty(t, problem)
}

func TestScheduleNextSlot(t *testing.T) {
	f := &fake{routes: map[string]func(call) (int, any, http.Header){
		"POST /v1/posts": func(call) (int, any, http.Header) {
			return 201, map[string]any{"id": "p1", "scheduled_at": "2026-12-20T09:00:00Z"}, nil
		},
	}}
	srv := f.server(t)
	out := Run(context.Background(), "schedule Hello world", newEnv(srv.URL, &UserConfig{}))
	assert.Contains(t, out, "Scheduled for 2026-12-20 09:00 UTC")
	assert.Contains(t, out, "unschedule p1")
	require.Len(t, f.calls, 1)
	assert.Equal(t, "Bearer sb_live_workspace", f.calls[0].Auth)
	assert.Equal(t, map[string]any{"text": "Hello world", "next_slot": true}, f.calls[0].Body)
}

func TestScheduleAtAndSet(t *testing.T) {
	f := &fake{routes: map[string]func(call) (int, any, http.Header){
		"POST /v1/posts": func(call) (int, any, http.Header) {
			return 201, map[string]any{"id": "p2", "scheduled_at": "2026-12-24T10:00:00Z"}, nil
		},
	}}
	srv := f.server(t)
	env := newEnv(srv.URL, &UserConfig{})
	env.WorkspaceSet = "main"
	Run(context.Background(), "schedule Hi at 2026-12-24T10:00Z", env)
	assert.Equal(t, map[string]any{"text": "Hi", "scheduled_at": "2026-12-24T10:00:00Z", "social_set": "main"}, f.calls[0].Body)
}

func TestUserKeyWinsAndNotConnected(t *testing.T) {
	f := &fake{routes: map[string]func(call) (int, any, http.Header){
		"GET /v1/me": ok(map[string]any{"name": "Mike", "plan": "pro", "social_sets_count": 1}),
	}}
	srv := f.server(t)
	out := Run(context.Background(), "status", newEnv(srv.URL, &UserConfig{Key: "sb_live_mine"}))
	assert.Equal(t, "Bearer sb_live_mine", f.calls[0].Auth)
	assert.Contains(t, out, "Connected as Mike")
	assert.Contains(t, out, "your own key")

	env := newEnv(srv.URL, &UserConfig{})
	env.WorkspaceKey = ""
	assert.Contains(t, Run(context.Background(), "scheduled", env), "not connected")
}

func TestConnect(t *testing.T) {
	f := &fake{routes: map[string]func(call) (int, any, http.Header){
		"GET /v1/me": func(c call) (int, any, http.Header) {
			if c.Auth == "Bearer sb_live_bad" {
				return 401, map[string]any{"error": "invalid_api_key", "message": "bad"}, nil
			}
			return 200, map[string]any{"name": "Mike"}, nil
		},
	}}
	srv := f.server(t)
	store := &UserConfig{}
	env := newEnv(srv.URL, store)
	assert.Contains(t, Run(context.Background(), "connect nope", env), "starts with")
	assert.Contains(t, Run(context.Background(), "connect sb_live_abc", env), "Connected as Mike")
	assert.Equal(t, "sb_live_abc", store.Key)
	*store = UserConfig{}
	assert.Contains(t, Run(context.Background(), "connect sb_live_bad", env), "did not accept")
	assert.Empty(t, store.Key)
	*store = UserConfig{Key: "sb_live_abc"}
	Run(context.Background(), "disconnect", env)
	assert.Empty(t, store.Key)
}

func TestScheduledAndUnschedule(t *testing.T) {
	f := &fake{routes: map[string]func(call) (int, any, http.Header){
		"GET /v1/posts/scheduled": ok(map[string]any{"data": []any{
			map[string]any{"id": "a1", "text": "First post", "scheduled_at": "2026-12-20T09:00:00Z"},
			map[string]any{"id": "b2", "text": "Second", "scheduled_at": "2026-12-21T09:00:00Z"},
		}}),
		"DELETE /v1/posts/a1": ok(map[string]any{"status": "draft"}),
	}}
	srv := f.server(t)
	env := newEnv(srv.URL, &UserConfig{})
	out := Run(context.Background(), "scheduled", env)
	assert.Contains(t, out, "a1")
	assert.Contains(t, out, "b2")
	assert.Equal(t, "limit=10", f.calls[0].Query)
	assert.Contains(t, Run(context.Background(), "unschedule a1", env), "Cancelled `a1`")
	assert.Equal(t, "DELETE", f.calls[1].Method)
	assert.Contains(t, Run(context.Background(), "unschedule", env), "post id")
}

func TestErrors(t *testing.T) {
	f := &fake{routes: map[string]func(call) (int, any, http.Header){
		"POST /v1/posts": func(call) (int, any, http.Header) {
			return 402, map[string]any{"error": "plan_required", "message": "x"}, nil
		},
		"GET /v1/posts/scheduled": func(call) (int, any, http.Header) {
			return 429, map[string]any{"error": "rate_limited", "message": "slow"}, http.Header{"Retry-After": {"17"}}
		},
	}}
	srv := f.server(t)
	env := newEnv(srv.URL, &UserConfig{})
	assert.Contains(t, Run(context.Background(), "schedule Hi", env), "SupaBird Pro or trial needed")
	assert.Contains(t, Run(context.Background(), "scheduled", env), "Try again in 17 seconds")
	env.NewClient = func(string) *Client { return &Client{HTTP: http.DefaultClient, Base: "http://127.0.0.1:1", Key: "k"} }
	assert.Contains(t, Run(context.Background(), "status", env), "Could not reach SupaBird")
}

func TestSocialSetRequired(t *testing.T) {
	f := &fake{routes: map[string]func(call) (int, any, http.Header){
		"POST /v1/posts": func(call) (int, any, http.Header) {
			return 409, map[string]any{
				"error": "social_set_required", "message": "x",
				"social_sets": []any{map[string]any{"id": "s1", "name": "Brand"}, map[string]any{"id": "s2", "name": "Personal"}},
			}, nil
		},
		"GET /v1/social-sets": ok(map[string]any{"data": []any{
			map[string]any{"id": "s1", "name": "Brand", "is_default": true}, map[string]any{"id": "s2", "name": "Personal"},
		}}),
		"GET /v1/posts/scheduled": ok(map[string]any{"data": []any{}}),
	}}
	srv := f.server(t)
	store := &UserConfig{}
	env := newEnv(srv.URL, store)
	assert.Contains(t, Run(context.Background(), "schedule Hi", env), "several social sets (Brand, Personal)")
	assert.Contains(t, Run(context.Background(), "sets", env), "Brand (id `s1`) default")
	assert.Contains(t, Run(context.Background(), "set personal", env), "Social set: Personal")
	assert.Equal(t, "s2", store.SocialSet)
	f.calls = nil
	Run(context.Background(), "scheduled", env)
	assert.Contains(t, f.calls[0].Query, "social_set=s2")
}

func TestIdeasPollAndResume(t *testing.T) {
	polls := 0
	ready := false
	f := &fake{routes: map[string]func(call) (int, any, http.Header){
		"POST /v1/ideas": func(c call) (int, any, http.Header) {
			assert.Equal(t, "myStyle", c.Body["writing_style"])
			assert.Contains(t, c.Body["instructions"], "Ideas about: ")
			return 202, map[string]any{"job_id": "j1"}, nil
		},
		"GET /v1/jobs/j1": func(call) (int, any, http.Header) {
			polls++
			if polls < 2 && !ready {
				return 200, map[string]any{"status": "running"}, nil
			}
			return 200, map[string]any{"status": "completed", "posts": []any{
				map[string]any{"id": "i1", "content": "Idea one"}, map[string]any{"id": "i2", "content": "Idea two"},
			}}, nil
		},
	}}
	srv := f.server(t)
	out := Run(context.Background(), "ideas remote work", newEnv(srv.URL, &UserConfig{}))
	assert.Contains(t, out, "1. Idea one")
	assert.Contains(t, out, "2. Idea two")

	// never ready within the polls, then fetched by a later call
	polls, ready = -100, false
	store := &UserConfig{}
	env := newEnv(srv.URL, store)
	assert.Contains(t, Run(context.Background(), "ideas x", env), "still working")
	assert.Equal(t, "j1", store.JobID)
	ready = true
	assert.Contains(t, Run(context.Background(), "ideas", env), "Idea one")
	assert.Empty(t, store.JobID)
}

func TestHelpAndUnknown(t *testing.T) {
	env := newEnv("http://x", &UserConfig{})
	assert.Contains(t, Run(context.Background(), "", env), "/supabird schedule")
	assert.True(t, strings.HasPrefix(Run(context.Background(), "nope", env), "Unknown command"))
}

func TestEncryptRoundTrip(t *testing.T) {
	sealed, err := Encrypt("secret-1", []byte(`{"key":"sb_live_x"}`))
	require.NoError(t, err)
	assert.NotContains(t, string(sealed), "sb_live_x")
	plain, err := Decrypt("secret-1", sealed)
	require.NoError(t, err)
	assert.JSONEq(t, `{"key":"sb_live_x"}`, string(plain))
	_, err = Decrypt("other", sealed)
	assert.Error(t, err)
	_, err = Encrypt("", []byte("x"))
	assert.Error(t, err)
}
