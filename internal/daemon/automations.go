package daemon

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/delivery"
	"github.com/napisani/muxsy/internal/automations"
	"github.com/napisani/muxsy/internal/automations/program"
	"github.com/napisani/muxsy/internal/host"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/snapshot"
	"github.com/napisani/muxsy/internal/spawn"
	"github.com/napisani/muxsy/internal/store"
	"github.com/napisani/muxsy/internal/worktrees"
)

// pendingTimeout bounds asking whether one of an automation's earlier sends
// is still on its way; one on another host may take a round trip.
const pendingTimeout = 5 * time.Second

// dueCheck bounds the schedule's sleep: timers stop while the machine
// sleeps, so a wait for hours would wake late; the wall clock decides.
const dueCheck = time.Minute

// automationRunner runs the occurrences of the host's automations.
type automationRunner struct {
	engine *automations.Engine
	wake   chan struct{}
	runs   sync.WaitGroup
	// ctx is the daemon's, which runs started by a call outlive the call in.
	ctx context.Context
}

// newAutomations resumes the automations the store keeps; nil without a
// store, or when it cannot be read, which Serve then reports.
func (s *Server) newAutomations() *automationRunner {
	if s.deps.AutomationStore == nil {
		return nil
	}
	// Every change the engine makes passes through here, so this is where
	// clients hear of it. The engine has no context to give, so each save is
	// bounded by storeTimeout.
	save := func(saved automations.Saved) error {
		ctx, cancel := storeContext()
		defer cancel()
		err := s.deps.AutomationStore.Save(ctx, saved)
		s.hub.notify([]api.Event{{Type: api.EventAutomationChanged, Host: string(s.deps.Self)}})
		return err
	}
	ctx, cancel := storeContext()
	defer cancel()
	saved, err := s.deps.AutomationStore.Load(ctx)
	if err != nil {
		s.automationsErr = fmt.Errorf("read the saved automations: %w", err)
		return nil
	}
	engine := automations.New(s.deps.Self, saved, save, time.Now())
	return &automationRunner{engine: engine, wake: make(chan struct{}, 1)}
}

// ConfigureAutomations takes init.lua's automations as they now stand.
func (s *Server) ConfigureAutomations() {
	if s.automations == nil {
		return
	}
	var config []automations.Automation
	if s.deps.AutomationConfig != nil {
		config = s.deps.AutomationConfig()
	}
	// init.lua's own come last, so that one of a plugin's name wins.
	config = append(s.pluginAutomations(), config...)
	warnings, err := s.automations.engine.Configure(config, time.Now())
	for _, warning := range warnings {
		s.deps.Logger.Warn("automation.config", "warning", warning)
	}
	if err != nil {
		s.deps.Logger.Warn("automation.save", "err", err.Error())
	}
	s.wakeAutomations()
}

func (s *Server) startAutomations(ctx context.Context, workers *sync.WaitGroup) {
	if s.automations == nil {
		return
	}
	s.automations.ctx = ctx
	s.ConfigureAutomations()
	workers.Go(func() { s.runAutomations(ctx) })
	if s.deps.Agents != nil && s.deps.Deliverer != nil && s.deps.Lifecycle != nil {
		workers.Go(func() { s.closeFinishedSessions(ctx) })
	}
}

func (s *Server) waitForAutomationRuns() {
	// Only wait after RPCs, hooks, and schedules have stopped adding work.
	if s.automations != nil {
		s.automations.runs.Wait()
	}
}

// runAutomations takes scheduled occurrences as they fall due.
func (s *Server) runAutomations(ctx context.Context) {
	for {
		timer := time.NewTimer(time.Hour)
		if next, ok := s.automations.engine.Next(); ok {
			timer.Reset(min(max(time.Until(next), 0), dueCheck))
		}
		select {
		case <-ctx.Done():
			timer.Stop()
			return
		case <-s.automations.wake:
			timer.Stop()
			continue
		case <-timer.C:
		}
		due, err := s.automations.engine.Due(time.Now())
		if err != nil {
			s.deps.Logger.Warn("automation.save", "err", err.Error())
		}
		for _, occurrence := range due {
			s.automations.runs.Go(func() { s.runOccurrence(ctx, occurrence) })
		}
	}
}

// running is a run that acts: the automation, its run, the placeholders
// its text fills in, and where it records each send as it queues it.
type running struct {
	automation automations.Automation
	run        string
	values     map[string]string
	record     func(send string) error
}

// automationActor is the daemon acting for its automations' runs.
type automationActor struct{ s *Server }

func (a automationActor) Pending(sends []string) bool { return a.s.pendingSends(sends) }

func (a automationActor) Act(ctx context.Context, automation automations.Automation, run automations.Run, record func(string) error) (automations.Outcome, string, []automations.Call) {
	r := running{automation: automation, run: run.ID, values: placeholders(automation, run.Occurrence, time.Now()), record: record}
	return a.s.act(ctx, r, run.Occurrence)
}

// runOccurrence passes an occurrence through the policy and, when it acts,
// runs the automation and records how it went.
func (s *Server) runOccurrence(ctx context.Context, occurrence automations.Occurrence) automations.Run {
	run, carry, _ := s.beginOccurrence(occurrence)
	if carry == nil {
		return run
	}
	return s.finishOccurrence(ctx, carry)
}

// beginOccurrence records the occurrence's run, and the Carry that acts on
// it when the policy lets it.
func (s *Server) beginOccurrence(occurrence automations.Occurrence) (automations.Run, automations.Carry, error) {
	run, carry, err := s.automations.engine.Begin(occurrence, automationActor{s}, time.Now)
	switch {
	case err != nil:
		s.deps.Logger.Warn("automation.begin", "automation", occurrence.Automation, "err", err.Error())
	case carry == nil:
		s.deps.Logger.Info("automation.skip", "automation", occurrence.Automation, "run", run.ID, "reason", run.Reason)
	default:
		s.deps.Logger.Info("automation.run", "automation", occurrence.Automation, "run", run.ID, "trigger", string(occurrence.Trigger))
	}
	return run, carry, err
}

// finishOccurrence carries a run that acts and logs how it ended. A run the
// daemon's stopping cut off is left unfinished, which the next start
// records as interrupted.
func (s *Server) finishOccurrence(ctx context.Context, carry automations.Carry) automations.Run {
	ending := carry(ctx)
	run, name := ending.Run, ending.Run.Occurrence.Automation
	if ending.Stopped {
		return run
	}
	if ending.Err != nil {
		s.deps.Logger.Warn("automation.finish", "automation", name, "run", run.ID, "err", ending.Err.Error())
	}
	if run.Outcome == automations.Failed {
		s.deps.Logger.Warn("automation.fail", "automation", name, "run", run.ID, "reason", run.Reason)
	} else {
		s.deps.Logger.Info("automation.done", "automation", name, "run", run.ID, "outcome", string(run.Outcome))
	}
	if ending.Pause != "" {
		s.deps.Logger.Warn("automation.pause", "automation", name, "reason", string(ending.Pause))
	}
	return run
}

// act does what a run of the automation does: its program, or the prompt
// that is shorthand for one.
func (s *Server) act(ctx context.Context, r running, occurrence automations.Occurrence) (automations.Outcome, string, []automations.Call) {
	if r.automation.Program.Set() {
		return s.runProgram(ctx, r, occurrence)
	}
	target := r.automation.Target
	text := expand(r.automation.Prompt, r.values)
	call := automations.Call{Fn: "prompt", Target: target.Session}
	var err error
	if target.New != "" {
		name := expand(target.New, r.values)
		call.Fn, call.Target = "spawn", name
		call.Send, err = s.spawnRecipe(ctx, r, target.Recipe, name, "", text)
	} else if target.ContinueConversation {
		call.Send, err = s.continuedPrompt(ctx, r, target.Session, text)
	} else {
		call.Send, err = s.automationPrompt(ctx, r, target.Session, text)
	}
	if err != nil {
		call.Error = err.Error()
		return automations.Failed, call.Error, []automations.Call{call}
	}
	return automations.Done, "", []automations.Call{call}
}

// automationPrompt sends text to the agent of a session: "impl" on this
// host, or "mac/impl" on another, and returns the send's id. A session of
// this host with no agent is started from the automation's target recipe,
// when the target is that session.
func (s *Server) automationPrompt(ctx context.Context, r running, address, text string) (string, error) {
	send, _, err := s.promptSession(ctx, r, address, text)
	return send, err
}

// promptSession is automationPrompt, also returning the run the prompt went
// to on this host.
func (s *Server) promptSession(ctx context.Context, r running, address, text string) (string, string, error) {
	if peer, _ := s.split(address); peer != "" {
		// The cause stays on this host: another host's automations are not
		// this one's, though they may share a name.
		sent, err := callRoute[api.Send](s, ctx, api.MethodSend, api.SendParams{Agent: address, Text: s.fromCreator(r, peer, "", text)})
		return s.queued(r, sent.ID), "", err
	}
	if !s.canSend() {
		return "", "", api.Disabled("agent messaging")
	}
	if s.deps.Deliverer == nil {
		return "", "", errors.New("this daemon delivers no messages")
	}
	agent, err := s.agent(address)
	if err == nil {
		return s.promptRun(r, agent, text)
	}
	if address != r.automation.Target.Session || r.automation.Target.Recipe.Dir == "" {
		return "", "", err
	}
	in := ""
	var noAgent *api.Error
	if errors.As(err, &noAgent) && noAgent.Code == api.CodeNoAgent {
		in = address
	}
	result, err := s.spawnRecipeRun(ctx, r, r.automation.Target.Recipe, address, in, text)
	return result.Send, result.Agent, err
}

// promptRun queues text for the run agent, from the automation, and
// records the send on the automation's run.
func (s *Server) promptRun(r running, agent agents.Agent, text string) (string, string, error) {
	sent, err := s.enqueueFor(r, agent, text)
	return s.queued(r, sent), agent.ID, err
}

// enqueueFor queues text for the run agent, from the automation.
func (s *Server) enqueueFor(r running, agent agents.Agent, text string) (string, error) {
	sent, err := s.deps.Deliverer.Enqueue(delivery.Send{
		Agent: agent.ID, Pane: agent.Pane, Kind: agent.Kind, Text: s.fromCreator(r, "", agent.ID, text), Cause: r.automation.Name,
	})
	return sent.ID, err
}

// continuedPrompt sends text to the one agent an automation with
// continue_conversation keeps across its runs: to its live run, else to it
// resumed in the target session. Until the automation has one, it prompts
// the session as any session target does and keeps the run it reached,
// whose agent is known once that run reports its conversation.
func (s *Server) continuedPrompt(ctx context.Context, r running, address, text string) (string, error) {
	if peer, _ := s.split(address); peer != "" {
		return "", errors.New("continue_conversation continues an agent on this host; target a session of this host")
	}
	name := r.automation.Name
	identity, last := s.automations.engine.Continued(name)
	if identity == "" && last != "" {
		// A failed lookup must not send the prompt to another conversation.
		entry, found, err := s.continuity.ofRun(ctx, last)
		if err != nil {
			return "", fmt.Errorf("find the agent of %s: %w", last, err)
		}
		if found {
			identity = entry.Short
		}
	}
	var entry store.AgentEntry
	found := false
	if identity != "" {
		var err error
		if entry, found, err = s.continuity.find(ctx, identity); err != nil {
			return "", err
		}
	}
	var send, run string
	var err error
	switch {
	case !found:
		identity = ""
		send, run, err = s.promptSession(ctx, r, address, text)
	case !s.canSend():
		return "", api.Disabled("agent messaging")
	default:
		start := resumeStart{In: address, Name: address, Prompt: s.fromCreator(r, "", "", text), Cause: name}
		send, run, err = s.continuity.reach(ctx, entry, start, true, func(agent agents.Agent) (string, error) {
			return s.enqueueFor(r, agent, text)
		})
		s.queued(r, send)
	}
	if err == nil && run != "" {
		if current, ok := s.deps.Agents.Get(run); ok && identity == "" {
			identity = current.Identity
		}
		if keepErr := s.automations.engine.Continue(name, identity, run); keepErr != nil {
			s.deps.Logger.Warn("automation.continue", "automation", name, "run", run, "err", keepErr.Error())
		}
	}
	return send, err
}

// spawnRecipe starts recipe's agent on this host with text as its first
// prompt, in a new session named name or in the existing session in, and
// returns that prompt's send id.
func (s *Server) spawnRecipe(ctx context.Context, r running, recipe automations.Recipe, name, in, text string) (string, error) {
	result, err := s.spawnRecipeRun(ctx, r, recipe, name, in, text)
	return result.Send, err
}

// spawnRecipeRun is spawnRecipe, returning what it started.
func (s *Server) spawnRecipeRun(ctx context.Context, r running, recipe automations.Recipe, name, in, text string) (spawn.Result, error) {
	if s.deps.Spawner == nil {
		return spawn.Result{}, errors.New("this daemon starts no agents")
	}
	dir, err := host.Path(recipe.Dir)
	if err != nil {
		return spawn.Result{}, err
	}
	kind := agents.Kind(recipe.Kind)
	if kind == "" {
		_, kind = s.deps.Spawner.Kinds()
	}
	request := spawn.Request{
		AgentRequest: worktrees.AgentRequest{
			Kind: kind, Tuning: recipe.Tuning, Prompt: s.fromCreator(r, "", "", text), Cause: r.automation.Name,
			Initiator: s.automationInitiator(r.automation.Name),
		},
		Name: name, Dir: dir, Unique: in == "",
	}
	if in != "" {
		request.Name = ""
		current, err := s.deps.Snapshots.Load()
		var session snapshot.Session
		if err == nil {
			session, err = s.deps.Sessions.Resolve(in, current, s.deps.Self)
		}
		if err != nil {
			return spawn.Result{}, err
		}
		request.In = mux.SessionID(session.ID)
	} else if worktree := worktreeOf(recipe, r.values); worktree != nil {
		target, err := targetOf(*worktree)
		if err != nil {
			return spawn.Result{}, err
		}
		request.Worktree = &target
	}
	result, err := s.deps.Spawner.Spawn(ctx, request)
	if err == nil {
		s.Refresh()
	}
	s.queued(r, result.Send)
	return result, err
}

// queued records a send the run queued, at once, so the next occurrence
// waits behind it though this run never finishes; it returns the send.
func (s *Server) queued(r running, send string) string {
	if send == "" {
		return ""
	}
	if err := r.record(send); err != nil {
		s.deps.Logger.Warn("automation.sent", "automation", r.automation.Name, "run", r.run, "send", send, "err", err.Error())
	}
	return send
}

func (s *Server) fromCreator(r running, peer host.Name, to, text string) string {
	a := r.automation
	text = s.attributedText(cmp.Or(a.ActionAuthor, a.Creator), peer, to, text)
	if peer == "" && a.Expect != "" {
		expectation := s.attributedText(cmp.Or(a.ExpectAuthor, a.Creator), peer, to, "Expected result: "+a.Expect)
		text += "\n\n" + expectation + "\nBefore this turn ends, use automation_report if available (state: done or blocked, summary: one safe line, optional ref). Do not include secrets. If you need the session kept open, set a removal block."
	}
	return text
}

func (s *Server) attributedText(creator automations.Creator, peer host.Name, to, text string) string {
	if creator.Kind != "agent" || (peer == "" && creator.Host == s.deps.Self && creator.Agent == to) {
		return text
	}
	id := creator.Agent
	if peer != "" && creator.Host == s.deps.Self {
		id = qualify(s.deps.Self, id)
	}
	if peer != "" {
		id = strings.TrimPrefix(id, string(peer)+"/")
	}
	sender := delivery.Sender{ID: id, Kind: creator.AgentKind, Session: creator.Session, Host: string(creator.Host)}
	return delivery.Envelope(sender, text, time.Now())
}

// worktreeOf is the worktree a recipe's agent works in, made on its line
// template, or nil for none.
func worktreeOf(recipe automations.Recipe, values map[string]string) *api.WorktreeTarget {
	if recipe.Worktree == "" {
		return nil
	}
	return &api.WorktreeTarget{Create: &api.CreateWorktree{
		Start: api.Start{New: &api.StartNew{Line: expand(recipe.Worktree, values)}}, Profile: recipe.Profile, OpenIfExists: true,
	}}
}

// pendingSends reports whether any of sends is still on its way to its
// agent: queued, held or being typed. One that cannot be looked up, such as
// one long finished and forgotten, is not, and is logged.
func (s *Server) pendingSends(sends []string) bool {
	ctx, cancel := context.WithTimeout(context.Background(), pendingTimeout)
	defer cancel()
	for _, id := range sends {
		sent, err := callRoute[api.Send](s, ctx, api.MethodSendStatus, api.SendStatusParams{Send: id})
		if err != nil {
			s.deps.Logger.Warn("automation.pending", "send", id, "err", err.Error())
			continue
		}
		if sent.State == api.SendQueued || sent.State == api.SendHeld || sent.State == api.SendSubmitting {
			return true
		}
	}
	return false
}

// callRoute calls one of the daemon's own methods as a client would, routed
// to another host when its params name one. It reads the routes through the
// Server, as the routes themselves lead here.
func callRoute[R, P any](s *Server, ctx context.Context, method string, params P) (R, error) {
	var result R
	raw, err := json.Marshal(params)
	if err != nil {
		return result, err
	}
	answer, err := s.methods[method].call(s, ctx, raw)
	if err != nil {
		return result, err
	}
	typed, ok := answer.(R)
	if !ok {
		return result, fmt.Errorf("%s answered a %T", method, answer)
	}
	return typed, nil
}

func errorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// placeholders are what an automation's templates may name.
func placeholders(automation automations.Automation, occurrence automations.Occurrence, now time.Time) map[string]string {
	values := map[string]string{
		"date": now.Format("2006-01-02"),
		"time": now.Format("1504"),
		"name": automation.Name,
	}
	if occurrence.Event != nil {
		values["session"], values["agent"] = occurrence.Event.Session, occurrence.Event.Agent
	}
	return values
}

// expand fills a template's {placeholders}; an unknown one is left as written.
func expand(template string, values map[string]string) string {
	pairs := make([]string, 0, 2*len(values))
	for name, value := range values {
		pairs = append(pairs, "{"+name+"}", value)
	}
	return strings.NewReplacer(pairs...).Replace(template)
}

// automationName is the name an address gives on this host: "name",
// "local/name" or this host's own "self/name".
func (s *Server) automationName(address string) string {
	if prefix, rest, ok := strings.Cut(address, "/"); ok && (host.Name(prefix) == host.Local || host.Name(prefix) == s.deps.Self) {
		return rest
	}
	return address
}

func (s *Server) automationEngine() (*automations.Engine, error) {
	if s.automations == nil {
		return nil, &api.Error{Code: api.CodeDisabled, Message: "automations are disabled on this host"}
	}
	return s.automations.engine, nil
}

// automationError is err as the API reports it.
func automationError(err error) error {
	for sentinel, code := range map[error]int{
		automations.ErrNoAutomation:     api.CodeNoAutomation,
		automations.ErrNameTaken:        api.CodeNameTaken,
		automations.ErrConfigAutomation: api.CodeConfigAutomation,
		automations.ErrStale:            api.CodeConflict,
		automations.ErrSave:             api.CodeInternal,
		automations.ErrShadowed:         api.CodeConflict,
	} {
		if errors.Is(err, sentinel) {
			return &api.Error{Code: code, Message: err.Error()}
		}
	}
	return invalidParams(err)
}

// prepareAutomationAdd names the agent adding an automation as only this
// host can: the calling agent, else the one a peer's daemon names.
func (s *Server) prepareAutomationAdd(ctx context.Context, params *api.AutomationAddParams) error {
	c := s.callerOf(ctx, senderOf(params.From))
	if c.agentInPeerOf(s.deps.Self) {
		return &api.Error{Code: api.CodeInvalidParams, Message: "another host cannot add an automation as one of this host's agents"}
	}
	params.From = wireSender(c.sender())
	return nil
}

func (s *Server) addAutomation(ctx context.Context, params api.AutomationAddParams) (api.Automation, error) {
	engine, err := s.automationEngine()
	if err != nil {
		return api.Automation{}, err
	}
	spec := params.Automation
	if spec.Run != "" {
		if err := program.Check(spec.Name, spec.Run); err != nil {
			return api.Automation{}, invalidParams(fmt.Errorf("run: %w", err))
		}
	}
	creator := s.automationAuthor(ctx, params.From)
	automation, err := automations.NewRuntime(spec.Name, entryOf(spec, s.deps.Self), spec.Run, creator, time.Local)
	if err != nil {
		return api.Automation{}, invalidParams(err)
	}
	view, err := engine.Add(automation, time.Now())
	if err != nil {
		return api.Automation{}, automationError(err)
	}
	s.wakeAutomations()
	s.deps.Logger.Info("automation.add", "automation", automation.Name, "creator", creator.Kind, "agent", creator.Agent)
	return wireAutomation(s.deps.Self, view), nil
}

func (s *Server) removeAutomation(_ context.Context, params api.AutomationParams) error {
	engine, err := s.automationEngine()
	if err != nil {
		return err
	}
	removed, err := engine.Remove(s.automationName(params.Automation), time.Now())
	if err != nil {
		return automationError(err)
	}
	// The definition and its runs go with it, so the log keeps them.
	s.deps.Logger.Info("automation.remove", "automation", removed.Name, "creator", removed.Creator.Kind, "agent", removed.Creator.Agent,
		"program", removed.Program.Source, "prompt", removed.Prompt, "runs", describeRuns(removed.Runs))
	s.wakeAutomations()
	return nil
}

func (s *Server) setAutomation(_ context.Context, params api.AutomationSetParams) (api.Automation, error) {
	engine, err := s.automationEngine()
	if err != nil {
		return api.Automation{}, err
	}
	view, err := engine.SetPaused(s.automationName(params.Automation), params.Paused)
	if err != nil {
		return api.Automation{}, automationError(err)
	}
	s.wakeAutomations()
	return wireAutomation(s.deps.Self, view), nil
}

// runAutomation takes an occurrence now, under the same policy as a due
// one, and answers with the run as it began; its program goes on running.
func (s *Server) runAutomation(_ context.Context, params api.AutomationParams) (api.AutomationRun, error) {
	if _, err := s.automationEngine(); err != nil {
		return api.AutomationRun{}, err
	}
	occurrence := automations.Occurrence{Automation: s.automationName(params.Automation), Host: s.deps.Self, Trigger: automations.ByHand, Due: time.Now()}
	run, carry, err := s.beginOccurrence(occurrence)
	if err != nil {
		return api.AutomationRun{}, automationError(err)
	}
	if carry != nil {
		s.automations.runs.Go(func() { s.finishOccurrence(s.automations.ctx, carry) })
	}
	return wireRun(run), nil
}

// automationListTimeout bounds asking one peer for its automations.
const automationListTimeout = 5 * time.Second

func (s *Server) listAutomations(ctx context.Context, params api.AutomationListParams) (api.AutomationList, error) {
	list := api.AutomationList{Automations: []api.Automation{}}
	var peers []host.Name
	if !params.Local && s.peers != nil {
		peers = s.peers.Names()
	}
	engine, err := s.automationEngine()
	if err == nil {
		for _, view := range engine.List() {
			list.Automations = append(list.Automations, wireAutomation(s.deps.Self, view))
		}
	} else if len(peers) == 0 {
		return api.AutomationList{}, err
	}
	for _, peer := range peers {
		client, err := s.peer(peer, api.MethodAutomationList, api.AutomationProtocol)
		var theirs api.AutomationList
		if err == nil {
			callCtx, cancel := context.WithTimeout(ctx, automationListTimeout)
			err = client.Call(callCtx, api.MethodAutomationList, api.AutomationListParams{Local: true}, &theirs)
			cancel()
		}
		if err != nil {
			list.Warnings = append(list.Warnings, fmt.Sprintf("%s: %v", peer, err))
			continue
		}
		list.Automations = append(list.Automations, theirs.Automations...)
	}
	return list, nil
}

func (s *Server) automationRuns(_ context.Context, params api.AutomationRunsParams) (api.AutomationRuns, error) {
	engine, err := s.automationEngine()
	if err != nil {
		return api.AutomationRuns{}, err
	}
	view, ok := engine.Get(s.automationName(params.Automation))
	if !ok {
		return api.AutomationRuns{}, &api.Error{Code: api.CodeNoAutomation, Message: fmt.Sprintf("no automation %q", params.Automation)}
	}
	if params.View != "" && params.View != "recent" && params.View != "work" {
		return api.AutomationRuns{}, invalidParams(errors.New("view must be recent or work"))
	}
	runs := view.History(params.View == "work")
	if params.Limit > 0 {
		runs = runs[max(len(runs)-params.Limit, 0):]
	}
	result := api.AutomationRuns{WorkOverflow: view.WorkOverflow, Runs: make([]api.AutomationRun, len(runs))}
	for index, run := range runs {
		result.Runs[index] = wireRun(run)
	}
	return result, nil
}

func (s *Server) wakeAutomations() {
	select {
	case s.automations.wake <- struct{}{}:
	default:
	}
}

// automationToPeer names an agent of this host as the one adding the
// automation, qualified as the peer sees it; a sender learned from another
// host is not passed on.
func (s *Server) automationToPeer(_ host.Name, params *api.AutomationAddParams) {
	if params.From == nil || params.From.Host != string(s.deps.Self) {
		params.From = nil
		return
	}
	params.From.ID = qualify(s.deps.Self, params.From.ID)
}

// describeRuns is runs in one line, for the log.
func describeRuns(runs []automations.Run) string {
	parts := make([]string, len(runs))
	for index, run := range runs {
		parts[index] = run.ID + " " + string(run.Outcome)
		for _, call := range run.Calls {
			parts[index] += " " + call.Fn + ":" + call.Target
		}
	}
	return strings.Join(parts, "; ")
}
