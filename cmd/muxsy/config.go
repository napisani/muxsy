package main

import (
	"fmt"
	"slices"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/automations"
	"github.com/napisani/muxsy/internal/automations/program"
	"github.com/napisani/muxsy/internal/category"
	"github.com/napisani/muxsy/internal/daemon"
	"github.com/napisani/muxsy/internal/hook"
	"github.com/napisani/muxsy/internal/host"
	"github.com/napisani/muxsy/internal/layout"
	"github.com/napisani/muxsy/internal/lifecycle"
	"github.com/napisani/muxsy/internal/luatypes"
	"github.com/napisani/muxsy/internal/repoconfig"
	"github.com/napisani/muxsy/internal/restore"
	"github.com/napisani/muxsy/internal/snapshot"
	"github.com/napisani/muxsy/internal/spawn"
	"github.com/napisani/muxsy/internal/webui"
	"github.com/napisani/muxsy/internal/worktrees"
)

// configEvents are the Events init.lua's hooks may attach to.
func configEvents() []hook.Spec {
	return slices.Concat(lifecycle.Events, spawn.Events, worktrees.Events, agents.Events, []hook.Spec{snapshot.Listing.Spec})
}

// configSettings are the Settings init.lua may assign.
func configSettings() []hook.Decoder {
	return []hook.Decoder{capabilitySetting, webui.Setting, daemon.DevFeedbackSetting, daemon.UIConfigSetting, multiplexerSetting, category.Setting, host.Setting, daemon.PollIntervalSetting, daemon.ListenSetting, spawn.AgentsSetting, spawn.DefaultAgentSetting, restore.Setting, worktrees.ReposSetting, automations.Setting}
}

// configCallbacks are the Callbacks init.lua, and a repo's file, may set.
func configCallbacks() []hook.Callback {
	return []hook.Callback{layout.PrepareLayout}
}

// runConfig prints what helps write init.lua: `muxsy config types` is a
// LuaLS definition file of its events, hooks, settings and callbacks, and of
// a repo's .muxsy.lua.
func runConfig(env environment, args []string) int {
	if len(args) != 1 || args[0] != "types" {
		usage(env.stderr)
		return 2
	}
	files := []luatypes.File{{Shape: repoconfig.Shape, Callbacks: repoconfig.Callbacks}}
	_, _ = fmt.Fprint(env.stdout, luatypes.Write(configEvents(), configSettings(), configCallbacks(), files, program.LuaTypes()...))
	return 0
}
