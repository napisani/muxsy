package daemon

import (
	"context"
	"encoding/json"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/host"
	"github.com/napisani/muxsy/internal/plugins"
)

// routed is the protocol a peer needs to take a forwarded repo, worktree or
// spawn call: 3.0 daemons took none and read no "~" paths.
func routed[P any](P) api.Protocol { return api.Protocol{Major: 3, Minor: 1} }

// routes are every method the daemon serves but events.subscribe and
// pair.revoke, which answer with a follow-up on the connection.
var routes = routeTable(
	Method[struct{}, api.ConfigStatus]{
		Name: api.MethodConfigShow, Optional: true, Prepare: localConfig[struct{}],
		Local: func(s *Server, _ context.Context, _ struct{}) (api.ConfigStatus, error) {
			return s.deps.ConfigStatus()
		},
	}.route(),
	Method[struct{}, struct{}]{
		Name: api.MethodConfigValidate, Optional: true, Prepare: localConfig[struct{}],
		Local: done(func(s *Server, _ context.Context, _ struct{}) error {
			return s.deps.ValidateConfig()
		}),
	}.route(),
	Method[struct{}, api.ConfigStatus]{
		Name: api.MethodConfigReload, Optional: true, Audited: true, Prepare: localConfig[struct{}],
		Local: func(s *Server, _ context.Context, _ struct{}) (api.ConfigStatus, error) {
			if err := s.deps.ReloadConfig(); err != nil {
				return api.ConfigStatus{}, err
			}
			return s.deps.ConfigStatus()
		},
	}.route(),
	Method[struct{}, api.ConfigTypes]{
		Name: api.MethodConfigTypes, Optional: true, Prepare: localConfig[struct{}],
		Local: func(s *Server, _ context.Context, _ struct{}) (api.ConfigTypes, error) {
			return api.ConfigTypes{Lua: s.deps.ConfigTypes()}, nil
		},
	}.route(),
	Method[struct{}, api.Docs]{
		Name: api.MethodDocsList, Optional: true, Local: (*Server).listDocs,
	}.route(),
	Method[api.DocsReadParams, api.Doc]{
		Name: api.MethodDocsRead, Local: (*Server).readDoc,
	}.route(),
	Method[struct{}, api.SessionList]{
		Name: api.MethodSessionList, Optional: true,
		Local: func(s *Server, _ context.Context, _ struct{}) (api.SessionList, error) { return s.listSessions() },
	}.route(),
	Method[api.SessionSwitchParams, struct{}]{
		// A switch to another host may open an ssh connection and wait for
		// its multiplexer client to attach.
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
		Requires: func(p api.SessionSetParams) api.Protocol {
			if p.Setting == api.SettingLabel {
				return api.Protocol{Major: 4, Minor: 2}
			}
			return api.Protocol{}
		},
	}.route(),
	Method[api.SessionEnrichParams, api.SessionEnrichResult]{
		// A lookup may ask the forge several times.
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
	Method[api.PluginParams, api.PluginStatus]{
		Name: api.MethodWebPlugins, Local: (*Server).managePlugins, Optional: true,
	}.route(),
	Method[api.PluginCallParams, api.PluginAnswer]{
		Name: api.MethodPluginCall, Local: (*Server).callPlugin, Timeout: plugins.MaxTimeout + callTimeout,
		Audited: true, AuditPeople: true, Detail: func(p api.PluginCallParams, _ api.PluginAnswer) string { return p.Plugin + "." + p.Operation },
	}.route(),
	Method[struct{}, api.PluginTools]{
		Name: api.MethodPluginTools, Local: (*Server).pluginTools, Optional: true,
	}.route(),
	Method[api.PluginToolParams, api.PluginAnswer]{
		Name: api.MethodPluginTool, Local: (*Server).callPluginTool, Timeout: plugins.MaxTimeout + callTimeout,
		Audited: true, Detail: func(p api.PluginToolParams, _ api.PluginAnswer) string { return p.Tool },
	}.route(),
	Method[api.PluginReportParams, struct{}]{
		Name: api.MethodPluginReport, Local: done((*Server).reportPlugin),
	}.route(),
	Method[api.PluginNewParams, api.PluginNew]{
		Name: api.MethodPluginNew, Local: (*Server).newPlugin, Audited: true, AuditPeople: true,
		Detail: func(_ api.PluginNewParams, made api.PluginNew) string { return made.Dir },
	}.route(),
	Method[api.WidgetOpenParams, api.WidgetRef]{
		Name: api.MethodWidgetOpen, Local: (*Server).openWidget, Audited: true, AuditPeople: true,
		Detail: func(_ api.WidgetOpenParams, ref api.WidgetRef) string { return widgetDetail(ref) },
	}.route(),
	Method[api.WidgetUseParams, api.WidgetRef]{
		Name: api.MethodWidgetUse, Local: (*Server).useWidget, Audited: true, AuditPeople: true,
		Detail: func(_ api.WidgetUseParams, ref api.WidgetRef) string { return widgetDetail(ref) },
	}.route(),
	Method[api.WidgetListParams, api.WidgetList]{
		Name: api.MethodWidgetList, Local: (*Server).listWidgets,
		Target:   onHost(func(p *api.WidgetListParams) *string { return &p.Host }),
		Requires: func(api.WidgetListParams) api.Protocol { return api.Protocol{Major: 3, Minor: 41} },
	}.route(),
	Method[api.WidgetMergeParams, api.WidgetState]{
		Name: api.MethodWidgetMerge, Local: (*Server).mergeWidgetState, Audited: true,
		Detail: func(p api.WidgetMergeParams, _ api.WidgetState) string { return widgetDetail(api.WidgetRef{ID: p.ID}) },
	}.route(),
	Method[api.WidgetRef, api.WidgetRef]{
		Name: api.MethodWidgetPin, Local: (*Server).pinWidget, Audited: true, AuditPeople: true,
		Detail: func(p api.WidgetRef, _ api.WidgetRef) string { return widgetDetail(p) },
	}.route(),
	Method[api.WidgetPinnedParams, api.WidgetList]{
		Name: api.MethodWidgetPinned, Optional: true, Local: (*Server).pinnedWidgets,
		Target: onHost(func(p *api.WidgetPinnedParams) *string { return &p.Host }),
	}.route(),
	Method[api.WidgetRef, struct{}]{
		Name: api.MethodWidgetUnpin, Local: done((*Server).unpinWidget), Audited: true, AuditPeople: true,
		Detail: func(p api.WidgetRef, _ struct{}) string { return widgetDetail(p) },
	}.route(),
	Method[api.WidgetFramesParams, api.WidgetFrames]{
		Name: api.MethodWidgetFrames, Local: (*Server).widgetFrames,
	}.route(),
	Method[api.WidgetRunParams, api.WidgetRan]{
		Name: api.MethodWidgetRun, Local: (*Server).runInWidget, Timeout: runWaitLimit + callTimeout, Audited: true,
		Detail: func(p api.WidgetRunParams, _ api.WidgetRan) string { return widgetDetail(api.WidgetRef{ID: p.ID}) },
	}.route(),
	Method[api.WidgetAttendParams, api.WidgetAttention]{
		Name: api.MethodWidgetAttend, Local: (*Server).attendWidget, Timeout: frameHold + callTimeout,
		Target: onHost(func(p *api.WidgetAttendParams) *string { return &p.Host }),
	}.route(),
	Method[api.WidgetAnswerParams, struct{}]{
		Name: api.MethodWidgetAnswer, Local: done((*Server).answerWidget),
		Target: onHost(func(p *api.WidgetAnswerParams) *string { return &p.Host }),
	}.route(),
	Method[api.WidgetStateParams, api.WidgetState]{
		Name: api.MethodWidgetState, Local: (*Server).setWidgetState, Audited: true, AuditPeople: true,
		Detail:   func(p api.WidgetStateParams, _ api.WidgetState) string { return widgetDetail(p.WidgetRef) },
		Target:   onHost(func(p *api.WidgetStateParams) *string { return &p.Host }),
		Requires: func(api.WidgetStateParams) api.Protocol { return api.Protocol{Major: 3, Minor: 41} },
	}.route(),
	Method[api.WidgetRef, api.WidgetTemplate]{
		Name: api.MethodWidgetSave, Local: (*Server).saveWidget, Audited: true, AuditPeople: true,
		Detail: func(p api.WidgetRef, _ api.WidgetTemplate) string { return widgetDetail(p) },
	}.route(),
	Method[api.WidgetRemoveParams, struct{}]{
		Name: api.MethodWidgetRemove, Local: done((*Server).removeWidget), Audited: true, AuditPeople: true,
		Detail: func(p api.WidgetRemoveParams, _ struct{}) string { return widgetDetail(p.WidgetRef) },
	}.route(),
	Method[api.WidgetLibraryEntry, struct{}]{
		Name: api.MethodWidgetLibraryRemove, Local: done((*Server).removeLibraryWidget), Audited: true, AuditPeople: true,
	}.route(),
	Method[struct{}, api.WidgetTemplates]{
		Name: api.MethodWidgetTemplates, Local: (*Server).widgetTemplates, Optional: true,
	}.route(),
	Method[api.WidgetReadParams, api.WidgetList]{
		Name: api.MethodWidgetRead, Local: (*Server).readWidgets,
	}.route(),
	Method[api.WidgetReportParams, struct{}]{
		Name: api.MethodWidgetReport, Local: done((*Server).reportWidget),
		Target:   onHost(func(p *api.WidgetReportParams) *string { return &p.Host }),
		Requires: func(api.WidgetReportParams) api.Protocol { return api.Protocol{Major: 3, Minor: 45} },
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
	Method[api.SessionCheckoutParams, api.SessionCheckoutResult]{
		Name:  api.MethodSessionCheckout,
		Local: (*Server).sessionCheckout,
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
		// A wake launches an agent as a resume does, so it needs a launch's time.
		Name: api.MethodSend, Timeout: api.WorktreeTimeout, Audited: true,
		Local:   (*Server).send,
		Prepare: (*Server).prepareSend,
		Target:  atAddress(func(p *api.SendParams) *string { return &p.Agent }),
		Requires: func(p api.SendParams) api.Protocol {
			switch {
			case p.Widget != "":
				return api.Protocol{Major: 3, Minor: 45}
			case p.Wake || isIdentity(p.Agent):
				return api.Protocol{Major: 3, Minor: 39}
			}
			return routed(p)
		},
		FromPeer: sendFromPeer,
	}.route(),
	Method[api.SendStatusParams, api.Send]{
		Name:     api.MethodSendStatus,
		Local:    (*Server).sendStatus,
		Target:   atAddress(func(p *api.SendStatusParams) *string { return &p.Send }),
		FromPeer: sendFromPeer,
	}.route(),
	Method[api.QueueParams, api.Queue]{
		Name:     api.MethodQueue,
		Local:    (*Server).queue,
		Target:   atAddress(func(p *api.QueueParams) *string { return &p.Agent }),
		Requires: func(api.QueueParams) api.Protocol { return api.Protocol{Major: 3, Minor: 45} },
		FromPeer: func(peer host.Name, r *api.Queue) {
			for i := range r.Sends {
				sendFromPeer(peer, &r.Sends[i])
			}
		},
	}.route(),
	Method[api.UnsendParams, api.Send]{
		Name: api.MethodUnsend, Audited: true, AuditPeople: true,
		Local:    (*Server).unsend,
		Prepare:  (*Server).prepareUnsend,
		Target:   atAddress(func(p *api.UnsendParams) *string { return &p.Send }),
		Requires: func(api.UnsendParams) api.Protocol { return api.Protocol{Major: 3, Minor: 45} },
		FromPeer: sendFromPeer,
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
	Method[api.HistoryParams, api.History]{
		Name: api.MethodHistory, Audited: true,
		Local:    (*Server).history,
		Target:   atAddress(func(p *api.HistoryParams) *string { return &p.Agent }),
		Requires: func(api.HistoryParams) api.Protocol { return api.Protocol{Major: 5, Minor: 1} },
		FromPeer: historyFromPeer,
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
		Local: (*Server).spawnAgent,
		Prepare: func(s *Server, ctx context.Context, p *api.SpawnParams) error {
			p.Labels = s.inheritLabels(ctx, p.Labels)
			return nil
		},
		Target: spawnTarget,
		Requires: func(p api.SpawnParams) api.Protocol {
			if len(p.Labels) > 0 {
				return api.Protocol{Major: 3, Minor: 39}
			}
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
		Local: (*Server).fork,
		Prepare: func(s *Server, ctx context.Context, p *api.ForkParams) error {
			p.Labels = s.inheritLabels(ctx, p.Labels)
			return nil
		},
		Target: atAddress(func(p *api.ForkParams) *string { return &p.Agent }),
		Requires: func(p api.ForkParams) api.Protocol {
			if p.AgentTuning != (api.AgentTuning{}) {
				return api.Protocol{Major: 3, Minor: 48}
			}
			if len(p.Labels) > 0 {
				return api.Protocol{Major: 3, Minor: 39}
			}
			return api.Protocol{Major: 3, Minor: 12}
		},
		FromPeer: func(peer host.Name, r *api.Spawned) {
			r.Agent, r.Send = qualify(peer, r.Agent), qualify(peer, r.Send)
		},
	}.route(),
	Method[api.RestartParams, api.Restarted]{
		Name: api.MethodRestart, Timeout: api.RestartTimeout, Changes: true, Audited: true, AuditPeople: true,
		Local: (*Server).restartAgent,
	}.route(),
	Method[api.StoppedParams, api.Stopped]{
		Name:   api.MethodStopped,
		Local:  (*Server).stoppedAgents,
		Target: onHost(func(p *api.StoppedParams) *string { return &p.Host }),
		Requires: func(p api.StoppedParams) api.Protocol {
			if p.Select != nil {
				return api.Protocol{Major: 3, Minor: 39}
			}
			return api.Protocol{Major: 3, Minor: 38}
		},
		ToPeer: func(_ *Server, peer host.Name, p *api.StoppedParams) {
			if p.Select != nil {
				translated := p.Select.To(string(peer))
				p.Select = &translated
			}
		},
		FromPeer: func(peer host.Name, r *api.Stopped) {
			for index := range r.Agents {
				r.Agents[index].Host = string(peer)
				r.Agents[index].Initiator = r.Agents[index].Initiator.RelayedFrom(string(peer))
			}
		},
	}.route(),
	Method[api.ResumeParams, api.Spawned]{
		Name: api.MethodResume, Timeout: api.WorktreeTimeout, Changes: true, Audited: true,
		Local:  (*Server).resumeAgent,
		Target: atAddress(func(p *api.ResumeParams) *string { return &p.Agent }),
		Requires: func(p api.ResumeParams) api.Protocol {
			if p.AgentTuning != (api.AgentTuning{}) {
				return api.Protocol{Major: 3, Minor: 48}
			}
			return api.Protocol{Major: 3, Minor: 38}
		},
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
			if p.Automation.Expect != "" {
				return api.AutomationWorkProtocol
			}
			if p.Automation.CloseAfter != "" {
				return api.CloseAfterProtocol
			}
			if target := p.Automation.Target; target != nil && target.ContinueConversation {
				return api.Protocol{Major: 3, Minor: 38}
			}
			return api.AutomationProtocol
		},
	}.route(),
	Method[api.AutomationUpdateParams, api.Automation]{
		Name: api.MethodAutomationUpdate, Audited: true,
		Local: (*Server).updateAutomation, Prepare: (*Server).prepareAutomationUpdate,
		Target:   atAddress(func(p *api.AutomationUpdateParams) *string { return &p.Automation }),
		ToPeer:   (*Server).updateAutomationToPeer,
		Requires: func(api.AutomationUpdateParams) api.Protocol { return api.AutomationWorkProtocol },
	}.route(),
	Method[api.AutomationReportParams, api.AutomationReport]{
		Name: api.MethodAutomationReport, Audited: true, Local: (*Server).reportAutomation,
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
		Name:   api.MethodAutomationRuns,
		Local:  (*Server).automationRuns,
		Target: atAddress(func(p *api.AutomationRunsParams) *string { return &p.Automation }),
		Requires: func(p api.AutomationRunsParams) api.Protocol {
			if p.View != "" {
				return api.AutomationWorkProtocol
			}
			return api.AutomationProtocol
		},
	}.route(),
	Method[api.RestoreRunParams, api.RestoreReport]{
		Name: api.MethodRestoreRun, Timeout: api.LifecycleTimeout, Changes: true, Audited: true,
		Local: (*Server).restoreRun,
		Prepare: func(s *Server, ctx context.Context, p *api.RestoreRunParams) error {
			return s.checkRestoreCaller(ctx, p.From)
		},
		Target:   onHost(func(p *api.RestoreRunParams) *string { return &p.Host }),
		Requires: api.RestoreRunParams.RequiredProtocol,
	}.route(),
	Method[api.RestoreDiscardParams, struct{}]{
		Name: api.MethodRestoreDiscard, Audited: true,
		Local: done((*Server).restoreDiscard),
		Prepare: func(s *Server, ctx context.Context, p *api.RestoreDiscardParams) error {
			return s.checkRestoreCaller(ctx, p.From)
		},
		Target:   onHost(func(p *api.RestoreDiscardParams) *string { return &p.Host }),
		Requires: func(api.RestoreDiscardParams) api.Protocol { return api.RestoreProtocol },
	}.route(),
	Method[api.MeshStatusParams, api.MeshStatus]{
		Name: api.MethodMeshStatus, Optional: true, Timeout: time.Minute, Prepare: localConfig[api.MeshStatusParams],
		Local: func(s *Server, ctx context.Context, p api.MeshStatusParams) (api.MeshStatus, error) {
			return s.deps.MeshStatus(ctx, p)
		},
	}.route(),
	Method[api.HostCheckParams, api.HostCheck]{
		Name: api.MethodHostCheck, Optional: true, Timeout: time.Minute,
		Local: (*Server).checkHost,
	}.route(),
)

func localConfig[P any](s *Server, ctx context.Context, _ *P) error {
	if _, network := ctx.Value(connectionKey{}).(int); network {
		return &api.Error{Code: api.CodeForbidden, Message: "configuration requires the local socket"}
	}
	if s.deps.ConfigStatus == nil {
		return &api.Error{Code: api.CodeUnsupported, Message: "no config engine"}
	}
	return nil
}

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
