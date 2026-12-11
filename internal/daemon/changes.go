package daemon

import (
	"context"
	"errors"
	"regexp"
	"strings"
	"unicode"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/vcs"
)

func (s *Server) sessionChanges(ctx context.Context, params api.SessionChangesParams) (api.SessionChanges, error) {
	if s.deps.CheckoutChanges == nil {
		return api.SessionChanges{}, &api.Error{Code: api.CodeUnsupported, Message: "this daemon cannot read checkout changes"}
	}
	dir, err := s.changesPaneDir(params.Session, params.Pane)
	if err != nil {
		return api.SessionChanges{}, err
	}
	var pattern *regexp.Regexp
	if params.Contains != "" {
		query := params.Contains
		if len(query) > 512 {
			return api.SessionChanges{}, invalidParams(errors.New("content search is limited to 512 bytes"))
		}
		if !strings.ContainsFunc(query, unicode.IsUpper) {
			query = "(?i)" + query
		}
		pattern, err = regexp.Compile(query)
		if err != nil {
			return api.SessionChanges{}, invalidParams(errors.New("invalid content search regular expression"))
		}
	}
	if params.FullContext && (params.Path == "" || pattern != nil) {
		return api.SessionChanges{}, invalidParams(errors.New("full context requires one exact changed path without content search"))
	}
	changes, err := s.deps.CheckoutChanges(ctx, dir, vcs.DiffQuery{Path: params.Path, Contains: pattern, FullContext: params.FullContext})
	if err != nil {
		return api.SessionChanges{}, err
	}
	files := make([]api.ChangedFile, 0, len(changes.Files))
	for _, file := range changes.Files {
		files = append(files, api.ChangedFile{Path: file.Path, PreviousPath: file.PreviousPath, Status: file.Status, Patch: file.Patch, Problem: file.Problem, Deferred: file.Deferred})
	}
	return api.SessionChanges{FullContext: params.FullContext, Root: changes.Root, Files: files, Unsearched: changes.Unsearched}, nil
}

func (s *Server) changesPaneDir(sessionID, paneID string) (string, error) {
	session, err := s.own(sessionID, "")
	if err != nil {
		return "", err
	}
	for _, window := range session.Windows {
		for _, pane := range window.Panes {
			if pane.ID == paneID && !pane.Dead && pane.Dir != "" {
				return pane.Dir, nil
			}
		}
	}
	return "", invalidParams(errors.New("the session has no live pane with a known directory at that id"))
}

func (s *Server) sessionDiffContext(ctx context.Context, params api.SessionDiffParams) (api.SessionDiffContext, error) {
	ancestry, _ := ctx.Value(peerKey{}).([]int)
	if len(ancestry) == 0 || !s.byPerson(ctx, nil) {
		return api.SessionDiffContext{}, &api.Error{Code: api.CodeForbidden, Message: "only a local person can read the diff viewer context"}
	}
	if s.deps.CheckoutRoot == nil {
		return api.SessionDiffContext{}, &api.Error{Code: api.CodeUnsupported, Message: "this daemon cannot resolve the pane's checkout"}
	}
	dir, err := s.changesPaneDir(params.Session, params.Pane)
	if err != nil {
		return api.SessionDiffContext{}, err
	}
	root, err := s.deps.CheckoutRoot(ctx, dir)
	if err != nil {
		return api.SessionDiffContext{}, err
	}
	result := api.SessionDiffContext{Root: root}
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
