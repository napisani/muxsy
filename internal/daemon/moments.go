package daemon

import (
	"cmp"
	"context"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/automations"
	"github.com/napisani/muxsy/internal/mux"
)

// momentsQueued bounds the moments waiting for their hooks; beyond it they
// are dropped and logged, so a stuck blocking hook cannot grow the daemon.
const momentsQueued = 256

type paneSession struct{ short, name string }

// moments hands agents' moments, in the order they happened, to the one
// goroutine that runs their hooks.
type moments struct {
	queue chan agents.Moment
	// sessions is the session each pane was in at the last refresh, so a
	// moment for a pane gone since still names it.
	sessions map[mux.PaneID]paneSession
}

func newMoments() moments {
	return moments{queue: make(chan agents.Moment, momentsQueued), sessions: make(map[mux.PaneID]paneSession)}
}

// noteMoments queues what agents did since the last refresh. Only refresh
// calls it, so sessions needs no lock.
func (s *Server) noteMoments(list api.SessionList) {
	if s.deps.Agents == nil {
		return
	}
	previous := s.moments.sessions
	s.moments.sessions = make(map[mux.PaneID]paneSession, len(previous))
	for _, session := range list.All {
		for _, window := range session.Windows {
			for _, pane := range window.Panes {
				s.moments.sessions[mux.PaneID(pane.ID)] = paneSession{session.ShortID, session.Name}
			}
		}
	}
	for _, change := range s.deps.Agents.Changes() {
		// Noted a refresh later than it happened, which an automation added in
		// between must not take for its own.
		at := change.Agent.Since
		if at.IsZero() {
			at = time.Now()
		}
		session, ok := s.moments.sessions[change.Agent.Pane]
		if !ok {
			session = previous[change.Agent.Pane]
		}
		moment := agents.Moment{Change: change, Host: s.deps.Self, Session: session.name, Cause: s.causeOf(change), At: at}
		if change.Kind == agents.SettledChange && session.short != "" {
			s.turnEnded(session.short)
		}
		select {
		case s.moments.queue <- moment:
		default:
			s.deps.Logger.Warn("agent.moment_dropped", "agent", change.Agent.ID, "kind", string(change.Kind))
		}
	}
}

// causeOf is the automation whose prompt started the turn a change ends or
// asks in: the last send typed into the agent before this rest.
func (s *Server) causeOf(change agents.Change) string {
	if s.deps.Deliverer == nil {
		return ""
	}
	switch change.Kind {
	case agents.SettledChange:
		// The next turn may have begun before this look, and is not the one
		// that ended.
		starts := cmp.Or(change.Agent.Activity.LastStarts, change.Agent.Starts)
		return s.deps.Deliverer.CauseOf(change.Agent.ID, change.Agent.Settles, starts)
	case agents.AskedChange:
		return s.deps.Deliverer.CauseOf(change.Agent.ID, change.Agent.Settles+1, change.Agent.Starts)
	}
	return ""
}

// runMoments fires each moment's hook Event, then runs the automations it
// triggers, until ctx ends.
func (s *Server) runMoments(ctx context.Context) {
	for {
		select {
		case <-ctx.Done():
			return
		case moment := <-s.moments.queue:
			s.deps.Logger.Info("agent."+string(moment.Kind), "agent", moment.Agent.ID, "session", moment.Session, "outcome", string(moment.Agent.Outcome),
				"state", string(moment.Agent.State), "from", string(moment.Agent.Unblocked), "source", string(moment.Agent.Source))
			for _, warning := range moment.Kind.Event().Fire(s.deps.Hooks, moment)[0].Warnings {
				s.deps.Logger.Warn("hook.warning", "event", "agent."+string(moment.Kind), "warning", warning)
			}
			s.triggerAutomations(moment)
		}
	}
}

// triggerAutomations runs the automations a moment triggers, each in the
// background as a scheduled one runs.
func (s *Server) triggerAutomations(moment agents.Moment) {
	if s.automations == nil {
		return
	}
	event := automations.Event{
		Name: moment.Kind.Event().Name, Host: s.deps.Self, Agent: moment.Agent.ID, Kind: string(moment.Agent.Kind),
		Session: moment.Session, Pane: string(moment.Agent.Pane), Outcome: moment.Outcome(), Cause: moment.Cause, At: moment.At,
	}
	for _, occurrence := range s.automations.engine.OnEvent(event) {
		s.automations.runs.Go(func() { s.runOccurrence(s.automations.ctx, occurrence) })
	}
}
