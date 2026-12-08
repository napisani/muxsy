package host

import (
	"context"
	"errors"

	"github.com/napisani/muxsy/internal/command"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/vcs"
	"github.com/napisani/muxsy/internal/vcs/git"
)

// ErrSessionGone reports that a Session no longer exists on its Host.
var ErrSessionGone = mux.ErrSessionGone

// Backend builds the multiplexer Backend a Host's commands run through.
type Backend func(command.Runner) mux.Backend

// CommandHost carries out this host's jobs through one Runner: the
// multiplexer through a mux.Backend over it, source control through vcs/git,
// and hooks directly.
type CommandHost struct {
	name    Name
	runner  command.Runner
	backend mux.Backend
}

func NewCommandHost(name Name, runner command.Runner, backend Backend) *CommandHost {
	return &CommandHost{name: name, runner: runner, backend: backend(runner)}
}

func (h *CommandHost) Name() Name { return h.name }

// Topology reads the Host's multiplexer.
func (h *CommandHost) Topology() (mux.Topology, error) {
	return h.backend.Snapshot(context.Background())
}

// PanePaths lists the working directory of every pane of a Session.
func (h *CommandHost) PanePaths(id string) ([]string, error) {
	sessions, err := mux.SessionsOf(h.backend)
	if err != nil {
		return nil, err
	}
	return sessions.PanePaths(context.Background(), mux.SessionID(id))
}

// Run executes a command on the Host, so a hook acts where the Session lives.
func (h *CommandHost) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	return h.runner.Run(ctx, name, args...)
}

// CheckoutState reads the source-control state of a Session's first pane.
// It reports false when the pane is not in a checkout with an origin and a
// line.
func (h *CommandHost) CheckoutState(id string) (vcs.State, bool, error) {
	panes, err := h.PanePaths(id)
	if err != nil || len(panes) == 0 {
		return vcs.State{}, false, unreachableOnly(err)
	}
	return git.New(h.runner).State(context.Background(), panes[0])
}

func unreachableOnly(err error) error {
	if errors.Is(err, command.ErrUnreachable) {
		return err
	}
	return nil
}
