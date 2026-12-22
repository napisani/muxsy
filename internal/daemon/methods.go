package daemon

import (
	"context"
	"encoding/json"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/host"
	"github.com/napisani/muxsy/internal/snapshot"
)

// routed is the protocol a peer needs to take a forwarded repo, worktree or
// spawn call: 3.0 daemons took none and read no "~" paths.
func routed[P any](P) api.Protocol { return api.Protocol{Major: 3, Minor: 1} }

// routes are every method the daemon serves but events.subscribe and
// pair.revoke, which answer with a follow-up on the connection.
var routes = routeTable(
	Method[struct{}, api.SessionList]{
		Name: api.MethodSessionList, Optional: true,
		Local: func(s *Server, _ context.Context, _ struct{}) (api.SessionList, error) { return s.listSessions() },
	}.route(),
	Method[api.SessionSwitchParams, struct{}]{
		// A switch to another host may open an ssh connection and wait for
		// its tmux client to attach.
		Name: api.MethodSessionSwitch, Timeout: 30 * time.Second, Changes: true, Audited: true,
		Local: done((*Server).switchSession),
	}.route(),
	Method[api.SessionCreateParams, api.Created]{
		Name: api.MethodSessionCreate, Timeout: api.LifecycleTimeout, Changes: true, Audited: true,
		Local:  (*Server).createSession,
		Target: onHost(func(p *api.SessionCreateParams) *string { return &p.Host }),
		Requires: func(p api.SessionCreateParams) api.Protocol {
			switch {
			case p.Unique:
				return api.Protocol{Major: 3, Minor: 2}
			case p.Dir != "":
				return api.Protocol{Major: 3, Minor: 1}
			}
			return api.Protocol{}
		},
	}.route(),
	Method[api.SessionRemoveParams, api.Removed]{
		Name: api.MethodSessionRemove, Timeout: api.LifecycleTimeout, Changes: true, Audited: true,
		Local: (*Server).removeSession,
		Prepare: func(_ *Server, _ context.Context, p *api.SessionRemoveParams) error {
			if p.Session.ID == "" {
				return &api.Error{Code: api.CodeInvalidParams, Message: "a session is required"}
			}
			return nil
		},
		Target: onHost(func(p *api.SessionRemoveParams) *string { return &p.Session.Host }),
		// No client of the peer shows the session for this caller.
		ToPeer:   func(_ *Server, _ host.Name, p *api.SessionRemoveParams) { p.Caller = api.Caller{} },
		FromPeer: func(peer host.Name, r *api.Removed) { r.Ref.Host = string(peer) },
		After:    (*Server).listAfterRemoval,
	}.route(),
	Method[api.SessionSetParams, struct{}]{
		Name: api.MethodSessionSet, Changes: true, Audited: true,
		Local:   done((*Server).setSession),
		Prepare: checkSetting,
		Target:  atAddress(func(p *api.SessionSetParams) *string { return &p.Session }),
	}.route(),
	Method[api.SessionEnrichParams, api.SessionEnrichResult]{
		// A lookup may ask GitHub several times.
		Name: api.MethodSessionEnrich, Timeout: time.Minute,
		Local: (*Server).enrichSession,
	}.route(),
	Method[struct{}, api.MetadataRefresh]{
		Name: api.MethodRefreshMetadata, Optional: true, Timeout: api.LifecycleTimeout,
		Local: (*Server).refreshMetadata,
	}.route(),
	Method[api.RecoverParams, api.Recovered]{
		Name: api.MethodSessionRecover, Changes: true, Audited: true, AuditPeople: true, Timeout: api.LifecycleTimeout,
		Prepare:  (*Server).prepareRecovery,
		Target:   onHost(func(p *api.RecoverParams) *string { return &p.Host }),
		Requires: func(api.RecoverParams) api.Protocol { return api.Protocol{Major: 3, Minor: 30} },
		Local:    (*Server).recoverPane,
	}.route(),
	Method[api.SessionPreviewParams, api.SessionPreview]{
		Name: api.MethodSessionPreview, Audited: true,
		Local:  (*Server).previewSession,
		Target: onHost(func(p *api.SessionPreviewParams) *string { return &p.Host }),
		Requires: func(p api.SessionPreviewParams) api.Protocol {
			if p.Pane != "" {
				return api.Protocol{Major: 3, Minor: 37}
			}
			return api.Protocol{Major: 3, Minor: 4}
		},
	}.route(),
	Method[api.SessionFilesParams, api.SessionFiles]{
		Name: api.MethodSessionFiles, Audited: true, Timeout: 15 * time.Second,
		Local:  (*Server).sessionFiles,
		Target: onHost(func(p *api.SessionFilesParams) *string { return &p.Host }),
		Requires: func(p api.SessionFilesParams) api.Protocol {
			if p.Kinds != nil || p.CountKinds {
				return api.Protocol{Major: 3, Minor: 34}
			}
			if p.Directory != nil || p.Find != nil || p.Expected != "" || p.Offset != 0 {
				return api.Protocol{Major: 3, Minor: 33}
			}
			return api.Protocol{Major: 3, Minor: 32}
		},
	}.route(),
	Method[api.SessionFileParams, api.SessionFile]{
		Name: api.MethodSessionFile, Audited: true, Timeout: 15 * time.Second,
		Local:    (*Server).sessionFile,
		Target:   onHost(func(p *api.SessionFileParams) *string { return &p.Host }),
		Requires: func(api.SessionFileParams) api.Protocol { return api.Protocol{Major: 3, Minor: 32} },
	}.route(),
	Method[api.SessionSearchParams, api.SessionSearch]{
		Name: api.MethodSessionSearch, Audited: true, Timeout: 15 * time.Second,
		Local:  (*Server).sessionSearch,
		Target: onHost(func(p *api.SessionSearchParams) *string { return &p.Host }),
		Requires: func(p api.SessionSearchParams) api.Protocol {
			if p.Kinds != nil {
				return api.Protocol{Major: 3, Minor: 34}
			}
			if p.SearchID != "" {
				return api.Protocol{Major: 3, Minor: 33}
			}
			return api.Protocol{Major: 3, Minor: 32}
		},
	}.route(),
	Method[api.SessionCancelSearchParams, struct{}]{
		Name: api.MethodSessionCancelSearch, Audited: true,
		Local:    (*Server).cancelSearch,
		Target:   onHost(func(p *api.SessionCancelSearchParams) *string { return &p.Host }),
		Requires: func(api.SessionCancelSearchParams) api.Protocol { return api.Protocol{Major: 3, Minor: 33} },
	}.route(),
	Method[api.SessionChangesParams, api.SessionChanges]{
		Name: api.MethodSessionChanges, Audited: true, Timeout: 15 * time.Second,
		Local:    (*Server).sessionChanges,
		Target:   onHost(func(p *api.SessionChangesParams) *string { return &p.Host }),
		Requires: api.SessionChangesParams.RequiredProtocol,
	}.route(),
	Method[api.SessionDiffParams, api.SessionDiffContext]{
		Name: api.MethodSessionDiff, Timeout: 15 * time.Second,
		Local: (*Server).sessionDiffContext,
	}.route(),
	Method[api.UIFeedbackParams, struct{}]{
		Name:  api.MethodUIFeedback,
		Local: done((*Server).uiFeedback),
	}.route(),
	Method[api.UIGetParams, json.RawMessage]{
		Name:  api.MethodUIConfig,
		Local: (*Server).uiConfig,
	}.route(),
	Method[api.UIGetParams, map[string]string]{
		Name:  api.MethodUIGet,
		Local: (*Server).uiGet,
	}.route(),
	Method[api.UISetParams, struct{}]{
		Name: api.MethodUISet, Audited: true,
		Local: done((*Server).uiSet),
	}.route(),
	Method[api.PairCreateParams, api.PairCode]{
		Name: api.MethodPairCreate, Audited: true,
		Local: (*Server).createPairing,
	}.route(),
	Method[struct{}, []api.Pairing]{
		Name: api.MethodPairList, Optional: true,
		Local: (*Server).listPairings,
	}.route(),
	Method[api.SessionGitParams, api.SessionGitResult]{
		Name:  api.MethodSessionGit,
		Local: (*Server).sessionGit,
	}.route(),
	Method[api.SessionCacheParams, struct{}]{
		Name: api.MethodSessionCache, Changes: true, Audited: true,
		Local: done((*Server).cacheSession),
	}.route(),
	Method[api.ClientRegisterParams, api.ClientRegisterResult]{
		Name:  api.MethodClientRegister,
		Local: (*Server).registerClient,
	}.route(),
	Method[api.ClientSwitchParams, struct{}]{
		Name: api.MethodClientSwitch, Changes: true, Audited: true,
		Local: done((*Server).clientSwitch),
	}.route(),
	Method[api.SendParams, api.Send]{
		Name: api.MethodSend, Audited: true,
		Local:   (*Server).send,
		Prepare: (*Server).prepareSend,
		Target:  atAddress(func(p *api.SendParams) *string { return &p.Agent }),
		ToPeer:  (*Server).sendToPeer,
		FromPeer: func(peer host.Name, r *api.Send) {
			r.ID, r.Agent, r.Reason = qualify(peer, r.ID), qualify(peer, r.Agent), snapshot.Printable(r.Reason)
		},
	}.route(),
	Method[api.SendStatusParams, api.Send]{
		Name:   api.MethodSendStatus,
		Local:  (*Server).sendStatus,
		Target: atAddress(func(p *api.SendStatusParams) *string { return &p.Send }),
		FromPeer: func(peer host.Name, r *api.Send) {
			r.ID, r.Agent, r.Reason = qualify(peer, r.ID), qualify(peer, r.Agent), snapshot.Printable(r.Reason)
		},
	}.route(),
	Method[api.WaitParams, api.WaitResult]{
		Name: api.MethodWait, Timeout: waitHold + callTimeout, Audited: true,
		Local:  (*Server).wait,
		Target: waitTarget,
		FromPeer: func(peer host.Name, r *api.WaitResult) {
			r.WaitID, r.Agent = qualify(peer, r.WaitID), qualify(peer, r.Agent)
		},
	}.route(),
	Method[api.ReadParams, api.ReadResult]{
		Name: api.MethodRead, Audited: true,
		Local:    (*Server).read,
		Target:   atAddress(func(p *api.ReadParams) *string { return &p.Agent }),
		FromPeer: func(peer host.Name, r *api.ReadResult) { r.Agent = qualify(peer, r.Agent) },
	}.route(),
	Method[api.InputParams, api.InputResult]{
		Name: api.MethodInput, Audited: true, AuditPeople: true, Detail: inputDetail,
		Local:    (*Server).input,
		Prepare:  (*Server).prepareInput,
		Target:   atAddress(func(p *api.InputParams) *string { return &p.Agent }),
		FromPeer: func(peer host.Name, r *api.InputResult) { r.Agent = qualify(peer, r.Agent) },
	}.route(),
	Method[api.MarkParams, api.MarkResult]{
		Name: api.MethodMark, Changes: true, Audited: true,
		Local:   (*Server).mark,
		Prepare: (*Server).prepareMark,
		Target:  atAddress(func(p *api.MarkParams) *string { return &p.Agent }),
		Requires: func(p api.MarkParams) api.Protocol {
			if p.Action == api.MarkSettle && !p.Through.IsZero() {
				return api.Protocol{Major: 3, Minor: 26}
			}
			return api.Protocol{Major: 3, Minor: 11}
		},
		FromPeer: func(peer host.Name, r *api.MarkResult) { r.Agent.ID = qualify(peer, r.Agent.ID) },
	}.route(),
	Method[api.SpawnParams, api.Spawned]{
		Name: api.MethodSpawn, Timeout: api.WorktreeTimeout, Changes: true, Audited: true,
		Local:  (*Server).spawnAgent,
		Target: spawnTarget,
		Requires: func(p api.SpawnParams) api.Protocol {
			if p.Worktree != nil && p.Worktree.Create != nil && p.Worktree.Create.Start.Derive != nil {
				return api.Protocol{Major: 3, Minor: 17}
			}
			if p.Unique {
				return api.Protocol{Major: 3, Minor: 3}
			}
			return routed(p)
		},
		FromPeer: func(peer host.Name, r *api.Spawned) {
			r.Agent, r.Send = qualify(peer, r.Agent), qualify(peer, r.Send)
		},
	}.route(),
	Method[api.ForkParams, api.Spawned]{
		Name: api.MethodFork, Timeout: api.WorktreeTimeout, Changes: true, Audited: true,
		Local:    (*Server).fork,
		Target:   atAddress(func(p *api.ForkParams) *string { return &p.Agent }),
		Requires: func(api.ForkParams) api.Protocol { return api.Protocol{Major: 3, Minor: 12} },
		FromPeer: func(peer host.Name, r *api.Spawned) {
			r.Agent, r.Send = qualify(peer, r.Agent), qualify(peer, r.Send)
		},
	}.route(),
	Method[api.RestartParams, api.Restarted]{
		Name: api.MethodRestart, Timeout: api.RestartTimeout, Changes: true, Audited: true, AuditPeople: true,
		Local: (*Server).restartAgent,
	}.route(),
	Method[api.StoppedParams, api.Stopped]{
		Name:     api.MethodStopped,
		Local:    (*Server).stoppedAgents,
		Target:   onHost(func(p *api.StoppedParams) *string { return &p.Host }),
		Requires: func(api.StoppedParams) api.Protocol { return api.Protocol{Major: 3, Minor: 38} },
		FromPeer: func(peer host.Name, r *api.Stopped) {
			for index := range r.Agents {
				r.Agents[index].Host = string(peer)
			}
		},
	}.route(),
	Method[api.ResumeParams, api.Spawned]{
		Name: api.MethodResume, Timeout: api.WorktreeTimeout, Changes: true, Audited: true,
		Local:    (*Server).resumeAgent,
		Prepare:  (*Server).prepareResume,
		Target:   atAddress(func(p *api.ResumeParams) *string { return &p.Agent }),
		Requires: func(api.ResumeParams) api.Protocol { return api.Protocol{Major: 3, Minor: 38} },
		FromPeer: func(peer host.Name, r *api.Spawned) {
			r.Agent, r.Send = qualify(peer, r.Agent), qualify(peer, r.Send)
		},
	}.route(),
	Method[api.AgentKindsParams, api.AgentKinds]{
		Name: api.MethodAgentKinds, Optional: true,
		Local:    (*Server).agentKinds,
		Target:   onHost(func(p *api.AgentKindsParams) *string { return &p.Host }),
		Requires: func(api.AgentKindsParams) api.Protocol { return api.Protocol{Major: 3, Minor: 3} },
	}.route(),
	Method[api.AgentModelsParams, api.AgentModels]{
		Name: api.MethodAgentModels, Timeout: time.Minute,
		Local:  (*Server).agentModels,
		Target: onHost(func(p *api.AgentModelsParams) *string { return &p.Host }),
	}.route(),
	Method[api.AgentSkillsParams, api.AgentSkills]{
		Name: api.MethodAgentSkills, Timeout: 5 * time.Second,
		Local:    (*Server).agentSkills,
		Target:   skillTarget,
		Requires: func(api.AgentSkillsParams) api.Protocol { return api.Protocol{Major: 3, Minor: 16} },
	}.route(),
	Method[api.AuditFilter, []api.AuditEntry]{
		Name: api.MethodAuditQuery, Optional: true,
		Local: func(s *Server, ctx context.Context, filter api.AuditFilter) ([]api.AuditEntry, error) {
			return s.auditQuery(ctx, filterOf(filter))
		},
	}.route(),
	Method[api.FeedbackParams, struct{}]{
		Name:  api.MethodFeedbackSubmit,
		Local: done((*Server).submitFeedback),
	}.route(),
	Method[api.ToolIntentParams, struct{}]{
		Name:  api.MethodFeedbackIntent,
		Local: done((*Server).recordToolIntent),
	}.route(),
	Method[api.RepoListParams, api.Repos]{
		Name: api.MethodRepoList, Optional: true,
		Local:    (*Server).listRepos,
		Target:   onHost(func(p *api.RepoListParams) *string { return &p.Host }),
		Requires: routed[api.RepoListParams],
	}.route(),
	Method[api.RepoParams, api.Repo]{
		Name:     api.MethodRepoStatus,
		Local:    (*Server).repoStatus,
		Target:   onHost(func(p *api.RepoParams) *string { return &p.Host }),
		Requires: routed[api.RepoParams],
	}.route(),
	Method[api.RepoTrustParams, api.Repo]{
		Name: api.MethodRepoTrust, Changes: true, Audited: true,
		Local:    (*Server).trustRepo,
		Target:   onHost(func(p *api.RepoTrustParams) *string { return &p.Host }),
		Requires: routed[api.RepoTrustParams],
	}.route(),
	Method[api.RepoOpenParams, api.RepoOpened]{
		Name: api.MethodRepoOpen, Timeout: api.WorktreeTimeout, Changes: true, Audited: true,
		Local:    (*Server).openRepoSource,
		Target:   onHost(func(p *api.RepoOpenParams) *string { return &p.Host }),
		Requires: func(api.RepoOpenParams) api.Protocol { return api.Protocol{Major: 3, Minor: 17} },
		FromPeer: func(peer host.Name, r *api.RepoOpened) {
			r.Agent, r.Send = qualify(peer, r.Agent), qualify(peer, r.Send)
		},
	}.route(),
	Method[api.WorktreeListParams, api.Worktrees]{
		Name: api.MethodWorktreeList, Optional: true,
		Local:    (*Server).listWorktrees,
		Target:   onHost(func(p *api.WorktreeListParams) *string { return &p.Host }),
		Requires: routed[api.WorktreeListParams],
	}.route(),
	Method[api.WorktreeCreateParams, api.WorktreeCreated]{
		Name: api.MethodWorktreeCreate, Timeout: api.WorktreeTimeout, Changes: true, Audited: true,
		Local:  (*Server).createWorktree,
		Target: onHost(func(p *api.WorktreeCreateParams) *string { return &p.Host }),
		Requires: func(p api.WorktreeCreateParams) api.Protocol {
			if p.Start.Derive != nil {
				return api.Protocol{Major: 3, Minor: 17}
			}
			return routed(p)
		},
	}.route(),
	Method[api.WorktreeRemoveParams, api.WorktreeRemoved]{
		Name: api.MethodWorktreeRemove, Timeout: api.WorktreeTimeout, Changes: true, Audited: true,
		Local:    (*Server).removeWorktree,
		Target:   onHost(func(p *api.WorktreeRemoveParams) *string { return &p.Host }),
		Requires: routed[api.WorktreeRemoveParams],
	}.route(),
	Method[api.WorktreeMergeParams, api.WorktreeMerged]{
		Name: api.MethodWorktreeMerge, Timeout: api.WorktreeTimeout, Changes: true, Audited: true,
		Local:    (*Server).mergeWorktree,
		Target:   onHost(func(p *api.WorktreeMergeParams) *string { return &p.Host }),
		Requires: routed[api.WorktreeMergeParams],
	}.route(),
	Method[api.WorktreeAdoptParams, api.Worktrees]{
		Name: api.MethodWorktreeAdopt, Timeout: api.WorktreeTimeout, Changes: true, Audited: true,
		Local:    (*Server).adoptWorktrees,
		Target:   onHost(func(p *api.WorktreeAdoptParams) *string { return &p.Host }),
		Requires: routed[api.WorktreeAdoptParams],
	}.route(),
	Method[api.WorktreePruneParams, api.WorktreePruned]{
		Name: api.MethodWorktreePrune, Timeout: api.WorktreeTimeout, Changes: true, Audited: true,
		Local:    (*Server).pruneWorktrees,
		Target:   onHost(func(p *api.WorktreePruneParams) *string { return &p.Host }),
		Requires: routed[api.WorktreePruneParams],
	}.route(),
	// A setup is run by a terminal on the worktree's own host.
	Method[api.WorktreeSetupParams, api.WorktreeSetup]{
		Name: api.MethodWorktreeSetup, Timeout: time.Minute, Changes: true, Audited: true,
		Local: (*Server).setUpWorktree,
	}.route(),
	Method[api.WorktreeSetupDoneParams, struct{}]{
		Name: api.MethodWorktreeSetupDone, Changes: true, Audited: true,
		Local: done((*Server).finishSetup),
	}.route(),
	Method[api.AutomationAddParams, api.Automation]{
		Name: api.MethodAutomationAdd, Audited: true,
		Local:   (*Server).addAutomation,
		Prepare: (*Server).prepareAutomationAdd,
		Target:  onHost(func(p *api.AutomationAddParams) *string { return &p.Host }),
		ToPeer:  (*Server).automationToPeer,
		Requires: func(p api.AutomationAddParams) api.Protocol {
			if target := p.Automation.Target; target != nil && target.ContinueConversation {
				return api.Protocol{Major: 3, Minor: 38}
			}
			return api.AutomationProtocol
		},
	}.route(),
	Method[api.AutomationParams, struct{}]{
		Name: api.MethodAutomationRemove, Audited: true,
		Local:    done((*Server).removeAutomation),
		Target:   atAddress(func(p *api.AutomationParams) *string { return &p.Automation }),
		Requires: automationRoute[api.AutomationParams],
	}.route(),
	Method[api.AutomationSetParams, api.Automation]{
		Name: api.MethodAutomationSet, Audited: true,
		Local:    (*Server).setAutomation,
		Target:   atAddress(func(p *api.AutomationSetParams) *string { return &p.Automation }),
		Requires: automationRoute[api.AutomationSetParams],
	}.route(),
	Method[api.AutomationParams, api.AutomationRun]{
		Name: api.MethodAutomationRun, Audited: true,
		Local:    (*Server).runAutomation,
		Target:   atAddress(func(p *api.AutomationParams) *string { return &p.Automation }),
		Requires: automationRoute[api.AutomationParams],
	}.route(),
	Method[api.AutomationListParams, api.AutomationList]{
		// Each peer is asked in turn, within automationListTimeout.
		Name: api.MethodAutomationList, Optional: true, Timeout: time.Minute,
		Local: (*Server).listAutomations,
	}.route(),
	Method[api.AutomationRunsParams, api.AutomationRuns]{
		Name:     api.MethodAutomationRuns,
		Local:    (*Server).automationRuns,
		Target:   atAddress(func(p *api.AutomationRunsParams) *string { return &p.Automation }),
		Requires: automationRoute[api.AutomationRunsParams],
	}.route(),
	Method[api.RestoreRunParams, api.RestoreReport]{
		Name: api.MethodRestoreRun, Timeout: api.LifecycleTimeout, Changes: true, Audited: true,
		Local:    (*Server).restoreRun,
		Target:   onHost(func(p *api.RestoreRunParams) *string { return &p.Host }),
		Requires: api.RestoreRunParams.RequiredProtocol,
	}.route(),
	Method[api.RestoreDiscardParams, struct{}]{
		Name: api.MethodRestoreDiscard, Audited: true,
		Local:    done((*Server).restoreDiscard),
		Target:   onHost(func(p *api.RestoreDiscardParams) *string { return &p.Host }),
		Requires: func(api.RestoreDiscardParams) api.Protocol { return api.RestoreProtocol },
	}.route(),
	Method[api.HostCheckParams, api.HostCheck]{
		Name: api.MethodHostCheck, Optional: true, Timeout: time.Minute,
		Local: (*Server).checkHost,
	}.route(),
)

// automationRoute is the protocol a peer needs to take an automation call.
func automationRoute[P any](P) api.Protocol { return api.AutomationProtocol }

// namedRoute is a route and the method it answers.
type namedRoute struct {
	name string
	route
}

func routeTable(named ...namedRoute) map[string]route {
	table := make(map[string]route, len(named))
	for _, entry := range named {
		table[entry.name] = entry.route
	}
	return table
}
