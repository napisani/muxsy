package daemon

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/worktrees"
)

func (s *Server) restartAgent(ctx context.Context, params api.RestartParams) (api.Restarted, error) {
	ancestry, _ := ctx.Value(peerKey{}).([]int)
	if len(ancestry) == 0 || !s.byPerson(ctx, nil) {
		return api.Restarted{}, &api.Error{Code: api.CodeForbidden, Message: "only a person connected to this host may restart an agent"}
	}
	if !s.canLaunch() {
		return api.Restarted{}, api.Disabled("agent launch")
	}
	backend, ok := s.deps.Backend.(mux.PaneRestarter)
	if !ok || s.deps.Agents == nil || s.deps.AgentEntries == nil || s.deps.Spawner == nil || s.deps.Deliverer == nil {
		return api.Restarted{}, &api.Error{Code: api.CodeUnsupported, Message: "this host does not support restarting an agent in its pane"}
	}
	agent, ok := s.deps.Agents.Get(params.Run)
	if !ok {
		return api.Restarted{}, invalidParams(fmt.Errorf("no current run %q", params.Run))
	}
	var restarted api.Restarted
	err := s.deps.Deliverer.WhileIdle(agent, func() error {
		ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), api.RestartTimeout)
		defer cancel()
		var err error
		restarted, err = s.replaceRun(ctx, backend, agent)
		return err
	})
	return restarted, err
}

func (s *Server) replaceRun(ctx context.Context, backend mux.PaneRestarter, agent agents.Agent) (api.Restarted, error) {
	current, found := s.deps.Agents.Get(agent.ID)
	if !found || current.PID == 0 || current.PID != agent.PID || current.State != agents.Settled || current.Restored || current.Session == "" {
		return api.Restarted{}, invalidParams(errors.New("the selected run is no longer confirmed idle and resumable"))
	}
	program, _ := s.deps.Agents.Program(agent.ID)
	quitter, ok := program.(agents.Quitter)
	if !ok || len(quitter.QuitKeys()) == 0 {
		return api.Restarted{}, invalidParams(errors.New("this agent has no supported graceful quit"))
	}
	entry, found, err := s.deps.AgentEntries.Find(ctx, current.Kind, current.Session)
	if err != nil {
		return api.Restarted{}, err
	}
	if !found || !agents.CanResume(program, entry.Conversation) {
		return api.Restarted{}, invalidParams(agents.ErrNoConversation)
	}
	if current.Transcript != "" && current.Transcript != entry.Conversation.Transcript {
		return api.Restarted{}, invalidParams(errors.New("the saved transcript does not match this run"))
	}
	if entry.Conversation.Transcript == "" || !filepath.IsAbs(entry.Conversation.Transcript) {
		return api.Restarted{}, invalidParams(errors.New("the agent has no saved transcript to reopen"))
	}
	if stat, err := os.Stat(entry.Conversation.Transcript); err != nil || !stat.Mode().IsRegular() {
		return api.Restarted{}, invalidParams(errors.New("the agent's saved transcript is unavailable"))
	}
	for _, run := range s.deps.Agents.Agents() {
		if run.ID != current.ID && run.Kind == current.Kind && run.Session == current.Session && run.State != agents.Exited {
			return api.Restarted{}, invalidParams(errors.New("another run is already using this conversation"))
		}
	}
	session, dir, err := s.paneOf(current.Pane)
	if err != nil {
		return api.Restarted{}, invalidParams(err)
	}
	if stat, err := os.Stat(dir); err != nil || !stat.IsDir() {
		return api.Restarted{}, invalidParams(errors.New("the pane's working directory is unavailable"))
	}
	start := worktrees.AgentStart{AgentRequest: worktrees.AgentRequest{Kind: current.Kind}, Session: session, Dir: dir, Resume: &entry.Conversation}
	var paneWarning string
	started, warnings, err := s.deps.Spawner.Start([]worktrees.AgentStart{start}, func(launches []worktrees.Launch) ([]mux.PaneID, error) {
		unlock := s.inputs.lock(current.Pane)
		defer unlock()
		latest, found := s.deps.Agents.Get(current.ID)
		if !found || latest.State != agents.Settled || latest.PID != current.PID || latest.Session != current.Session || latest.Starts != current.Starts {
			return nil, errors.New("the agent changed while preparing its restart")
		}
		view, err := s.deps.Backend.View(ctx, current.Pane)
		if err != nil {
			return nil, err
		}
		if !program.Composer(view).Deliverable() {
			return nil, errors.New("restart requires an empty composer with no open dialog")
		}
		if watcher, ok := program.(agents.ScreenWatcher); ok && watcher.ReadScreen(view.Screen).Busy {
			return nil, errors.New("the agent is busy")
		}
		root, err := s.deps.Backend.Process(ctx, current.Pane)
		if err != nil {
			return nil, err
		}
		if root != current.PID {
			return nil, errors.New("restart requires the agent to own the pane, not to be running inside a shell or wrapper")
		}
		launch := launches[0]
		restart := mux.PaneRestart{Pane: current.Pane, PID: root, Seen: view, Quit: quitter.QuitKeys(), Next: mux.SpawnSpec{
			Dir: dir, Command: launch.Command, Env: launch.Env,
		}}
		warning, err := backend.RestartPane(ctx, restart, func() {
			unlock := s.reports.lock(current.Pane)
			defer unlock()
			s.deps.Agents.Retire(current.ID)
			s.Refresh()
		})
		paneWarning = warning
		if err != nil {
			return nil, err
		}
		return []mux.PaneID{current.Pane}, nil
	})
	if err != nil {
		return api.Restarted{}, err
	}
	if err := s.waitForRestart(ctx, started[0].Agent, current); err != nil {
		return api.Restarted{}, err
	}
	if paneWarning != "" {
		warnings = append(warnings, paneWarning)
	}
	return api.Restarted{Run: started[0].Agent, Warnings: warnings}, nil
}

func (s *Server) waitForRestart(ctx context.Context, id string, prior agents.Agent) error {
	ticks := time.NewTicker(50 * time.Millisecond)
	defer ticks.Stop()
	for {
		run, found := s.deps.Agents.OnPane(prior.Pane)
		if found && run.ID == id && run.State == agents.Exited {
			return errors.New("the replacement exited; recover the failed pane in Sessions")
		}
		if found && run.Session != "" {
			if run.ID == id && run.Session == prior.Session && run.Kind == prior.Kind && run.State != agents.Exited {
				return nil
			}
			return errors.New("the replacement did not reopen the expected conversation; inspect the pane before trying again")
		}
		select {
		case <-ctx.Done():
			return errors.New("replacement launched, but resume was not confirmed; inspect the pane before trying again")
		case <-ticks.C:
		}
	}
}
