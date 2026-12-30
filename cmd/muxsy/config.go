package main

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/automations"
	"github.com/napisani/muxsy/internal/automations/program"
	"github.com/napisani/muxsy/internal/category"
	"github.com/napisani/muxsy/internal/config"
	"github.com/napisani/muxsy/internal/daemon"
	"github.com/napisani/muxsy/internal/hook"
	"github.com/napisani/muxsy/internal/host"
	"github.com/napisani/muxsy/internal/layout"
	"github.com/napisani/muxsy/internal/lifecycle"
	"github.com/napisani/muxsy/internal/luatypes"
	"github.com/napisani/muxsy/internal/plugins"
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
	return []hook.Decoder{capabilitySetting, webui.Setting, plugins.Setting, daemon.DevFeedbackSetting, daemon.UIConfigSetting, multiplexerSetting, category.Setting, host.Setting, daemon.PollIntervalSetting, daemon.ListenSetting, spawn.AgentsSetting, spawn.DefaultAgentSetting, restore.Setting, worktrees.ReposSetting, automations.Setting}
}

// configCallbacks are the Callbacks init.lua, and a repo's file, may set.
func configCallbacks() []hook.Callback {
	return []hook.Callback{layout.PrepareLayout}
}

func runConfig(env environment, args []string) int {
	if len(args) == 1 {
		switch args[0] {
		case "types":
			_, _ = fmt.Fprint(env.stdout, configTypes())
			return 0
		case "validate", "path":
			// A broken first edit can prevent the daemon from starting.
			ctx, cancel := context.WithTimeout(context.Background(), time.Second)
			defer cancel()
			if _, err := daemonHello(ctx); errors.Is(err, apiclient.ErrNoDaemon) {
				return offlineConfig(env, args[0])
			}
		}
	}
	return runCLI(env, "config", args)
}

func offlineConfig(env environment, verb string) int {
	file, err := configFile(env.configPath)
	if err == nil && verb == "validate" {
		_, err = config.Load(env.configPath, config.Deps{
			Host: env.self, Logger: env.logger, Events: configEvents(), Settings: configSettings(),
		})
	}
	if err != nil {
		_, _ = fmt.Fprintln(env.stderr, err)
		return 1
	}
	if verb == "path" {
		_, _ = fmt.Fprintln(env.stdout, file.Source)
	} else {
		_, _ = fmt.Fprintln(env.stdout, "Configuration valid")
	}
	return 0
}

func configTypes() string {
	files := []luatypes.File{{Shape: repoconfig.Shape, Callbacks: repoconfig.Callbacks}}
	return luatypes.Write(configEvents(), configSettings(), configCallbacks(), files, program.LuaTypes()...)
}

func pollInterval(settings hook.Settings) time.Duration {
	if interval, ok := daemon.PollIntervalSetting.Get(settings); ok {
		return interval
	}
	return daemon.DefaultPollInterval
}

func configFile(path string) (api.ConfigStatus, error) {
	if path == "" {
		return api.ConfigStatus{}, errors.New("no configuration path; set MUXSY_CONFIG")
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return api.ConfigStatus{}, err
	}
	source, err := filepath.EvalSymlinks(absolute)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return api.ConfigStatus{}, err
	}
	if err != nil {
		if _, linkErr := os.Lstat(absolute); linkErr == nil {
			return api.ConfigStatus{}, fmt.Errorf("resolve configuration source: %w", err)
		}
		source = absolute
	}
	return api.ConfigStatus{Path: absolute, Source: source, Exists: err == nil}, nil
}

func configStatus(path string, self host.Name, live *config.Live, running api.Capabilities) (api.ConfigStatus, error) {
	status, err := configFile(path)
	if err != nil {
		return api.ConfigStatus{}, err
	}
	status.Host = string(self)
	status.Hosts = []string{}
	status.Declared = []string{}
	settings, problem := live.Current()
	status.Problem = problem
	for _, setting := range configSettings() {
		if _, ok := settings.Setting(setting.SettingName()); ok {
			status.Declared = append(status.Declared, setting.SettingName())
		}
	}
	names, _ := category.Setting.Get(settings)
	categories, err := category.New(names)
	if err != nil {
		return api.ConfigStatus{}, err
	}
	status.Categories = categories.Names()
	status.PollInterval = pollInterval(settings).Seconds()
	hosts, _ := host.Setting.Get(settings)
	for _, h := range hosts {
		status.Hosts = append(status.Hosts, string(h.Name))
	}
	status.Multiplexer = configuredMultiplexer(settings)
	status.Capabilities = configuredCapabilities(settings)
	status.Capabilities.FeedbackCollection, _ = daemon.DevFeedbackSetting.Get(settings)
	status.RunningCapabilities = running
	status.RunningCapabilities.FeedbackCollection = status.Capabilities.FeedbackCollection
	status.Listen = capabilityListener(settings, self, status.Capabilities)
	kind, _ := spawn.DefaultAgentSetting.Get(settings)
	status.DefaultAgent = string(kind)
	profiles, _ := spawn.AgentsSetting.Get(settings)
	for _, name := range slices.Sorted(maps.Keys(profiles)) {
		status.Agents = append(status.Agents, string(name))
	}
	jobs, _ := automations.Setting.Get(settings)
	for _, job := range jobs {
		status.Automations = append(status.Automations, string(job.Host)+"/"+job.Name)
	}
	slices.Sort(status.Automations)
	restoreConfig, _ := restore.Setting.Get(settings)
	status.RestorePrograms = slices.Sorted(maps.Keys(restoreConfig))
	clients, _ := daemon.UIConfigSetting.Get(settings)
	status.UIClients = slices.Sorted(maps.Keys(clients))
	repos, _ := worktrees.ReposSetting.Get(settings)
	status.RepoRoots, status.RepoDirs = repos.Roots, repos.Dirs
	web, _ := webui.Setting.Get(settings)
	status.PluginSource, status.WidgetSource = web.PluginSource, web.WidgetSource
	return status, nil
}
