package daemon

import (
	"context"
	"errors"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/comparison"
)

func (s *Server) sessionChanges(ctx context.Context, params api.SessionChangesParams) (api.SessionChanges, error) {
	if s.deps.Reviews == nil {
		return api.SessionChanges{}, &api.Error{Code: api.CodeUnsupported, Message: "this daemon cannot read checkout changes"}
	}
	scope, dir, err := s.changesPane(params.Session, params.Pane)
	if err != nil {
		return api.SessionChanges{}, err
	}
	query, err := comparison.Query(params.Path, params.Contains, params.FullContext)
	if err != nil {
		return api.SessionChanges{}, invalidParams(err)
	}
	entry, err := s.resolveReview(ctx, scope, dir, params)
	if err != nil {
		return api.SessionChanges{}, err
	}
	changes, err := entry.review.Read(ctx, query)
	if err != nil {
		return api.SessionChanges{}, err
	}
	files := make([]api.ChangedFile, 0, len(changes.Files))
	for _, file := range changes.Files {
		files = append(files, api.ChangedFile{Path: file.Path, PreviousPath: file.PreviousPath, Status: file.Status, Patch: file.Patch, Problem: file.Problem, Deferred: file.Deferred})
	}
	result := api.SessionChanges{FullContext: params.FullContext, Root: entry.review.Root(), Files: files, Unsearched: changes.Unsearched}
	if params.Comparison != "" {
		s.reviews.add(entry)
	}
	if entry.info.Handle != "" {
		result.Review = &entry.info
	}
	return result, nil
}

func (s *Server) changesPane(sessionID, paneID string) (reviewScope, string, error) {
	session, err := s.own(sessionID, "")
	if err != nil {
		return reviewScope{}, "", err
	}
	for _, window := range session.Windows {
		for _, pane := range window.Panes {
			if pane.ID == paneID && !pane.Dead && pane.Dir != "" {
				return reviewScope{instance: session.Instance, session: session.ID, short: session.ShortID, pane: pane.ID}, pane.Dir, nil
			}
		}
	}
	return reviewScope{}, "", invalidParams(errors.New("the session has no live pane with a known directory at that id"))
}

func (s *Server) sessionDiffContext(ctx context.Context, params api.SessionDiffParams) (api.SessionDiffContext, error) {
	ancestry, _ := ctx.Value(peerKey{}).([]int)
	if len(ancestry) == 0 || !s.byPerson(ctx, nil) {
		return api.SessionDiffContext{}, &api.Error{Code: api.CodeForbidden, Message: "only a local person can read the diff viewer context"}
	}
	if s.deps.Reviews == nil {
		return api.SessionDiffContext{}, &api.Error{Code: api.CodeUnsupported, Message: "this daemon cannot resolve the pane's checkout"}
	}
	_, dir, err := s.changesPane(params.Session, params.Pane)
	if err != nil {
		return api.SessionDiffContext{}, err
	}
	review, err := s.openComparison(ctx, dir, params.Comparison)
	if err != nil {
		return api.SessionDiffContext{}, err
	}
	result := api.SessionDiffContext{Root: review.Root()}
	if params.Comparison != "" {
		if err := review.Validate(ctx); err != nil {
			return api.SessionDiffContext{}, err
		}
		versions := review.Versions()
		result.Comparison = params.Comparison
		result.Before, result.After, result.Live = versions.Base.Version, versions.After, versions.Live
	}
	if s.deps.Agents == nil {
		return result, nil
	}
	agent, ok := diffAgent(s.deps.Agents.Agents(), params)
	if ok {
		result.AgentKind = string(agent.Kind)
		result.Conversation = agent.Session
	}
	return result, nil
}

func diffAgent(runs []agents.Agent, params api.SessionDiffParams) (agents.Agent, bool) {
	var selected agents.Agent
	for _, run := range runs {
		if run.State == agents.Exited || string(run.Pane) != params.Pane || (params.Agent != "" && run.ID != params.Agent) {
			continue
		}
		if selected.ID != "" {
			return agents.Agent{}, false
		}
		selected = run
	}
	return selected, selected.ID != "" && !selected.Restored && selected.PID != 0 && selected.Session != ""
}
