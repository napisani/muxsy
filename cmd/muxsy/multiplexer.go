package main

import (
	"fmt"

	"github.com/napisani/muxsy/internal/command"
	"github.com/napisani/muxsy/internal/hook"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/mux/rex"
	"github.com/napisani/muxsy/internal/mux/tmux"
)

// The multiplexers a host's daemon can watch.
const (
	multiplexerTmux = "tmux"
	multiplexerRex  = "rex"
)

// multiplexerSetting is init.lua's multiplexer: the one this host's daemon
// watches, "tmux" unless it names "rex". The daemon reads it when it
// starts, so a change takes a restart.
var multiplexerSetting = hook.NewSetting("multiplexer", func(name string) (string, error) {
	switch name {
	case multiplexerTmux, multiplexerRex:
		return name, nil
	}
	return "", fmt.Errorf("multiplexer is %q or %q, not %q", multiplexerTmux, multiplexerRex, name)
})

// backendFor is the constructor of the multiplexer named, tmux when it is
// empty: the one place a mux implementation is chosen.
//
// CONTRACT: host.Backend, which NewCommandHost takes the constructor as, sets its signature.
func backendFor(name string) (func(command.Runner) mux.Backend, error) {
	switch name {
	case "", multiplexerTmux:
		return func(runner command.Runner) mux.Backend { return tmux.New(runner) }, nil
	case multiplexerRex:
		path, err := rex.Executable()
		if err != nil {
			return nil, fmt.Errorf("multiplexer is rex, but %w", err)
		}
		return func(runner command.Runner) mux.Backend { return rex.New(runner, path, "") }, nil
	}
	return nil, fmt.Errorf("muxsy knows no multiplexer %q", name)
}
