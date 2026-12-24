package main

import (
	"fmt"
	"strings"

	"github.com/napisani/muxsy/internal/command"
	"github.com/napisani/muxsy/internal/hook"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/mux/rex"
	"github.com/napisani/muxsy/internal/mux/tmux"
	"github.com/napisani/muxsy/internal/mux/wezterm"
	"github.com/napisani/muxsy/internal/mux/zellij"
)

// The multiplexers a host's daemon can watch.
const (
	multiplexerTmux    = "tmux"
	multiplexerRex     = "rex"
	multiplexerZellij  = "zellij"
	multiplexerWezTerm = "wezterm"
)

var multiplexers = []string{multiplexerTmux, multiplexerRex, multiplexerZellij, multiplexerWezTerm}

// multiplexerSetting is init.lua's multiplexer: the one this host's daemon
// watches, "tmux" unless it names another. The daemon reads it when it
// starts, so a change takes a restart.
var multiplexerSetting = hook.NewSetting("multiplexer", func(name string) (string, error) {
	for _, known := range multiplexers {
		if name == known {
			return name, nil
		}
	}
	return "", fmt.Errorf("multiplexer is one of %s, not %q", strings.Join(multiplexers, ", "), name)
})

// configuredMultiplexer is the multiplexer init.lua names, tmux unless it
// names another.
func configuredMultiplexer(settings hook.Settings) string {
	if name, _ := multiplexerSetting.Get(settings); name != "" {
		return name
	}
	return multiplexerTmux
}

// backendFor is the constructor of the multiplexer named: the one place a
// mux implementation is chosen.
//
// CONTRACT: host.Backend, which NewCommandHost takes the constructor as, sets its signature.
func backendFor(name string) (func(command.Runner) mux.Backend, error) {
	switch name {
	case multiplexerTmux:
		return func(runner command.Runner) mux.Backend { return tmux.New(runner) }, nil
	case multiplexerRex:
		path, err := rex.Executable()
		if err != nil {
			return nil, fmt.Errorf("multiplexer is rex, but %w", err)
		}
		return func(runner command.Runner) mux.Backend { return rex.New(runner, path, "") }, nil
	case multiplexerZellij:
		path, err := command.Find("zellij")
		if err != nil {
			return nil, fmt.Errorf("multiplexer is zellij, but zellij is not installed: %w", err)
		}
		return func(runner command.Runner) mux.Backend { return zellij.New(runner, path) }, nil
	case multiplexerWezTerm:
		path, server, err := wezterm.Executables()
		if err != nil {
			return nil, fmt.Errorf("multiplexer is wezterm, but %w", err)
		}
		return func(runner command.Runner) mux.Backend { return wezterm.New(runner, path, server) }, nil
	}
	return nil, fmt.Errorf("muxsy knows no multiplexer %q", name)
}
