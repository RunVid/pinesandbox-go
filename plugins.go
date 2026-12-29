package pinesandbox

import (
	"context"
	"encoding/json"

	"go.pinesandbox.io/computer/internal/coordinator"
)

// PluginConnection approves an exact endpoint and optional Computer-wide bearer.
type PluginConnection = coordinator.PluginConnection

// PluginConnections maps server names to the accounts available to every session.
type PluginConnections = coordinator.PluginConnections

// InstallPluginOptions controls member activation, replacement and connections.
// Nil connections retain matching approvals. An empty map disconnects all.
type InstallPluginOptions = coordinator.InstallPluginOptions

// Plugins manages installed bundles of skills and remote tool declarations.
type Plugins struct{ c *Computer }

// Plugins returns this Computer's plugin manager.
func (c *Computer) Plugins() *Plugins { return &Plugins{c: c} }

// List returns installed plugins, including those with only tools.
func (s *Plugins) List(ctx context.Context) (json.RawMessage, error) {
	coord, ct, err := s.c.bound()
	if err != nil {
		return nil, err
	}
	return coord.ListPlugins(ctx, ct)
}

// Install installs a plugin from a ZIP, session folder or public
// repository. Leave source.Skill empty. Pass ExpectedDigest to replace a plugin.
// Existing members keep their enabled state.
func (s *Plugins) Install(ctx context.Context, source SkillSource, opts InstallPluginOptions) (json.RawMessage, error) {
	coord, ct, err := s.c.bound()
	if err != nil {
		return nil, err
	}
	return coord.InstallPlugin(ctx, ct, source, opts)
}

// Configure replaces this plugin's connections across the Computer.
func (s *Plugins) Configure(ctx context.Context, name string, connections PluginConnections) (json.RawMessage, error) {
	coord, ct, err := s.c.bound()
	if err != nil {
		return nil, err
	}
	return coord.ConfigurePlugin(ctx, ct, name, connections)
}

// Remove removes the matching plugin and all its members.
func (s *Plugins) Remove(ctx context.Context, name, expectedDigest string) (json.RawMessage, error) {
	coord, ct, err := s.c.bound()
	if err != nil {
		return nil, err
	}
	return coord.RemovePlugin(ctx, ct, name, expectedDigest)
}
