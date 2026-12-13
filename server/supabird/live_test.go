package supabird

import (
	"context"
	"os"
	"regexp"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestLive runs the real command handler against api.supabird.io. It needs SUPABIRD_TEST_API_KEY and
// schedules one post 9 days out, then unschedules it. It never posts now.
func TestLive(t *testing.T) {
	key := os.Getenv("SUPABIRD_TEST_API_KEY")
	if key == "" {
		t.Skip("SUPABIRD_TEST_API_KEY not set")
	}
	store := &UserConfig{}
	env := Env{
		Load:         func() (UserConfig, error) { return *store, nil },
		Save:         func(c UserConfig) error { *store = c; return nil },
		NewClient:    NewClient,
		WorkspaceKey: key,
		Sleep:        time.Sleep,
	}
	ctx := context.Background()
	assert.Contains(t, Run(ctx, "status", env), "Connected as")
	assert.Contains(t, Run(ctx, "sets", env), "id `")

	when := time.Now().UTC().Add(9 * 24 * time.Hour).Truncate(24 * time.Hour).Add(10*time.Hour + 13*time.Minute)
	out := Run(ctx, "schedule SupaBird Mattermost live check, do not publish. at "+when.Format(time.RFC3339), env)
	m := regexp.MustCompile("id `([^`]+)`").FindStringSubmatch(out)
	require.NotNil(t, m, out)
	id := m[1]
	defer func() { _ = NewClient(key).Unschedule(ctx, id) }()
	require.Contains(t, out, when.Format("2006-01-02 15:04"), out)
	assert.Contains(t, Run(ctx, "scheduled", env), id)
	assert.Contains(t, Run(ctx, "unschedule "+id, env), "Cancelled")
	assert.NotContains(t, Run(ctx, "scheduled", env), id)
	assert.Contains(t, Run(ctx, "unschedule "+id, env), "not scheduled")
}
