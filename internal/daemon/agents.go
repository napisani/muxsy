package daemon

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/http"
	"path/filepath"
	"slices"
	"syscall"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/process"
	"github.com/napisani/muxsy/internal/store"
)

const (
	// maxAgentReport bounds one adapter request.
	maxAgentReport = 64 << 10
	// agentSaveInterval is how long agents' changes may wait to be saved;
	// they are observations, rebuilt from the agents if lost.
	agentSaveInterval = time.Second
	// screenTimeout bounds reading one pane's screen.
	screenTimeout = 2 * time.Second
)

// serveAgentEvents takes adapters' reports, one JSON line each. A line this
// daemon cannot read is skipped, so a newer adapter's extra events are
// harmless.
func (s *Server) serveAgentEvents(w http.ResponseWriter, r *http.Request) {
	if s.deps.Agents == nil {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	peer, _ := r.Context().Value(peerKey{}).([]int)
	lines := bufio.NewScanner(io.LimitReader(r.Body, maxAgentReport))
	changed := false
	for lines.Scan() {
		var event agents.Event
		if json.Unmarshal(lines.Bytes(), &event) != nil || event.V != agents.EventVersion || !s.deps.Agents.Knows(event.Agent) || event.Pane == "" {
			continue
		}
		changed = s.applyAgentReport(r.Context(), event, peer) || changed
	}
	if changed {
		s.Refresh()
		s.wakeDeliveries()
	}
	w.WriteHeader(http.StatusNoContent)
}

func (s *Server) applyAgentReport(ctx context.Context, event agents.Event, peer []int) bool {
	// Retiring a run waits for any report already admitted from its pane.
	unlock := s.reports.lock(event.Pane)
	defer unlock()
	if inside, why := s.runsIn(event.Pane, peer); !inside {
		s.deps.Logger.Warn("agent.refused", "agent", string(event.Agent), "pane", string(event.Pane), "peer", peer, "reason", why)
		return false
	}
	if outer, ok := s.nestedIn(event); ok {
		s.deps.Logger.Debug("agent.nested", "agent", string(event.Agent), "pid", event.PID, "in", outer.ID)
		return false
	}
	observation := s.deps.Agents.Observe(event)
	if observation == agents.ReportIgnored {
		return false
	}
	s.rememberAgent(ctx, event)
	if observation == agents.ReportCreated {
		if text, ok := s.screen(event.Pane); ok {
			s.deps.Agents.Baseline(event.Pane, text)
		}
	}
	return observation == agents.ReportCreated || observation == agents.ReportChanged
}

func (s *Server) rememberAgent(ctx context.Context, event agents.Event) {
	if s.deps.AgentEntries == nil || event.Session == "" {
		return
	}
	conversation := agents.Conversation{ID: event.Session, Transcript: event.Transcript}
	if !agents.CanResume(s.deps.AgentPrograms[event.Agent], conversation) {
		return
	}
	sighting := store.AgentSighting{Kind: event.Agent, Conversation: conversation, At: time.Now()}
	if filepath.IsAbs(event.Dir) {
		sighting.Dir = event.Dir
	}
	if session, pane, ok := s.hub.holding(string(event.Pane)); ok {
		if session.ShortID != "" {
			sighting.Session, sighting.SessionName = session.ShortID, session.Name
		}
		// Not every agent reports its directory; the pane's is where it started.
		if sighting.Dir == "" && filepath.IsAbs(pane.Dir) {
			sighting.Dir = pane.Dir
		}
	}
	if run, ok := s.deps.Agents.OnPane(event.Pane); ok && run.Kind == event.Agent && run.Session == event.Session {
		sighting.Run = run.ID
	}
	entry, err := s.deps.AgentEntries.Remember(ctx, sighting)
	if err != nil {
		s.deps.Logger.Warn("daemon.remember_agent", "kind", string(event.Agent), "err", err.Error())
		return
	}
	run, identified := s.deps.Agents.Identify(event.Pane, event.Agent, event.Session, entry.Short, entry.Pinned)
	// A pin set before the run had an identity is the identity's from now on.
	if current, ok := s.deps.Agents.Get(run); identified && ok && current.Pinned && !entry.Pinned {
		if err := s.deps.AgentEntries.Pin(ctx, entry.Short, true); err != nil {
			s.deps.Logger.Warn("agent.pin", "agent", entry.Short, "err", err.Error())
		}
	}
}

// peerKey holds, in a request's context, the ancestry of the process on the
// other end of its unix socket connection.
type peerKey struct{}

// withPeer reads the peer's ancestry as the connection is accepted, while
// the peer waits on it: a hook that gives up on a slow daemon exits, and
// its ancestry can no longer be read.
func withPeer(ctx context.Context, conn net.Conn) context.Context {
	if unixConn, ok := conn.(*net.UnixConn); ok {
		if pid, err := process.PeerPID(unixConn); err == nil {
			return context.WithValue(ctx, peerKey{}, process.Ancestry(pid))
		}
	}
	return ctx
}

// runsIn reports whether the process with ancestry runs in pane, and if
// not why. An agent's report names its own pane, and Codex runs its hooks in
// one shared server whose environment names the pane of the first Codex to
// start it; only a report from inside the pane can be believed.
func (s *Server) runsIn(pane mux.PaneID, ancestry []int) (bool, string) {
	if len(ancestry) == 0 {
		return false, "the reporting process is unknown"
	}
	ctx, cancel := context.WithTimeout(context.Background(), screenTimeout)
	defer cancel()
	root, err := s.deps.Backend.Process(ctx, pane)
	switch {
	case err != nil:
		return false, "cannot read the pane's process: " + err.Error()
	case !slices.Contains(ancestry, root):
		return false, "the reporting process does not run in the pane"
	case root <= 0 || !alive(root):
		return false, "the pane's reporting process exited"
	}
	return true, ""
}

// nestedIn reports the agent event's process runs under: another kind of
// agent already in the pane whose process is its ancestor, as when Pi runs
// Claude Code to reach a model. The pane's agent is the outermost one.
func (s *Server) nestedIn(event agents.Event) (agents.Agent, bool) {
	outer, ok := s.deps.Agents.OnPane(event.Pane)
	if !ok || outer.Kind == event.Agent || outer.State == agents.Exited || outer.PID == 0 || event.PID == 0 || outer.PID == event.PID {
		return agents.Agent{}, false
	}
	return outer, process.Descends(event.PID, outer.PID)
}

// wakeDeliveries has held messages look at their agents again.
func (s *Server) wakeDeliveries() {
	if s.deps.Deliverer != nil {
		s.deps.Deliverer.Wake()
	}
}

// agentChecks are what Reconcile needs from this host: its panes, as read at
// read, its processes and its screens.
func (s *Server) agentChecks(list api.SessionList, read time.Time) agents.Checks {
	panes := make(map[mux.PaneID]bool)
	dead := make(map[mux.PaneID]bool)
	for _, session := range list.All {
		for _, window := range session.Windows {
			for _, pane := range window.Panes {
				panes[mux.PaneID(pane.ID)] = true
				if pane.Dead {
					dead[mux.PaneID(pane.ID)] = true
				}
			}
		}
	}
	return agents.Checks{Panes: panes, Dead: dead, Read: read, Alive: alive, Screen: s.screen, View: s.view}
}

// view reads a pane for blocked detection, logging when its reads start and
// stop failing, since a pane that cannot be read is never seen blocked.
func (s *Server) view(pane mux.PaneID) (mux.View, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), screenTimeout)
	defer cancel()
	view, err := s.deps.Backend.View(ctx, pane)
	s.unreadMu.Lock()
	defer s.unreadMu.Unlock()
	switch _, failing := s.unread[pane]; {
	case err != nil && !failing:
		s.unread[pane] = struct{}{}
		s.deps.Logger.Warn("agents.view", "pane", string(pane), "err", err.Error())
	case err == nil && failing:
		delete(s.unread, pane)
		s.deps.Logger.Info("agents.view", "pane", string(pane), "read", true)
	}
	return view, err == nil
}

// alive reports whether pid runs; one owned by another user still runs.
func alive(pid int) bool {
	err := syscall.Kill(pid, 0)
	return err == nil || errors.Is(err, syscall.EPERM)
}

func (s *Server) screen(pane mux.PaneID) (string, bool) {
	ctx, cancel := context.WithTimeout(context.Background(), screenTimeout)
	defer cancel()
	text, err := s.deps.Backend.Capture(ctx, pane, 0)
	return text, err == nil
}

// saveAgents writes the agents' changes to the store at most once per
// interval until ctx ends; Serve saves once more after it drains.
func (s *Server) saveAgents(ctx context.Context) {
	ticker := time.NewTicker(agentSaveInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			s.flushAgents(ctx)
		}
	}
}

func (s *Server) flushAgents(ctx context.Context) {
	if s.deps.Agents == nil || s.deps.AgentStore == nil {
		return
	}
	snapshot, changed := s.deps.Agents.Unsaved()
	if !changed {
		return
	}
	if err := s.deps.AgentStore.Save(ctx, snapshot); err != nil {
		s.deps.Logger.Warn("daemon.save_agents", "err", err.Error())
		return
	}
	s.deps.Agents.Saved(snapshot)
}
