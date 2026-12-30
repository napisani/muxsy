package daemon

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/pace"
	"github.com/napisani/muxsy/internal/snapshot"
)

// closeCheck is how often the daemon looks for sessions close_after closes.
var closeCheck = pace.Of(time.Minute)

// closeFinishedSessions closes the sessions of finished automation agents as
// their close_after passes, until ctx ends.
func (s *Server) closeFinishedSessions(ctx context.Context) {
	clients, err := mux.SwitcherOf(s.deps.Backend)
	if err != nil {
		s.deps.Logger.Info("automation.close_off", "reason", "the multiplexer does not say who is attached", "err", err.Error())
		return
	}
	ticker := time.NewTicker(closeCheck)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		for _, agent := range s.deps.Agents.Agents() {
			if !s.closeDue(agent, time.Now()) {
				continue
			}
			if err := s.closeSessionOf(ctx, clients, agent); err != nil {
				s.deps.Logger.Warn("automation.close", "agent", agent.ID, "automation", agent.Initiator.ID, "err", err.Error())
			}
		}
	}
}

// closeDue reports whether agent finished successfully, in the session an
// automation of this host started it in, longer ago than its close_after. A
// resumed run is someone's to follow up, and a pinned one is kept.
func (s *Server) closeDue(agent agents.Agent, now time.Time) bool {
	name, ours := strings.CutPrefix(agent.Initiator.ID, string(s.deps.Self)+"/")
	started := ours && agent.Initiator.Kind == agents.ByAutomation && agent.Plan != nil && agent.Plan.Resume == nil
	finished := agent.State == agents.Settled && agent.Outcome == agents.OK
	if !started || !finished || agent.Pinned {
		return false
	}
	automation, ok := s.automations.engine.Get(name)
	// Round strips the monotonic clock, which stops while the machine sleeps.
	return ok && automation.CloseAfter > 0 && now.Round(0).Sub(agent.Since) >= automation.CloseAfter
}

// closeSessionOf removes the session agent is in, unless another agent is in
// it, someone is attached to it or its removal is blocked.
func (s *Server) closeSessionOf(ctx context.Context, clients mux.ClientSwitcher, agent agents.Agent) error {
	current, err := s.deps.Snapshots.Load()
	if err != nil {
		return err
	}
	session, alone := s.sessionOfOnly(agent, current)
	if !alone {
		return nil
	}
	if kept, err := s.keptOpen(ctx, clients, mux.SessionID(session.ID)); err != nil || kept {
		return err
	}
	return s.deps.Deliverer.WhileIdle(agent, func() error {
		latest, ok := s.deps.Agents.Get(agent.ID)
		if !ok || !s.closeDue(latest, time.Now()) {
			return nil
		}
		removed, err := s.removeSession(ctx, api.SessionRemoveParams{Session: wireRef(session.Ref()), Name: session.Name})
		if err != nil {
			return err
		}
		if removed.Failure != "" {
			return errors.New(removed.Failure)
		}
		s.deps.Logger.Info("automation.close", "agent", agent.ID, "automation", agent.Initiator.ID, "session", session.Name)
		s.Refresh()
		return nil
	})
}

// sessionOfOnly is the session whose only agent is agent, and false when
// there is none.
func (s *Server) sessionOfOnly(agent agents.Agent, current snapshot.Snapshot) (snapshot.Session, bool) {
	inPane := make(map[string]string)
	for _, tracked := range s.deps.Agents.Agents() {
		inPane[string(tracked.Pane)] = tracked.ID
	}
	for _, session := range current.All {
		var ids []string
		for _, window := range session.Windows {
			for _, pane := range window.Panes {
				if id, ok := inPane[pane.ID]; ok {
					ids = append(ids, id)
				}
			}
		}
		if len(ids) == 1 && ids[0] == agent.ID {
			return session, true
		}
	}
	return snapshot.Session{}, false
}

// keptOpen reports whether someone is attached to the session or blocked its
// removal.
func (s *Server) keptOpen(ctx context.Context, clients mux.ClientSwitcher, id mux.SessionID) (bool, error) {
	attached, err := clients.Clients(ctx)
	if err != nil {
		return true, err
	}
	for _, client := range attached {
		if client.Session == id {
			return true, nil
		}
	}
	blocked, err := s.deps.Sessions.RemovalBlocked(ctx, id)
	return blocked != "", err
}
