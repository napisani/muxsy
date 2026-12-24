package daemon

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/delivery"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/restore"
	"github.com/napisani/muxsy/internal/snapshot"
	"github.com/napisani/muxsy/internal/worktrees"
)

func (s *Server) prepareRecovery(ctx context.Context, p *api.RecoverParams) error {
	if c := s.callerOf(ctx, senderOf(p.From)); c.mcp || c.automated() {
		return &api.Error{Code: api.CodeAgentCaller, Message: "only a person can recover a failed agent"}
	}
	if p.Run == "" || p.Pane == "" || p.Session == "" {
		return invalidParams(errors.New("name the failed session, pane and run"))
	}
	if (p.Resend && p.Action != "retry") || (p.Last && p.Action != "dismiss") {
		return invalidParams(errors.New("only retry may resend and only dismiss may remove a session"))
	}
	return nil
}

func (s *Server) canRetry(plan *agents.LaunchPlan) bool {
	if !s.canLaunch() || s.deps.Spawner == nil {
		return false
	}
	return plan.Worktree == nil || s.deps.Worktrees != nil && (s.deps.Capabilities == nil || s.deps.Capabilities.Worktrees)
}

func (s *Server) unsentPrompt(run agents.Agent) (delivery.Send, bool) {
	if !s.canSend() || s.deps.Deliverer == nil {
		return delivery.Send{}, false
	}
	return s.deps.Deliverer.UnsentPrompt(run)
}

func failedTarget(sessions []snapshot.Session, p api.RecoverParams) (snapshot.Session, mux.FailedPane, error) {
	for _, session := range sessions {
		if session.ShortID != p.Session {
			continue
		}
		for _, window := range session.Windows {
			for _, pane := range window.Panes {
				if pane.ID == p.Pane && pane.Dead {
					return session, mux.FailedPane{Session: mux.SessionID(session.ID), Pane: mux.PaneID(pane.ID), Run: p.Run, Last: len(session.Windows) == 1 && len(window.Panes) == 1}, nil
				}
			}
		}
	}
	return snapshot.Session{}, mux.FailedPane{}, invalidParams(errors.New("the failed pane is no longer in this session"))
}

func (s *Server) recoverPane(ctx context.Context, p api.RecoverParams) (api.Recovered, error) {
	backend, ok := s.deps.Backend.(mux.PaneRecovery)
	if !ok || s.deps.Agents == nil {
		return api.Recovered{}, &api.Error{Code: api.CodeUnsupported, Message: "this host cannot recover agent panes"}
	}
	unlock := s.inputs.lock(mux.PaneID(p.Pane))
	defer unlock()
	current, err := s.deps.Snapshots.Load()
	if err != nil {
		return api.Recovered{}, err
	}
	session, target, err := failedTarget(current.All, p)
	if err != nil {
		return api.Recovered{}, err
	}
	run, found := s.deps.Agents.OnPane(target.Pane)
	if !found || run.Launch != target.Run || run.State != agents.Exited || run.Plan == nil {
		return api.Recovered{}, invalidParams(errors.New("this launch is no longer recoverable"))
	}
	if s.deps.Deliverer != nil && s.deps.Deliverer.Writing(target.Pane) {
		return api.Recovered{}, errors.New("delivery is still finishing; try again shortly")
	}
	var result api.Recovered
	switch p.Action {
	case "retry":
		return s.retryLaunch(ctx, backend, target, run, p.Resend)
	case "shell":
		shell, shellErr := backend.Shell(ctx)
		if shellErr != nil {
			return result, shellErr
		}
		err = backend.RecoverPane(ctx, target, mux.SpawnSpec{Dir: run.Plan.Dir, Command: []string{shell, "-l"}})
	case "dismiss":
		if target.Last != p.Last {
			return result, invalidParams(errors.New("the session layout changed; confirm dismissal again"))
		}
		if target.Last {
			result.Warnings, err = s.deps.Lifecycle.DismissLast(session, current.Visible, func(ctx context.Context) error { return backend.DismissPane(ctx, target) })
		} else {
			err = backend.DismissPane(ctx, target)
		}
	default:
		return result, invalidParams(errors.New("expected retry, shell or dismiss"))
	}
	if err == nil {
		s.deps.Agents.Retire(run.ID)
	}
	return result, err
}

func (s *Server) retryLaunch(ctx context.Context, backend mux.PaneRecovery, target mux.FailedPane, run agents.Agent, resend bool) (api.Recovered, error) {
	if !s.canRetry(run.Plan) {
		return api.Recovered{}, api.Disabled("agent launch")
	}
	plan := run.Plan
	if stat, err := os.Stat(plan.Dir); err != nil || !stat.IsDir() {
		return api.Recovered{}, errors.New("the original launch directory is unavailable")
	}
	start := worktrees.AgentStart{
		Session: string(target.Session), Dir: plan.Dir, Worktree: plan.Worktree,
		AgentRequest: worktrees.AgentRequest{Kind: run.Kind, Tuning: plan.Tuning, Fork: plan.Fork, Initiator: plan.Initiator, Labels: plan.Labels},
	}
	if plan.Worktree != nil {
		env, err := s.deps.Worktrees.RetryEnvironment(ctx, target.Session, run.Kind, *plan)
		if err != nil {
			return api.Recovered{}, err
		}
		start.Env = env
	}
	if plan.Resume != nil {
		conversation, err := s.restoreConversation(ctx, restore.SavedAgent{Kind: run.Kind, Conversation: plan.Resume.ID, Transcript: plan.Resume.Transcript})
		if err != nil {
			return api.Recovered{}, err
		}
		start.Resume = &conversation
	}
	if resend {
		send, ok := s.unsentPrompt(run)
		if !ok {
			return api.Recovered{}, invalidParams(errors.New("the first prompt is not confirmed unsent"))
		}
		start.Prompt, start.Cause = send.Text, send.Cause
	}
	started, warnings, err := s.deps.Spawner.Start([]worktrees.AgentStart{start}, func(launches []worktrees.Launch) ([]mux.PaneID, error) {
		launch := launches[0]
		next := mux.SpawnSpec{Command: launch.Command, Dir: launch.Dir, Env: launch.Env}
		if err := backend.RecoverPane(ctx, target, next); err != nil {
			return nil, fmt.Errorf("retry launch: %w", err)
		}
		return []mux.PaneID{target.Pane}, nil
	})
	if err != nil {
		return api.Recovered{}, err
	}
	return api.Recovered{Run: started[0].Agent, Send: started[0].Send, Warnings: warnings}, nil
}
