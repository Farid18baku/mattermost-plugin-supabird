package main

import (
	"context"
	"encoding/json"
	"strings"
	"sync"
	"time"

	"github.com/mattermost/mattermost/server/public/model"
	"github.com/mattermost/mattermost/server/public/plugin"
	"github.com/mattermost/mattermost/server/public/pluginapi"
	"github.com/pkg/errors"

	"github.com/Farid18baku/mattermost-plugin-supabird/server/supabird"
)

const trigger = "supabird"

// Plugin implements the interface expected by the Mattermost server to communicate between the server and plugin processes.
type Plugin struct {
	plugin.MattermostPlugin

	client *pluginapi.Client

	// configurationLock synchronizes access to the configuration.
	configurationLock sync.RWMutex

	// configuration is the active plugin configuration.
	configuration *configuration
}

// OnActivate registers the /supabird slash command.
func (p *Plugin) OnActivate() error {
	p.client = pluginapi.NewClient(p.API, p.Driver)

	ac := model.NewAutocompleteData(trigger, "[command]", "Schedule social media posts and get ideas with SupaBird")
	ac.AddCommand(model.NewAutocompleteData("schedule", "<text> [at <ISO date/time>]", "Schedule a post in your next free slot, or at a time"))
	ac.AddCommand(model.NewAutocompleteData("scheduled", "", "List your upcoming scheduled posts with their ids"))
	ac.AddCommand(model.NewAutocompleteData("unschedule", "<id>", "Cancel a scheduled post"))
	ac.AddCommand(model.NewAutocompleteData("ideas", "<topic>", "Ask SupaBird for post ideas"))
	ac.AddCommand(model.NewAutocompleteData("connect", "<sb_live_key>", "Save your own SupaBird API key"))
	ac.AddCommand(model.NewAutocompleteData("disconnect", "", "Remove your saved key"))
	ac.AddCommand(model.NewAutocompleteData("status", "", "Test the connection"))
	ac.AddCommand(model.NewAutocompleteData("sets", "", "List your social sets"))
	ac.AddCommand(model.NewAutocompleteData("set", "<name or id>", "Choose the social set to post to"))
	ac.AddCommand(model.NewAutocompleteData("help", "", "Show help"))

	if err := p.client.SlashCommand.Register(&model.Command{
		Trigger:          trigger,
		AutoComplete:     true,
		AutoCompleteDesc: "Schedule social media posts and get ideas with SupaBird",
		AutoCompleteHint: "[schedule|scheduled|unschedule|ideas|help]",
		AutocompleteData: ac,
	}); err != nil {
		return errors.Wrap(err, "failed to register /supabird")
	}
	return nil
}

func userKey(userID string) string { return "u_" + userID }

const secretKVKey = "enc_secret"

// secret returns the key that encrypts saved personal keys: the EncryptionKey setting when the System Console has
// generated one, otherwise a random key the plugin makes once and keeps in its key-value store.
func (p *Plugin) secret() (string, error) {
	if k := p.getConfiguration().EncryptionKey; k != "" {
		return k, nil
	}
	var stored string
	if err := p.client.KV.Get(secretKVKey, &stored); err != nil {
		return "", err
	}
	if stored != "" {
		return stored, nil
	}
	fresh := model.NewId() + model.NewId()
	// only the first writer wins, so every node ends up with the same key
	if ok, err := p.client.KV.Set(secretKVKey, fresh, pluginapi.SetAtomic(nil)); err != nil {
		return "", err
	} else if ok {
		return fresh, nil
	}
	if err := p.client.KV.Get(secretKVKey, &stored); err != nil {
		return "", err
	}
	return stored, nil
}

func (p *Plugin) loadUser(userID string) (supabird.UserConfig, error) {
	var cfg supabird.UserConfig
	var raw []byte
	if err := p.client.KV.Get(userKey(userID), &raw); err != nil {
		return cfg, err
	}
	if len(raw) == 0 {
		return cfg, nil
	}
	secret, err := p.secret()
	if err != nil {
		return cfg, err
	}
	plain, err := supabird.Decrypt(secret, raw)
	if err != nil {
		// the encryption key was regenerated: the saved settings are unreadable, start again
		return supabird.UserConfig{}, nil
	}
	err = json.Unmarshal(plain, &cfg)
	return cfg, err
}

func (p *Plugin) saveUser(userID string, cfg supabird.UserConfig) error {
	plain, err := json.Marshal(cfg)
	if err != nil {
		return err
	}
	secret, err := p.secret()
	if err != nil {
		return err
	}
	sealed, err := supabird.Encrypt(secret, plain)
	if err != nil {
		return err
	}
	_, err = p.client.KV.Set(userKey(userID), sealed)
	return err
}

// ExecuteCommand runs /supabird. Every answer is ephemeral: only the caller sees it.
func (p *Plugin) ExecuteCommand(_ *plugin.Context, args *model.CommandArgs) (*model.CommandResponse, *model.AppError) {
	line := strings.TrimSpace(strings.TrimPrefix(strings.TrimSpace(args.Command), "/"+trigger))
	cfg := p.getConfiguration()
	env := supabird.Env{
		Load:         func() (supabird.UserConfig, error) { return p.loadUser(args.UserId) },
		Save:         func(c supabird.UserConfig) error { return p.saveUser(args.UserId, c) },
		NewClient:    supabird.NewClient,
		WorkspaceKey: strings.TrimSpace(cfg.WorkspaceAPIKey),
		WorkspaceSet: strings.TrimSpace(cfg.WorkspaceSocialSet),
		Sleep:        time.Sleep,
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Second)
	defer cancel()
	text := supabird.Run(ctx, line, env)
	return &model.CommandResponse{ResponseType: model.CommandResponseTypeEphemeral, Text: text}, nil
}
