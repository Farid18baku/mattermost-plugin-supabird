package main

import (
	"reflect"

	"github.com/pkg/errors"
)

// configuration holds the plugin's System Console settings.
type configuration struct {
	// WorkspaceAPIKey is the optional shared SupaBird key (v1: one key for the whole workspace).
	WorkspaceAPIKey string
	// WorkspaceSocialSet is the optional social set to use when the account has several.
	WorkspaceSocialSet string
	// EncryptionKey encrypts the personal keys saved with /supabird connect. It is a "generated" setting.
	EncryptionKey string
}

// Clone shallow copies the configuration.
func (c *configuration) Clone() *configuration {
	clone := *c
	return &clone
}

func (p *Plugin) getConfiguration() *configuration {
	p.configurationLock.RLock()
	defer p.configurationLock.RUnlock()

	if p.configuration == nil {
		return &configuration{}
	}
	return p.configuration
}

func (p *Plugin) setConfiguration(configuration *configuration) {
	p.configurationLock.Lock()
	defer p.configurationLock.Unlock()

	if configuration != nil && p.configuration == configuration {
		if reflect.ValueOf(*configuration).NumField() == 0 {
			return
		}
		panic("setConfiguration called with the existing configuration")
	}
	p.configuration = configuration
}

// OnConfigurationChange is invoked when configuration changes may have been made.
func (p *Plugin) OnConfigurationChange() error {
	configuration := new(configuration)
	if err := p.API.LoadPluginConfiguration(configuration); err != nil {
		return errors.Wrap(err, "failed to load plugin configuration")
	}
	p.setConfiguration(configuration)
	return nil
}
