package host

import (
	"context"
	"errors"

	"github.com/napisani/muxsy/internal/command"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/vcs"
)

// ErrSessionGone reports that a Session no longer exists on its Host.
var ErrSessionGone = mux.ErrSessionGone

// Backend builds the multiplexer Backend a Host's commands run through.
type Backend func(command.Runner) mux.Backend

// CommandHost carries out this host's jobs through one Runner: the
// multiplexer through a mux.Backend over it, source control through a vcs.VCS,
// and hooks directly.
type CommandHost struct {
	name    Name
	runner  command.Runner
	backend mux.Backend
	source  vcs.VCS
}

func NewCommandHost(name Name, runner command.Runner, backend Backend, source vcs.VCS) *CommandHost {
	return &CommandHost{name: name, runner: runner, backend: backend(runner), source: source}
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
	return h.source.State(context.Background(), panes[0])
}

// Standing compares the work in a Session's first pane with what others
// have. It is zero for a pane in no checkout.
func (h *CommandHost) Standing(ctx context.Context, id, base, published string) (vcs.Standing, error) {
	panes, err := h.PanePaths(id)
	if err != nil || len(panes) == 0 {
		return vcs.Standing{}, err
	}
	if _, err := h.source.Find(ctx, panes[0]); err != nil {
		if errors.Is(err, vcs.ErrNotARepo) {
			err = nil
		}
		return vcs.Standing{}, err
	}
	return h.source.Standing(ctx, panes[0], base, published)
}

func unreachableOnly(err error) error {
	if errors.Is(err, command.ErrUnreachable) {
		return err
	}
	return nil
}
