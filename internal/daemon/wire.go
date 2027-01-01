package daemon

import (
	"cmp"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/napisani/muxsy/internal/enrich"
	"github.com/napisani/muxsy/internal/facets"
	"github.com/napisani/muxsy/internal/hook"
	"github.com/napisani/muxsy/internal/repoconfig"
	"github.com/napisani/muxsy/internal/store"
	"github.com/napisani/muxsy/internal/vcs"
	"github.com/napisani/muxsy/internal/worktrees"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/agentdocs"
	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/delivery"
	"github.com/napisani/muxsy/internal/audit"
	"github.com/napisani/muxsy/internal/auth"
	"github.com/napisani/muxsy/internal/automations"
	"github.com/napisani/muxsy/internal/comparison"
	"github.com/napisani/muxsy/internal/forge"
	"github.com/napisani/muxsy/internal/host"
	"github.com/napisani/muxsy/internal/lifecycle"
	"github.com/napisani/muxsy/internal/metadata"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/plugins"
	"github.com/napisani/muxsy/internal/relay"
	"github.com/napisani/muxsy/internal/restore"
	"github.com/napisani/muxsy/internal/snapshot"
	"github.com/napisani/muxsy/internal/spawn"
)

// The daemon's own types become the API's here, so a change inside the
// daemon reaches clients only where these functions say.

func wireList(current snapshot.Snapshot) api.SessionList {
	list := api.SessionList{All: make([]api.Session, len(current.All)), Categories: current.Categories, Facets: facets.Definitions(current.Categories)}
	for index, session := range current.All {
		list.All[index] = wireSession(session)
	}
	for _, state := range current.HostStates {
		list.HostStates = append(list.HostStates, api.HostState{Name: string(state.Name), Freshness: api.Freshness(state.Freshness), ScannedAt: state.ScannedAt, Err: state.Err})
	}
	return list
}

func wireSession(session snapshot.Session) api.Session {
	wired := api.Session{
		Host: string(session.Host), Instance: string(session.Instance), ShortID: session.ShortID, ID: session.ID, Name: session.Name,
		LastAttached: session.LastAttached, Category: session.Category, Alert: session.Alert, Metadata: wireMetadata(session.Metadata),
		Freshness: api.Freshness(session.Freshness), Hidden: session.Hidden, ScannedAt: session.ScannedAt, Labels: session.Labels,
	}
	wired.Facets = facets.Session(wired)
	for _, window := range session.Windows {
		panes := make([]api.Pane, len(window.Panes))
		for index, pane := range window.Panes {
			panes[index] = api.Pane{ID: pane.ID, Active: pane.Active, Dead: pane.Dead, Dir: pane.Dir, Program: pane.Program, Rect: wireRect(pane.Rect)}
		}
		wired.Windows = append(wired.Windows, api.Window{
			ID: window.ID, Index: window.Index, Name: window.Name, Active: window.Active, Panes: panes,
			Size: wireSize(window.Size), Layout: wireLayout(window.Layout),
		})
	}
	return wired
}

func (s *Server) wireFailures(sessions []api.Session) {
	if _, ok := s.deps.Backend.(mux.PaneRecovery); !ok {
		return
	}
	for _, session := range sessions {
		for _, window := range session.Windows {
			for i, pane := range window.Panes {
				if !pane.Dead {
					continue
				}
				run, ok := s.deps.Agents.OnPane(mux.PaneID(pane.ID))
				if !ok || run.State != agents.Exited || run.Plan == nil {
					continue
				}
				retry := s.canRetry(run.Plan)
				_, unsent := s.unsentPrompt(run)
				window.Panes[i].Failure = &api.LaunchFailure{
					Run: run.Launch, Kind: string(run.Kind), Startup: run.Session == "" && run.Starts == 0,
					Retry: retry, Resend: retry && unsent,
				}
			}
		}
	}
}

func wireMetadata(found metadata.Result) api.Metadata {
	return api.Metadata{Project: found.Project, Line: found.Line, Review: wireLineReview(found.Review), Work: api.Work(found.Work)}
}

func metadataOf(found api.Metadata) metadata.Result {
	return metadata.Result{Project: found.Project, Line: found.Line, Review: reviewOf(found.Review), Work: vcs.Standing(found.Work)}
}

func wireLineReview(found forge.Review) api.LineReview {
	return api.LineReview{
		ID: found.ID, Label: found.Label, Noun: found.Noun, Title: found.Title, URL: found.URL,
		State: api.ReviewState(found.State), Base: found.Base, Verdict: api.Verdict(found.Verdict),
		Checks: api.Checks(found.Checks), Failing: found.Failing, Comments: found.Comments, Stack: wireStack(found.Stack),
	}
}

func reviewOf(found api.LineReview) forge.Review {
	return forge.Review{
		ID: found.ID, Label: found.Label, Noun: found.Noun, Title: found.Title, URL: found.URL,
		State: forge.State(found.State), Base: found.Base, Verdict: forge.Verdict(found.Verdict),
		Checks: forge.Checks(found.Checks), Failing: found.Failing, Comments: found.Comments, Stack: stackOf(found.Stack),
	}
}

func wireStack(found *forge.Stack) *api.ReviewStack {
	if found == nil {
		return nil
	}
	return &api.ReviewStack{
		Position: found.Position, Total: found.Total, Root: found.Root, Below: api.ReviewLink(found.Below), Above: api.ReviewLink(found.Above),
	}
}

func stackOf(found *api.ReviewStack) *forge.Stack {
	if found == nil {
		return nil
	}
	return &forge.Stack{
		Position: found.Position, Total: found.Total, Root: found.Root, Below: forge.Link(found.Below), Above: forge.Link(found.Above),
	}
}

func (s *Server) wireAgents(tracked []agents.Agent, now time.Time) []api.Agent {
	var queued map[string]time.Time
	if s.deps.Deliverer != nil && len(tracked) > 0 {
		queued = s.deps.Deliverer.QueuedSince()
	}
	var wired []api.Agent
	for _, agent := range tracked {
		attention := agent.Attention(now)
		features := api.AgentFeatures(agents.FeaturesOf(s.deps.AgentPrograms[agent.Kind]))
		wired = append(wired, api.Agent{
			ID: agent.ID, Identity: agent.Identity, Host: string(agent.Host), Kind: string(agent.Kind), Session: agent.Session, Pane: string(agent.Pane), PID: agent.PID,
			Initiator: wireInitiator(agent.Initiator), Labels: maps.Clone(agent.Labels),
			Features: &features, Resources: wireResources(agent.Resources),
			Activity: api.AgentActivity{
				TurnStarted: agent.Activity.TurnStarted, LastStarted: agent.Activity.LastStarted, LastEnded: agent.Activity.LastEnded,
				LastActivity: agent.Activity.LastActivity, LastTool: snapshot.Printable(agent.Activity.LastTool), ToolAt: agent.Activity.ToolAt,
				QueuedSince: queued[agent.ID],
			},
			Model: agent.Selection.Model, Effort: string(agent.Selection.Effort), SelectionSince: agent.SelectionSince,
			State: api.AgentState(agent.State), Outcome: api.AgentOutcome(agent.Outcome), Source: string(agent.Source), Since: agent.Since, Restored: agent.Restored,
			Attention: &api.Attention{
				Status: api.AttentionStatus(attention.Status), Reason: api.AttentionReason(attention.Reason), ReturnedAt: attention.ReturnedAt,
				SeenAt: attention.SeenAt, SettledAt: attention.SettledAt, SnoozedUntil: attention.SnoozedUntil, Pinned: attention.Pinned,
			},
		})
		wired[len(wired)-1].Facets = facets.Agent(wired[len(wired)-1])
	}
	return wired
}

func wireResources(r agents.Resources) api.AgentResources {
	out := api.AgentResources{CompactedAt: r.CompactedAt, Failure: snapshot.Printable(r.Failure)}
	if r.Window > 0 && !r.ContextAt.IsZero() {
		out.Context = &api.ContextEstimate{At: r.ContextAt, Window: r.Window, Used: r.Used}
	}
	if !r.RequestAt.IsZero() && (r.Timed || r.Usage != (agents.Tokens{})) {
		out.Request = &api.RequestSample{At: r.RequestAt}
		if r.Timed {
			out.Request.DurationMS = &r.DurationMS
		}
		if r.Usage != (agents.Tokens{}) {
			u := api.TokenUsage(r.Usage)
			out.Request.Usage = &u
		}
	}
	return out
}

func wireSend(send delivery.Send) api.Send {
	return api.Send{
		ID: send.ID, Agent: send.Agent, Pane: string(send.Pane), Kind: string(send.Kind), Text: send.Text,
		State: string(send.State), Reason: send.Reason, From: send.From, Message: cmp.Or(send.Message, send.Text),
		Via: send.Via, Widget: send.Widget, Automation: send.Cause, Created: send.Created, Updated: send.Updated,
		Dismissible: send.State == delivery.Indeterminate && !send.Dismissed,
	}
}

func wireSender(sender *delivery.Sender) *api.Sender {
	if sender == nil {
		return nil
	}
	return &api.Sender{ID: sender.ID, Kind: sender.Kind, Session: sender.Session, Host: sender.Host, Identity: sender.Identity}
}

func senderOf(sender *api.Sender) *delivery.Sender {
	if sender == nil {
		return nil
	}
	return &delivery.Sender{ID: sender.ID, Kind: sender.Kind, Session: sender.Session, Host: sender.Host, Identity: sender.Identity}
}

func wireCreated(created lifecycle.Created) api.Created {
	return api.Created{ID: created.ID, Name: created.Name, Warnings: created.Warnings}
}

func wireRemoved(removed lifecycle.Removed) api.Removed {
	return api.Removed{
		Ref: wireRef(removed.Ref), Current: wireList(removed.Current), Refreshed: removed.Refreshed,
		Warnings: removed.Warnings, Failure: removed.Failure,
	}
}

func wirePairings(pairings []auth.Pairing) []api.Pairing {
	wired := make([]api.Pairing, len(pairings))
	for index, pairing := range pairings {
		wired[index] = api.Pairing{ID: pairing.ID, Label: pairing.Label, Kind: pairing.Kind, Created: pairing.Created}
	}
	return wired
}

func wireRef(ref host.Ref) api.SessionRef { return api.SessionRef{Host: string(ref.Host), ID: ref.ID} }

func refOf(ref api.SessionRef) host.Ref { return host.Ref{Host: host.Name(ref.Host), ID: ref.ID} }

func wireSpawned(result spawn.Result) api.Spawned {
	return api.Spawned{
		Agent: result.Agent, Session: string(result.Session), SessionName: result.SessionName, Pane: string(result.Pane), Dir: result.Dir,
		Worktree: result.Worktree, Send: result.Send, Warnings: result.Warnings,
	}
}

func wireAudit(entries []audit.Entry) []api.AuditEntry {
	wired := make([]api.AuditEntry, len(entries))
	for index, entry := range entries {
		wired[index] = api.AuditEntry{
			Time: entry.Time, Agent: entry.Agent, Kind: entry.Kind, Pane: entry.Pane,
			Action: entry.Action, Target: entry.Target, Detail: entry.Detail, Error: entry.Error,
		}
	}
	return wired
}

func filterOf(filter api.AuditFilter) audit.Filter {
	return audit.Filter{Agent: filter.Agent, Action: filter.Action, Since: filter.Since, Limit: filter.Limit}
}

func wireCheckout(state vcs.State) api.Checkout {
	return api.Checkout{
		RemoteURL: state.RemoteURL, Line: state.Line, UpstreamRemote: state.UpstreamRemote,
		UpstreamLine: state.UpstreamLine, UpstreamRef: state.UpstreamRef, DefaultLine: state.DefaultLine,
	}
}

func checkoutOf(state api.Checkout) vcs.State {
	return vcs.State{
		RemoteURL: state.RemoteURL, Line: state.Line, UpstreamRemote: state.UpstreamRemote,
		UpstreamLine: state.UpstreamLine, UpstreamRef: state.UpstreamRef, DefaultLine: state.DefaultLine,
	}
}

func wireReview(review comparison.Review, host, selection, handle string) api.Review {
	versions := review.Versions()
	result := api.Review{
		Handle: handle, Key: review.Key(host, selection), Comparison: selection,
		Before: versions.Base.Version, After: versions.After, Live: versions.Live,
	}
	if published := review.Published(); published.ID != "" {
		wired := api.Published(published)
		result.Published = &wired
	}
	return result
}

// wireError encodes err for a response, keeping the kinds a client acts on.
func wireError(err error) *api.Error {
	var rpcErr *api.Error
	var unsupported mux.ErrUnsupported
	switch {
	case errors.As(err, &rpcErr):
		return rpcErr
	case errors.As(err, &unsupported):
		return &api.Error{Code: api.CodeUnsupported, Message: err.Error()}
	case errors.Is(err, restore.ErrNoSnapshot):
		return &api.Error{Code: api.CodeNoSnapshot, Message: err.Error()}
	case errors.Is(err, mux.ErrSessionGone):
		return &api.Error{Code: api.CodeSessionGone, Message: err.Error()}
	case errors.Is(err, mux.ErrNoClient):
		return &api.Error{Code: api.CodeNoClient, Message: err.Error()}
	case errors.Is(err, relay.ErrUnknownHost):
		return &api.Error{Code: api.CodeUnknownHost, Message: err.Error()}
	case errors.Is(err, relay.ErrUnreachable):
		return &api.Error{Code: api.CodeUnreachable, Message: err.Error()}
	case errors.Is(err, agents.ErrCannotTune):
		return &api.Error{Code: api.CodeInvalidParams, Message: err.Error()}
	}
	if worktreeErr := wireWorktreeError(err); worktreeErr != nil {
		return worktreeErr
	}
	return &api.Error{Code: api.CodeInternal, Message: err.Error()}
}

// wireWorktreeError is a worktree pipeline's error with its code, or nil.
func wireWorktreeError(err error) *api.Error {
	var (
		untrusted *worktrees.UntrustedError
		exists    *worktrees.ExistsError
		kept      *worktrees.KeptError
		conflict  *worktrees.ConflictError
		invalid   *worktrees.InvalidConfigError
		veto      *hook.VetoError
	)
	switch {
	case errors.As(err, &untrusted):
		return &api.Error{Code: api.CodeUntrusted, Message: err.Error()}
	case errors.As(err, &exists), errors.Is(err, vcs.ErrLineExists):
		return &api.Error{Code: api.CodeExists, Message: err.Error()}
	case errors.As(err, &kept):
		return &api.Error{Code: api.CodeKept, Message: err.Error()}
	case errors.As(err, &conflict):
		data, _ := json.Marshal(api.ConflictData{Files: conflict.Files, ResolveIn: conflict.ResolveIn})
		return &api.Error{Code: api.CodeConflict, Message: err.Error(), Data: data}
	case errors.As(err, &invalid), errors.As(err, &veto),
		errors.Is(err, worktrees.ErrNotFound), errors.Is(err, worktrees.ErrMainCheckout), errors.Is(err, worktrees.ErrSupplied),
		errors.Is(err, worktrees.ErrNoLine), errors.Is(err, worktrees.ErrNeedsMessage),
		errors.Is(err, worktrees.ErrBadSource), errors.Is(err, worktrees.ErrMergeTargetNeeded), errors.Is(err, vcs.ErrNotARepo):
		return &api.Error{Code: api.CodeInvalidParams, Message: err.Error()}
	}
	return nil
}

func wireRepo(repo worktrees.Repo, previous string) api.Repo {
	wired := api.Repo{
		Name: repo.Name, Root: repo.Root, VCS: string(repo.VCS),
		RemoteURL: repo.Identity.RemoteURL, DefaultLine: repo.Identity.DefaultLine, ReviewNoun: repo.ReviewNoun,
		Config: api.RepoConfig{
			State: string(repo.Config.Kind), Path: repo.Config.Path, Hash: repo.Config.Hash,
			Problem: repo.Config.Problem, Content: repo.Config.Content, Previous: previous,
		},
	}
	if cfg := repo.Config.Config; cfg != nil {
		wired.Config.Base = cfg.Worktree.Base
		wired.Config.Setup, wired.Config.Teardown = cfg.Setup.Commands, cfg.Teardown.Commands
		wired.Config.Copy, wired.Config.Symlink = cfg.Files.Copy, cfg.Files.Symlink
		wired.Config.Profiles = slices.Sorted(maps.Keys(cfg.Profiles))
		wired.Config.Layout = cfg.HasLayout()
	}
	return wired
}

func wireWorktrees(entries []worktrees.Entry) api.Worktrees {
	listed := api.Worktrees{Worktrees: []api.Worktree{}}
	for _, entry := range entries {
		listed.Worktrees = append(listed.Worktrees, wireWorktree(entry))
	}
	return listed
}

func wireWorktree(entry worktrees.Entry) api.Worktree {
	wired := api.Worktree{
		Repo: entry.Repo, RepoRoot: entry.RepoRoot, Name: entry.Name, Path: entry.Path, Line: entry.Line, Base: entry.Base,
		Origin: string(entry.Origin), Profile: entry.Profile, State: string(entry.State), Reason: entry.Reason,
	}
	for _, session := range entry.Sessions {
		wired.Sessions = append(wired.Sessions, string(session))
	}
	return wired
}

func wireWorktreeCreated(created worktrees.Created) api.WorktreeCreated {
	return api.WorktreeCreated{
		Worktree: wireWorktree(created.Entry), Session: string(created.Session), SessionName: created.SessionName,
		Agent: created.Agent, Send: created.Send, Reused: created.Reused, Warnings: created.Warnings,
	}
}

func wireRemovedWorktree(removed worktrees.RemoveResult) api.WorktreeRemoved {
	wired := api.WorktreeRemoved{Path: removed.Path, Line: string(removed.Line), Warnings: removed.Warnings}
	for _, session := range removed.ClosedSessions {
		wired.ClosedSessions = append(wired.ClosedSessions, string(session))
	}
	return wired
}

func wireMerged(merged worktrees.Merged) api.WorktreeMerged {
	wired := api.WorktreeMerged{Path: merged.Path, Into: merged.Into, Commit: merged.Commit, Warnings: merged.Warnings}
	if merged.Removed != nil {
		removed := wireRemovedWorktree(*merged.Removed)
		wired.Removed = &removed
	}
	return wired
}

func mergeRequestOf(params api.WorktreeMergeParams) worktrees.MergeRequest {
	return worktrees.MergeRequest{
		Ref: params.Worktree, Into: params.Into, Strategy: repoconfig.Strategy(params.Strategy),
		Message: params.Message, Keep: params.Keep, NoChecks: params.NoChecks,
	}
}

// startOf is the one Start a wire Start sets.
func startOf(start api.Start) (vcs.Start, string, error) {
	var starts []vcs.Start
	review := ""
	if start.New != nil {
		starts = append(starts, vcs.Start{Kind: vcs.StartNew, Line: start.New.Line, From: start.New.From})
	}
	if start.Derive != nil {
		starts = append(starts, vcs.Start{Kind: vcs.StartNew, Line: start.Derive.Line})
	}
	if start.Existing != nil {
		starts = append(starts, vcs.Start{Kind: vcs.StartExisting, Line: start.Existing.Line})
	}
	if start.Remote != nil {
		starts = append(starts, vcs.Start{Kind: vcs.StartRemote, Line: start.Remote.Line, Remote: start.Remote.Remote})
	}
	if start.Review != nil {
		if review = strings.TrimSpace(start.Review.Review); review == "" {
			return vcs.Start{}, "", errors.New("start.review names no review")
		}
		starts = append(starts, vcs.Start{Kind: vcs.StartHead, Line: start.Review.Line})
	}
	if len(starts) != 1 {
		return vcs.Start{}, "", errors.New("a worktree's start sets exactly one of new, derive, existing, remote and review")
	}
	if starts[0].Kind != vcs.StartHead && starts[0].Line == "" {
		return vcs.Start{}, "", errors.New("a worktree's start needs a line")
	}
	return starts[0], review, nil
}

func createRequestOf(dir string, create api.CreateWorktree) (worktrees.CreateRequest, error) {
	start, review, err := startOf(create.Start)
	if err != nil {
		return worktrees.CreateRequest{}, err
	}
	var derive *api.CheckoutSource
	if create.Start.Derive != nil {
		if create.OpenIfExists {
			return worktrees.CreateRequest{}, errors.New("a derived branch must be new; omit open_if_exists")
		}
		derive = &create.Start.Derive.Source
	}
	return worktrees.CreateRequest{
		Dir: dir, Name: create.Name, Start: start, Derive: derive, Review: review, Profile: create.Profile,
		OpenIfExists: create.OpenIfExists, SkipFiles: create.NoFiles, SkipSetup: create.NoSetup,
	}, nil
}

func targetOf(target api.WorktreeTarget) (spawn.Target, error) {
	if (target.Create == nil) == (target.Existing == "") {
		return spawn.Target{}, errors.New("a worktree target sets create or existing, not both")
	}
	if target.Create == nil {
		return spawn.Target{Existing: target.Existing}, nil
	}
	request, err := createRequestOf("", *target.Create)
	if err != nil {
		return spawn.Target{}, err
	}
	return spawn.Target{Create: &request}, nil
}

// invalidParams is err as a call's answer: the Error it already is, keeping
// its code, or one of bad params.
func invalidParams(err error) *api.Error {
	var rpcErr *api.Error
	if errors.As(err, &rpcErr) {
		return rpcErr
	}
	return &api.Error{Code: api.CodeInvalidParams, Message: err.Error()}
}

func wireEnrichResult(row snapshot.Session, results []enrich.Result) api.SessionEnrichResult {
	wired := api.SessionEnrichResult{Metadata: wireMetadata(row.Metadata)}
	for _, result := range results {
		lookup := api.Lookup{Name: result.Name, State: api.LookupState(result.Enrichment.State.String()), Applied: result.Enrichment.Apply != nil}
		if result.Err != nil {
			lookup.Error = result.Err.Error()
		}
		wired.Lookups = append(wired.Lookups, lookup)
	}
	return wired
}

// wireAgentKinds is agent.kinds' answer: the installed kinds and the
// preferred one, with each kind's options.
func wireAgentKinds(installed []agents.Kind, preferred agents.Kind, options []api.AgentOptions) api.AgentKinds {
	wired := api.AgentKinds{Default: string(preferred), Installed: []string{}, Options: options}
	for _, kind := range installed {
		wired.Installed = append(wired.Installed, string(kind))
	}
	return wired
}

// wireAgentOptions are a kind's general efforts and init.lua's defaults.
func wireAgentOptions(kind agents.Kind, program agents.Program, defaults agents.Tuning) api.AgentOptions {
	tuner, ok := program.(agents.Tuner)
	options := api.AgentOptions{Kind: string(kind), FixedModel: !ok, AgentTuning: wireTuning(defaults)}
	if ok {
		options.Efforts = wireEfforts(tuner.Efforts())
	}
	return options
}

func wireAgentSkills(skills []agents.Skill, at time.Time) api.AgentSkills {
	wired := api.AgentSkills{Skills: make([]api.AgentSkill, 0, len(skills)), ListedAt: at}
	for _, skill := range skills {
		wired.Skills = append(wired.Skills, api.AgentSkill{Name: skill.Name, Description: skill.Description, Insert: skill.Insert})
	}
	return wired
}

func wireAgentModels(models []agents.Model, at time.Time) api.AgentModels {
	wired := api.AgentModels{Models: []api.AgentModel{}, ListedAt: at}
	for _, model := range models {
		wired.Models = append(wired.Models, api.AgentModel{ID: model.ID, Efforts: wireEfforts(model.Efforts)})
	}
	return wired
}

func wireEfforts(efforts []agents.Effort) []string {
	var wired []string
	for _, effort := range efforts {
		wired = append(wired, string(effort))
	}
	return wired
}

func wireTuning(tuning agents.Tuning) api.AgentTuning {
	return api.AgentTuning{Model: tuning.Model, Effort: string(tuning.Effort)}
}

// tuningOf is a tuning from the API.
func tuningOf(tuning api.AgentTuning) agents.Tuning {
	return agents.Tuning{Model: tuning.Model, Effort: agents.Effort(tuning.Effort)}
}

// entryOf is an automation from the API as init.lua would write it, for
// self to run.
func entryOf(spec api.AutomationSpec, self host.Name) automations.Entry {
	entry := automations.Entry{Host: string(self), Expect: spec.Expect, Prompt: spec.Prompt, Missed: spec.Missed, Cap: spec.Cap, Timeout: spec.Timeout, CloseAfter: spec.CloseAfter}
	if schedule := spec.Schedule; schedule != nil {
		entry.Schedule = automations.ScheduleSpec{Every: schedule.Every, Daily: schedule.Daily, Weekdays: schedule.Weekdays, At: schedule.At}
	}
	if event := spec.Event; event != nil {
		entry.Event = automations.EventSpec{On: event.On, Session: event.Session, Kind: event.Kind, Outcome: event.Outcome}
	}
	if target := spec.Target; target != nil {
		entry.Target = automations.TargetSpec{
			Session: target.Session, New: target.New, Dir: target.Dir, Kind: target.Kind, Worktree: target.Worktree, Profile: target.Profile,
			Model: target.Model, Effort: target.Effort, ContinueConversation: target.ContinueConversation,
		}
	}
	return entry
}

func wireAutomation(self host.Name, view automations.View) api.Automation {
	wired := api.Automation{
		Address: string(self) + "/" + view.Name, Host: string(self), Name: view.Name, Source: api.AutomationSource(view.Source),
		Creator:  wireAutomationCreator(view.Creator),
		Revision: view.Revision, Expect: view.Expect, TimeZone: automationZone(view.NextDue),
		Prompt: view.Prompt, Missed: string(view.Missed), Cap: view.Cap, Timeout: view.Timeout.String(),
		NextDue: view.NextDue, Pause: api.AutomationPause(view.Paused()), Failures: view.Failures,
	}
	if view.Editor.Kind != "" {
		editor := wireAutomationCreator(view.Editor)
		wired.Editor = &editor
	}
	if view.CloseAfter > 0 {
		wired.CloseAfter = view.CloseAfter.String()
	}
	switch {
	case view.Program.Plugin != "":
		wired.Run = "plugin: " + view.Program.Plugin + "." + view.Program.Schedule
	case view.Program.Source != "":
		wired.Run = view.Program.Source
	case view.Program.Function:
		wired.Run = "function"
	}
	if schedule := view.Automation.Schedule; schedule != nil {
		wired.Schedule = wireSchedule(*schedule)
	}
	if event := view.Event; event != nil {
		wired.Event = &api.EventSpec{On: event.On, Session: event.Session, Kind: event.Kind, Outcome: event.Outcome}
	}
	if target := view.Target; target != (automations.Target{}) {
		wired.Target = &api.AutomationTarget{
			Session: target.Session, New: target.New, Dir: target.Recipe.Dir, Kind: target.Recipe.Kind,
			Worktree: target.Recipe.Worktree, Profile: target.Recipe.Profile,
			AgentTuning: wireTuning(target.Recipe.Tuning), ContinueConversation: target.ContinueConversation,
		}
	}
	if len(view.Runs) > 0 {
		last := wireRun(view.Runs[len(view.Runs)-1])
		wired.LastRun = &last
	}
	wired.SetupNotes = automationNotes(wired)
	return wired
}

// wireSchedule is a schedule as init.lua writes it.
func wireSchedule(schedule automations.Schedule) *api.ScheduleSpec {
	spec := schedule.Spec()
	return &api.ScheduleSpec{Every: spec.Every, Daily: spec.Daily, Weekdays: spec.Weekdays, At: spec.At}
}

func wireAutomationCreator(c automations.Creator) api.AutomationCreator {
	return api.AutomationCreator{Kind: c.Kind, Agent: c.Agent, Host: string(c.Host), AgentKind: c.AgentKind, Session: c.Session, Pairing: c.Pairing}
}

func wireAutomationReport(report automations.Report) api.AutomationReport {
	return api.AutomationReport(report)
}

func wireRun(run automations.Run) api.AutomationRun {
	wired := api.AutomationRun{
		ID: run.ID, Trigger: string(run.Occurrence.Trigger), Due: run.Occurrence.Due, Started: run.Started, Ended: run.Ended,
		Outcome: api.RunOutcome(run.Outcome), Reason: run.Reason, Expect: run.Expect, Revision: run.Revision,
	}
	if work, ok := run.AgentWork(); ok {
		wired.AgentWork = &api.AutomationWork{DurationMS: work.DurationMS}
		if work.Tokens != nil {
			tokens := api.AutomationTokens(*work.Tokens)
			wired.AgentWork.Tokens = &tokens
		}
	}
	for _, call := range run.Calls {
		c := api.AutomationCall{Fn: call.Fn, Target: call.Target, Send: call.Send, Exit: call.Exit, Error: call.Error}
		if call.Send != "" {
			p := call.Progress
			progress := api.AutomationProgress{Phase: string(p.Phase), Agent: p.Agent, Started: p.Started, Ended: p.Ended, ObservedWait: p.ObservedWait}
			if strings.Contains(call.Send, "/") {
				progress.Phase = "remote"
			} else if progress.Phase == "" {
				progress.Phase = "unknown"
				if call.Work != nil {
					progress.Phase = "ended"
				}
			}
			c.Work = &progress
		}
		if call.Report != nil {
			report := wireAutomationReport(*call.Report)
			c.Report = &report
		}
		wired.Calls = append(wired.Calls, c)
	}
	return wired
}

func wireFinding(area api.Area, subject string, finding agents.Finding) api.Check {
	status := api.HealthOK
	switch finding.Severity {
	case agents.Warning:
		status = api.HealthWarn
	case agents.Failure:
		status = api.HealthFail
	}
	return api.Check{Area: area, Subject: subject, Status: status, Summary: finding.Summary, Fix: finding.Fix}
}

func wireRestoreReport(report restore.Report) api.RestoreReport {
	wired := api.RestoreReport{
		Source: report.Source, Restored: emptyIfNil(report.Restored), Skipped: emptyIfNil(report.Skipped), Warnings: emptyIfNil(report.Warnings),
		Started: make([]api.RestoreStarted, 0, len(report.Started)), Fallbacks: make([]api.RestoreFallback, 0, len(report.Fallbacks)),
		Failed: make([]api.RestoreFailure, 0, len(report.Failed)),
	}
	for _, started := range report.Started {
		wired.Started = append(wired.Started, api.RestoreStarted{Session: started.Session, Program: started.Program, Agent: started.Agent})
	}
	for _, fallback := range report.Fallbacks {
		wired.Fallbacks = append(wired.Fallbacks, api.RestoreFallback{Session: fallback.Session, Window: fallback.Window, Program: fallback.Program, Reason: fallback.Reason})
	}
	for _, failure := range report.Failed {
		wired.Failed = append(wired.Failed, api.RestoreFailure{Session: failure.Session, Error: failure.Err})
	}
	return wired
}

func wireRect(rect *mux.Rect) *api.Rect {
	if rect == nil {
		return nil
	}
	return &api.Rect{Left: rect.Left, Top: rect.Top, Width: rect.Width, Height: rect.Height}
}

// wireSize is a window's size, or nil when the multiplexer reported none.
func wireSize(size mux.Size) *api.Size {
	if size == (mux.Size{}) {
		return nil
	}
	return &api.Size{Width: size.Width, Height: size.Height}
}

// wireLayout is a window's layout, or nil for a window with no panes.
func wireLayout(layout mux.Layout) *api.Layout {
	switch {
	case layout.First != nil && layout.Second != nil:
		return &api.Layout{Horizontal: layout.Horizontal, Percent: layout.Percent, First: wireLayout(*layout.First), Second: wireLayout(*layout.Second)}
	case layout.Pane != "":
		return &api.Layout{Pane: string(layout.Pane)}
	}
	return nil
}

func wireFiles(checkout string, page vcs.FilePage) api.SessionFiles {
	return api.SessionFiles{Checkout: checkout, Paths: page.Paths, Directories: page.Directories, Next: page.Next, KindCounts: page.KindCounts}
}

func wireSearch(result searchResult) api.SessionSearch {
	matches := make([]api.FileMatch, len(result.matches))
	for i, hit := range result.matches {
		matches[i] = api.FileMatch{Path: hit.path, Line: hit.line, Text: hit.text}
	}
	return api.SessionSearch{Matches: matches, Skipped: result.skipped, Truncated: result.truncated}
}

func wireStopped(entry store.AgentEntry) api.StoppedAgent {
	return api.StoppedAgent{
		ID: entry.Short, Kind: string(entry.Kind), Dir: entry.Dir, Session: entry.Session, SessionName: entry.SessionName, Seen: entry.Seen,
		Initiator: wireInitiator(entry.Initiator), Labels: maps.Clone(entry.Labels),
	}
}

func wireInitiator(initiator agents.Initiator) *api.Initiator {
	if initiator == (agents.Initiator{}) {
		return nil
	}
	return &api.Initiator{Kind: string(initiator.Kind), ID: initiator.ID}
}

func wireDocs(docs []agentdocs.Doc) api.Docs {
	entries := make([]api.DocEntry, len(docs))
	for i, doc := range docs {
		entries[i] = api.DocEntry{ID: doc.ID, Title: doc.Title, Summary: doc.Summary, Bytes: len(doc.Text), Sections: doc.Outline()}
	}
	return api.Docs{Docs: entries}
}

func wireDoc(doc agentdocs.Doc) api.Doc {
	return api.Doc{ID: doc.ID, Title: doc.Title, Text: doc.Text}
}

func wirePinned(widget store.PinnedWidget) api.Widget {
	return api.Widget{
		WidgetRef: api.WidgetRef{ID: widget.ID, Revision: widget.Revision}, Title: widget.Title, HTML: widget.HTML,
		Data: widget.Data, State: widget.State, Version: widget.Version,
		Opened: widget.Pinned, Updated: cmp.Or(widget.Updated, widget.Pinned), Identity: widget.Identity,
	}
}

func wirePluginTools(tools []plugins.PluginTool, instructions string) api.PluginTools {
	given := api.PluginTools{Tools: make([]api.PluginTool, len(tools)), Instructions: instructions}
	for i, tool := range tools {
		given.Tools[i] = api.PluginTool{Name: plugins.ToolName(tool.Plugin, tool.Name), Plugin: tool.Plugin, Description: tool.Description, Input: tool.Input}
	}
	return given
}

func wirePluginBackend(status plugins.Status) api.PluginBackend {
	backend := api.PluginBackend{SettingsSchema: status.SettingsSchema, Generation: status.Generation, Problem: status.Problem, Needs: status.Needs, Events: status.Events}
	for _, operation := range status.Operations {
		backend.Operations = append(backend.Operations, operation.Name)
	}
	for _, tool := range status.Tools {
		backend.Tools = append(backend.Tools, tool.Name)
	}
	for _, schedule := range status.Schedules {
		backend.Schedules = append(backend.Schedules, schedule.Name+": "+schedule.When.String())
	}
	for _, line := range status.Log {
		backend.Log = append(backend.Log, api.PluginLogLine{At: line.At, Text: line.Text})
	}
	return backend
}
