package daemon

import (
	"context"
	"errors"
	"strings"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/host"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/repoconfig"
	"github.com/napisani/muxsy/internal/store"
	"github.com/napisani/muxsy/internal/worktrees"
)

// worktrees is this daemon's worktree manager, or an error saying it has
// none.
func (s *Server) worktrees() (*worktrees.Manager, error) {
	if s.deps.Worktrees == nil {
		return nil, &api.Error{Code: api.CodeUnsupported, Message: "this daemon makes no worktrees"}
	}
	return s.deps.Worktrees, nil
}

func (s *Server) listRepos(ctx context.Context, _ api.RepoListParams) (api.Repos, error) {
	manager, err := s.worktrees()
	if err != nil {
		return api.Repos{}, err
	}
	found, err := manager.Repos(ctx)
	if err != nil {
		return api.Repos{}, err
	}
	repos := api.Repos{Repos: []api.Repo{}}
	for _, repo := range found {
		repos.Repos = append(repos.Repos, wireRepo(repo, ""))
	}
	return repos, nil
}

func (s *Server) repoStatus(ctx context.Context, params api.RepoParams) (api.Repo, error) {
	dir, err := host.Path(params.Dir)
	if err != nil {
		return api.Repo{}, invalidParams(err)
	}
	params.Dir = dir
	manager, err := s.worktrees()
	if err != nil {
		return api.Repo{}, err
	}
	repo, err := manager.Repo(ctx, params.Dir)
	if err != nil {
		return api.Repo{}, invalidParams(err)
	}
	previous, err := manager.Previous(ctx, repo.Config.Path)
	if err != nil {
		return api.Repo{}, err
	}
	return wireRepo(repo, previous), nil
}

func (s *Server) trustRepo(ctx context.Context, params api.RepoTrustParams) (api.Repo, error) {
	dir, err := host.Path(params.Dir)
	if err != nil {
		return api.Repo{}, invalidParams(err)
	}
	params.Dir = dir
	manager, err := s.worktrees()
	if err != nil {
		return api.Repo{}, err
	}
	repo, err := manager.Trust(ctx, params.Dir, params.Hash)
	if err != nil {
		return api.Repo{}, invalidParams(err)
	}
	return wireRepo(repo, ""), nil
}

func (s *Server) openRepoSource(ctx context.Context, params api.RepoOpenParams) (api.RepoOpened, error) {
	if strings.TrimSpace(params.Name) == "" {
		return api.RepoOpened{}, invalidParams(errors.New("type a session name"))
	}
	if params.Agent == "" && params.Prompt != "" {
		return api.RepoOpened{}, invalidParams(errors.New("choose an agent to start with the prompt"))
	}
	dir, err := host.Path(params.Dir)
	if err != nil {
		return api.RepoOpened{}, invalidParams(err)
	}
	manager, err := s.worktrees()
	if err != nil {
		return api.RepoOpened{}, err
	}
	request := worktrees.OpenRequest{Dir: dir, Name: params.Name, Source: params.Source}
	if params.Agent != "" {
		request.Agent = &worktrees.AgentRequest{
			Kind: agents.Kind(params.Agent), Tuning: tuningOf(params.AgentTuning), Prompt: params.Prompt,
			Initiator: s.callerOf(ctx, nil).initiator(),
		}
	}
	created, err := manager.OpenSource(ctx, request, func(path string) (worktrees.Created, error) {
		if params.Agent != "" {
			started, err := s.spawnAgent(ctx, api.SpawnParams{
				Dir: path, Name: params.Name, Kind: params.Agent, Prompt: params.Prompt, AgentTuning: params.AgentTuning, Unique: true,
			})
			return worktrees.Created{
				Session: mux.SessionID(started.Session), SessionName: started.SessionName,
				Agent: started.Agent, Send: started.Send, Warnings: started.Warnings,
			}, err
		}
		session, err := s.createSession(ctx, api.SessionCreateParams{Dir: path, Name: params.Name, Unique: true})
		return worktrees.Created{Session: mux.SessionID(session.ID), SessionName: session.Name, Warnings: session.Warnings}, err
	})
	return api.RepoOpened{
		Session: string(created.Session), SessionName: created.SessionName, Path: created.Path, Line: created.Line,
		Reused: created.Reused, Agent: created.Agent, Send: created.Send, Warnings: created.Warnings,
	}, err
}

func (s *Server) listWorktrees(ctx context.Context, params api.WorktreeListParams) (api.Worktrees, error) {
	manager, err := s.worktrees()
	if err != nil {
		return api.Worktrees{}, err
	}
	listed, err := manager.List(ctx, params.Repo)
	if err != nil {
		return api.Worktrees{}, err
	}
	return wireWorktrees(listed), nil
}

func (s *Server) createWorktree(ctx context.Context, params api.WorktreeCreateParams) (api.WorktreeCreated, error) {
	dir, err := host.Path(params.Dir)
	if err != nil {
		return api.WorktreeCreated{}, invalidParams(err)
	}
	params.Dir = dir
	manager, err := s.worktrees()
	if err != nil {
		return api.WorktreeCreated{}, err
	}
	request, err := createRequestOf(params.Dir, params.CreateWorktree)
	if err != nil {
		return api.WorktreeCreated{}, invalidParams(err)
	}
	if params.Agent != "" {
		request.Agent = &worktrees.AgentRequest{
			Kind: agents.Kind(params.Agent), Tuning: tuningOf(params.AgentTuning), Prompt: params.Prompt,
			Initiator: s.callerOf(ctx, nil).initiator(),
		}
	}
	created, err := manager.Create(ctx, request)
	if err != nil {
		return api.WorktreeCreated{}, err
	}
	return wireWorktreeCreated(created), nil
}

func (s *Server) removeWorktree(ctx context.Context, params api.WorktreeRemoveParams) (api.WorktreeRemoved, error) {
	manager, err := s.worktrees()
	if err != nil {
		return api.WorktreeRemoved{}, err
	}
	removed, err := manager.Remove(ctx, worktrees.RemoveRequest{
		Ref: params.Worktree, Force: params.Force, Line: repoconfig.LinePolicy(params.Line),
	})
	if err != nil {
		return api.WorktreeRemoved{}, err
	}
	return wireRemovedWorktree(removed), nil
}

func (s *Server) mergeWorktree(ctx context.Context, params api.WorktreeMergeParams) (api.WorktreeMerged, error) {
	manager, err := s.worktrees()
	if err != nil {
		return api.WorktreeMerged{}, err
	}
	merged, err := manager.Merge(ctx, mergeRequestOf(params))
	if err != nil {
		return api.WorktreeMerged{}, err
	}
	return wireMerged(merged), nil
}

func (s *Server) adoptWorktrees(ctx context.Context, params api.WorktreeAdoptParams) (api.Worktrees, error) {
	dir, err := host.Path(params.Dir)
	if err != nil {
		return api.Worktrees{}, invalidParams(err)
	}
	params.Dir = dir
	manager, err := s.worktrees()
	if err != nil {
		return api.Worktrees{}, err
	}
	adopted, err := manager.Adopt(ctx, params.Dir, params.All)
	if err != nil {
		return api.Worktrees{}, invalidParams(err)
	}
	return wireWorktrees(adopted), nil
}

func (s *Server) pruneWorktrees(ctx context.Context, params api.WorktreePruneParams) (api.WorktreePruned, error) {
	dir, err := host.Path(params.Dir)
	if err != nil {
		return api.WorktreePruned{}, invalidParams(err)
	}
	params.Dir = dir
	manager, err := s.worktrees()
	if err != nil {
		return api.WorktreePruned{}, err
	}
	removed, kept, err := manager.PruneGone(ctx, params.Dir)
	if err != nil {
		return api.WorktreePruned{}, invalidParams(err)
	}
	return api.WorktreePruned{Removed: emptyIfNil(removed), Kept: emptyIfNil(kept)}, nil
}

func (s *Server) setUpWorktree(ctx context.Context, params api.WorktreeSetupParams) (api.WorktreeSetup, error) {
	manager, err := s.worktrees()
	if err != nil {
		return api.WorktreeSetup{}, err
	}
	plan, err := manager.Setup(ctx, params.Worktree, params.Files)
	if err != nil {
		return api.WorktreeSetup{}, err
	}
	return api.WorktreeSetup{Path: plan.Path, Commands: emptyIfNil(plan.Commands), Env: plan.Env, Warnings: plan.Warnings}, nil
}

// awaitedSetup is what an agent launched into a worktree waits for there.
func (s *Server) awaitedSetup(agent agents.Agent) string {
	if s.deps.Worktrees == nil || agent.Plan == nil || agent.Plan.Worktree == nil {
		return ""
	}
	ctx, cancel := storeContext()
	defer cancel()
	entry, err := s.deps.Worktrees.Find(ctx, agent.Plan.Worktree.Path)
	if err != nil {
		return ""
	}
	switch entry.State {
	case store.Creating, store.SettingUp:
		return "its worktree is being set up"
	case store.SetupFailed:
		return "its worktree's setup failed; its pane says why. Fix it, then run `muxsy worktree setup " + entry.Path + "`"
	}
	return ""
}

func (s *Server) finishSetup(ctx context.Context, params api.WorktreeSetupDoneParams) error {
	manager, err := s.worktrees()
	if err != nil {
		return err
	}
	return manager.SetupDone(ctx, params.Worktree, params.Failure)
}

func emptyIfNil(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}
