package main

import (
	"errors"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/hook"
)

type capabilityConfig struct {
	Automations      capabilityToggle  `lua:"automations,optional"`
	RestoreSnapshots capabilityToggle  `lua:"restore_snapshots,optional"`
	Web              capabilityToggle  `lua:"web,optional"`
	Federation       federationConfig  `lua:"federation,optional"`
	Agents           agentCapabilities `lua:"agents,optional"`
	MCP              mcpCapabilities   `lua:"mcp,optional"`
	VCS              vcsCapabilities   `lua:"vcs,optional"`
}

type federationConfig struct {
	Dial   capabilityToggle `lua:"dial,optional"`
	Accept capabilityToggle `lua:"accept,optional"`
}

type agentCapabilities struct {
	Track  capabilityToggle `lua:"track,optional"`
	Send   capabilityToggle `lua:"send,optional"`
	Answer capabilityToggle `lua:"answer,optional"`
	Launch capabilityToggle `lua:"launch,optional"`
}

type mcpCapabilities struct {
	Tools   api.MCPMode      `lua:"multiplexer_tools,optional,enum=off|read-only|control"`
	Install capabilityToggle `lua:"install_mcp,optional"`
}

type vcsCapabilities struct {
	Worktrees      capabilityToggle `lua:"worktrees,optional"`
	ReviewMetadata capabilityToggle `lua:"review_metadata,optional"`
}

type capabilityToggle struct {
	enabled bool
	written bool
}

func (f *capabilityToggle) FromBool(enabled bool) {
	*f = capabilityToggle{enabled: enabled, written: true}
}

func (f *capabilityToggle) Validate() error {
	if !f.written {
		return errors.New("want true or false")
	}
	return nil
}

func (f capabilityToggle) or(fallback bool) bool {
	if f.written {
		return f.enabled
	}
	return fallback
}

func (c agentCapabilities) Validate() error {
	if !c.Track.or(true) && (c.Send.enabled || c.Answer.enabled || c.Launch.enabled) {
		return errors.New("send, answer, and launch require track = true")
	}
	return nil
}

func (c mcpCapabilities) Validate() error {
	if c.Tools == api.MCPOff && c.Install.enabled {
		return errors.New("install_mcp requires multiplexer_tools to be enabled")
	}
	return nil
}

var capabilitySetting = hook.NewSetting("capabilities", func(config capabilityConfig) (capabilityConfig, error) {
	return config, nil
})

func configuredCapabilities(settings hook.Settings) api.Capabilities {
	c, _ := capabilitySetting.Get(settings)
	track := c.Agents.Track.or(true)
	mcp := c.MCP.Tools
	if mcp == "" {
		mcp = api.MCPControl
	}
	return api.Capabilities{
		Automations: c.Automations.or(true), RestoreSnapshots: c.RestoreSnapshots.or(true),
		Web: c.Web.or(false), FederationDial: c.Federation.Dial.or(true), FederationAccept: c.Federation.Accept.or(false),
		AgentTrack: track, AgentSend: c.Agents.Send.or(track), AgentAnswer: c.Agents.Answer.or(track), AgentLaunch: c.Agents.Launch.or(track),
		MCP: mcp, InstallMCP: c.MCP.Install.or(mcp != api.MCPOff),
		Worktrees: c.VCS.Worktrees.or(true), ReviewMetadata: c.VCS.ReviewMetadata.or(true),
	}
}

// capabilityChecks report each capability; unrestorable, when set, says why
// the multiplexer takes no restore snapshots whatever init.lua asks.
func capabilityChecks(effective, requested api.Capabilities, unrestorable error) []api.Check {
	checks := []api.Check{
		capabilityCheck("automations", effective.Automations, requested.Automations),
		capabilityCheck("restore_snapshots", effective.RestoreSnapshots, requested.RestoreSnapshots),
		capabilityCheck("web", effective.Web, requested.Web),
		capabilityCheck("federation.dial", effective.FederationDial, requested.FederationDial),
		capabilityCheck("federation.accept", effective.FederationAccept, requested.FederationAccept),
		capabilityCheck("agents.track", effective.AgentTrack, requested.AgentTrack),
		capabilityCheck("agents.send", effective.AgentSend, requested.AgentSend),
		capabilityCheck("agents.answer", effective.AgentAnswer, requested.AgentAnswer),
		capabilityCheck("agents.launch", effective.AgentLaunch, requested.AgentLaunch),
		policyCheck("capabilities.mcp.multiplexer_tools", string(effective.MCP), string(requested.MCP)),
		capabilityCheck("mcp.install_mcp", effective.InstallMCP, requested.InstallMCP),
		capabilityCheck("vcs.worktrees", effective.Worktrees, requested.Worktrees),
		capabilityCheck("vcs.review_metadata", effective.ReviewMetadata, requested.ReviewMetadata),
	}
	if unrestorable != nil {
		checks[1] = policyCheck("capabilities.restore_snapshots", unrestorable.Error(), unrestorable.Error())
	}
	return checks
}

func capabilityCheck(name string, effective, requested bool) api.Check {
	return policyCheck("capabilities."+name, capabilityStatus(effective), capabilityStatus(requested))
}

func capabilityStatus(enabled bool) string {
	if enabled {
		return "enabled"
	}
	return "disabled"
}

func policyCheck(subject, effective, requested string) api.Check {
	summary := effective
	if summary == "" {
		summary = "not listening"
	}
	check := api.Check{Area: api.AreaConfig, Subject: subject, Status: api.HealthOK, Summary: summary}
	if effective != requested {
		check.Status = api.HealthWarn
		check.Fix = "restart the daemon to apply the requested setting"
	}
	return check
}
