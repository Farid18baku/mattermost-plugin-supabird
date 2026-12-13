package supabird

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
)

// UserConfig is what is saved for one Mattermost user.
type UserConfig struct {
	Key       string `json:"key,omitempty"`
	SocialSet string `json:"social_set,omitempty"`
	JobID     string `json:"job_id,omitempty"`
	JobTopic  string `json:"job_topic,omitempty"`
}

// Env is everything a command needs from the outside, so it can be tested without a Mattermost server.
type Env struct {
	Load func() (UserConfig, error)
	Save func(UserConfig) error
	// NewClient builds a client for a key.
	NewClient func(key string) *Client
	// WorkspaceKey and WorkspaceSet come from the System Console settings (v1 shared key).
	WorkspaceKey string
	WorkspaceSet string
	Sleep        func(time.Duration)
}

// Help is the text of /supabird help.
const Help = "**SupaBird** (https://supabird.io)\n" +
	"`/supabird schedule <text>` schedules a post in your next free slot\n" +
	"`/supabird schedule <text> at 2026-12-24T10:00Z` schedules it at that time (no offset means UTC)\n" +
	"`/supabird scheduled` lists your next scheduled posts with their ids\n" +
	"`/supabird unschedule <id>` cancels a scheduled post (it moves to Drafts in SupaBird)\n" +
	"`/supabird ideas <topic>` asks SupaBird for post ideas (run `/supabird ideas` again to fetch them if they are not ready yet)\n" +
	"`/supabird connect <sb_live_key>` saves your own SupaBird API key (Profile, then API & apps, in SupaBird); `/supabird disconnect` removes it\n" +
	"`/supabird status` tests the connection; `/supabird sets` lists your social sets; `/supabird set <name or id>` picks one\n" +
	"Only you see the answers. Nothing is posted right now: posts are always scheduled."

// Run executes the text after "/supabird" and returns the reply for the user.
func Run(ctx context.Context, argLine string, env Env) string {
	argLine = strings.TrimSpace(argLine)
	sub, rest := argLine, ""
	if i := strings.IndexAny(argLine, " \t\r\n"); i >= 0 {
		sub, rest = argLine[:i], strings.TrimSpace(argLine[i+1:])
	}
	sub = strings.ToLower(sub)
	if sub == "" || sub == "help" {
		return Help
	}
	cfg, err := env.Load()
	if err != nil {
		return "SupaBird: could not read your saved settings. Try again."
	}

	switch sub {
	case "connect":
		if !strings.HasPrefix(rest, KeyPrefix) || strings.ContainsAny(rest, " \t\r\n") {
			return "A SupaBird key starts with `" + KeyPrefix + "`. Make one in SupaBird: Profile, then API & apps."
		}
		me, err := env.NewClient(rest).Me(ctx)
		if err != nil {
			return errText(err)
		}
		cfg.Key = rest
		if err := env.Save(cfg); err != nil {
			return "SupaBird: could not save your key. Try again."
		}
		return "Connected as " + who(me) + ". Your key is saved for you only."
	case "disconnect":
		cfg.Key = ""
		if err := env.Save(cfg); err != nil {
			return "SupaBird: could not remove your key. Try again."
		}
		if env.WorkspaceKey != "" {
			return "Your own key is removed. The workspace key will be used."
		}
		return "Your key is removed."
	}

	key := cfg.Key
	if key == "" {
		key = env.WorkspaceKey
	}
	if key == "" {
		return "SupaBird is not connected. Run `/supabird connect <key>` with a key from SupaBird (Profile, then API & apps), or ask your admin to set the workspace key in the plugin settings."
	}
	c := env.NewClient(key)
	set := cfg.SocialSet
	if set == "" {
		set = env.WorkspaceSet
	}

	switch sub {
	case "status":
		me, err := c.Me(ctx)
		if err != nil {
			return errText(err)
		}
		plan, _ := me["plan"].(string)
		if plan == "" {
			plan = "unknown"
		}
		own := "the workspace key"
		if cfg.Key != "" {
			own = "your own key"
		}
		return fmt.Sprintf("Connected as %s (plan: %s, social sets: %v). Using %s.", who(me), plan, orQ(me["social_sets_count"]), own)
	case "sets":
		sets, err := c.SocialSets(ctx)
		if err != nil {
			return errText(err)
		}
		if len(sets) == 0 {
			return "No social sets found."
		}
		var b strings.Builder
		for _, s := range sets {
			fmt.Fprintf(&b, "- %s (id `%v`)", setName(s), s["id"])
			if d, _ := s["is_default"].(bool); d {
				b.WriteString(" default")
			}
			b.WriteString("\n")
		}
		return b.String() + "Pick one with `/supabird set <name or id>`."
	case "set":
		if rest == "" {
			cur := cfg.SocialSet
			if cur == "" {
				cur = env.WorkspaceSet
			}
			if cur == "" {
				cur = "none chosen"
			}
			return "Current social set: " + cur + ". Use `/supabird sets` to see them."
		}
		sets, err := c.SocialSets(ctx)
		if err != nil {
			return errText(err)
		}
		for _, s := range sets {
			for _, v := range []any{s["id"], s["name"], s["x_username"]} {
				if str, ok := v.(string); ok && str != "" && strings.EqualFold(str, rest) {
					cfg.SocialSet = fmt.Sprint(s["id"])
					if err := env.Save(cfg); err != nil {
						return "SupaBird: could not save your choice. Try again."
					}
					return "Social set: " + setName(s) + "."
				}
			}
		}
		names := []string{}
		for _, s := range sets {
			names = append(names, setName(s))
		}
		return fmt.Sprintf("No social set %q. Your sets: %s.", rest, strings.Join(names, ", "))
	case "schedule":
		text, at, problem := ParseSchedule(rest)
		if problem != "" {
			return problem
		}
		status, d, err := c.Schedule(ctx, text, set, at)
		if err != nil {
			return setAware(err)
		}
		if status == 202 {
			return fmt.Sprintf("SupaBird is still working on it (job %v). Check `/supabird scheduled` in a minute.", d["job_id"])
		}
		when, _ := d["scheduled_at"].(string)
		return fmt.Sprintf("Scheduled for %s: %q (id `%v`). Cancel with `/supabird unschedule %v`.", FormatWhen(when), Shorten(text, 80), d["id"], d["id"])
	case "scheduled":
		items, err := c.ListScheduled(ctx, set, 10)
		if err != nil {
			return setAware(err)
		}
		if len(items) == 0 {
			return "Nothing is scheduled."
		}
		var b strings.Builder
		b.WriteString("Upcoming posts:\n")
		for _, p := range items {
			when, _ := p["scheduled_at"].(string)
			text, _ := p["text"].(string)
			fmt.Fprintf(&b, "- %s: %s (id `%v`)\n", FormatWhen(when), Shorten(text, 80), p["id"])
		}
		return strings.TrimRight(b.String(), "\n")
	case "unschedule":
		if rest == "" {
			return "Give the post id: `/supabird unschedule <id>` (ids are in `/supabird scheduled`)."
		}
		if err := c.Unschedule(ctx, rest); err != nil {
			return setAware(err)
		}
		return "Cancelled `" + rest + "`. It is in your Drafts in SupaBird."
	case "ideas":
		return ideas(ctx, rest, c, set, cfg, env)
	}
	return "Unknown command \"" + sub + "\".\n" + Help
}

func ideas(ctx context.Context, topic string, c *Client, set string, cfg UserConfig, env Env) string {
	jobID, label := cfg.JobID, cfg.JobTopic
	if topic != "" {
		id, err := c.StartIdeas(ctx, topic, set, 5)
		if err != nil {
			return setAware(err)
		}
		jobID, label = id, topic
		cfg.JobID, cfg.JobTopic = id, topic
		_ = env.Save(cfg)
	} else if jobID == "" {
		return "Give a topic: `/supabird ideas <topic>`."
	}
	for range 4 {
		if env.Sleep != nil {
			env.Sleep(2 * time.Second)
		}
		j, err := c.Job(ctx, jobID)
		if err != nil {
			return setAware(err)
		}
		switch j["status"] {
		case "completed":
			cfg.JobID, cfg.JobTopic = "", ""
			_ = env.Save(cfg)
			posts, _ := j["posts"].([]any)
			if len(posts) == 0 {
				return "SupaBird finished but returned no ideas."
			}
			var b strings.Builder
			fmt.Fprintf(&b, "Ideas about %q:\n", label)
			for n, x := range posts {
				p, _ := x.(map[string]any)
				text, _ := p["content"].(string)
				fmt.Fprintf(&b, "%d. %s\n", n+1, Shorten(text, 280))
			}
			return b.String() + "They are also saved in SupaBird under Plan, then Ideas."
		case "failed":
			cfg.JobID, cfg.JobTopic = "", ""
			_ = env.Save(cfg)
			msg, _ := j["error"].(string)
			if msg == "" {
				msg = "the job failed"
			}
			return "SupaBird could not make ideas: " + msg + "."
		}
	}
	return fmt.Sprintf("SupaBird is still working on ideas about %q. Run `/supabird ideas` again in a minute to get them.", label)
}

func who(me map[string]any) string {
	if n, _ := me["name"].(string); n != "" {
		return n
	}
	if x, _ := me["x_username"].(string); x != "" {
		return "@" + x
	}
	return "your SupaBird account"
}

func setName(s map[string]any) string {
	if n, _ := s["name"].(string); n != "" {
		return n
	}
	if x, _ := s["x_username"].(string); x != "" {
		return x
	}
	return fmt.Sprint(s["id"])
}

func orQ(v any) any {
	if v == nil {
		return "?"
	}
	return v
}

func errText(err error) string {
	var ae *APIError
	if errors.As(err, &ae) {
		return ae.Friendly()
	}
	return "Could not reach SupaBird. Try again in a moment."
}

// setAware adds the social-set hint for social_set_required, otherwise errText.
func setAware(err error) string {
	var ae *APIError
	if errors.As(err, &ae) && ae.Code == "social_set_required" {
		names := []string{}
		if arr, ok := ae.Body["social_sets"].([]any); ok {
			for _, x := range arr {
				switch v := x.(type) {
				case string:
					names = append(names, v)
				case map[string]any:
					names = append(names, setName(v))
				}
			}
		}
		list := ""
		if len(names) > 0 {
			list = " (" + strings.Join(names, ", ") + ")"
		}
		return "You have several social sets" + list + ". Pick one with `/supabird set <name or id>`; `/supabird sets` lists them. Admins can also set it in the plugin settings."
	}
	return errText(err)
}
