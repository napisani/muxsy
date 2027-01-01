// Package coretest provides an in-memory daemon for a core.Core, so views and
// the core can be tested without one.
package coretest

import (
	"cmp"
	"context"
	"fmt"
	"log/slog"
	"strings"
	"sync"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/ui/picker/core"
)

// Fake is a daemon that records what the core asked of it and answers from
// its fields.
type Fake struct {
	mu sync.Mutex

	// Rows are the Sessions every Host reports: what a reload returns and
	// what a Removal leaves behind.
	Rows []api.Session
	// Running are the agents a reload returns.
	Running    []api.Agent
	Categories []string
	facets     []api.Facet
	ReloadErr  error
	// Remembered are the settings the core opens with.
	Remembered map[string]string

	// LookupResult is what the lookup finds; with LookupErr it is stale.
	LookupResult api.Metadata
	LookupErr    error

	// RestoreReport and RestoreErr are what Restore answers, and Restores the
	// hosts it was asked for.
	RestoreReport api.RestoreReport
	RestoreErr    error
	Restores      []string

	RemoveErr      error
	RememberErr    error
	SetCategoryErr error
	CreateErr      error
	OpenWarnings   []string
	SwitchErr      error
	// HostRepos are each Host's repos; ReposErr fails a Host's listing.
	HostRepos map[string][]api.Repo
	ReposErr  map[string]error
	// HostAgents are each Host's agents; AgentsErr fails a Host's listing.
	HostAgents map[string]api.AgentKinds
	AgentsErr  map[string]error
	// KindModels are each agent kind's models, the same on every Host.
	KindModels map[string][]api.AgentModel

	// RemoveStarted and RemoveRelease, when set, hold each Removal until
	// the test releases it.
	RemoveStarted chan string
	RemoveRelease chan struct{}

	Removed      string
	CategoryID   string
	Labelled     []string
	Category     string
	LookupForces []bool
	Reloads      int
	// Created are the Sessions made, as "host/name dir", with " unique" when
	// the Host picks a free name; the worktrees, as "host:dir@line"; and
	// either with " kind: prompt" when it starts an agent.
	Created []string
	// Worktrees, Spawns and Forks are those calls' params, whole.
	Worktrees []api.WorktreeCreateParams
	Spawns    []api.SpawnParams
	Forks     []api.ForkParams
	Restarts  []api.RestartParams
	// StoppedAgents is what Stopped lists, and Resumes the agents resumed.
	StoppedAgents []api.StoppedAgent
	Resumes       []api.ResumeParams
	Recoveries    []api.RecoverParams
	// Switched are the Sessions switched to, and Windows the window each
	// switch named.
	Switched []api.SessionRef
	Windows  []string
	// Screens are what Preview returns for a session's address, followed by
	// the window's id ("s1@2") when the read names one; Replies are each
	// agent's last reply by its address. PreviewErr fails both.
	Screens map[string]string
	Replies map[string]string
	// Conversations are the turns History answers with, by agent.
	Conversations map[string][]api.Turn
	PreviewErr    error
	// Previews and Reads are the reads asked for, whole.
	Previews []api.SessionPreviewParams
	Reads    []api.ReadParams
	// AgentScreens are what reading an agent's screen returns, by its
	// address; its hash is "h0". Inputs are the inputs asked for, whole, and
	// Answer answers each, or by default leaves the screen "after N" with
	// hash "hN" for the Nth.
	AgentScreens map[string]string
	Inputs       []api.InputParams
	Answer       func(params api.InputParams) (api.InputResult, error)
	// Sends are the messages sent, whole. Delivered is the state a send
	// reaches when followed, queued when unset; SendErr refuses a send and
	// StatusErr its following.
	Sends     []api.SendParams
	Delivered api.Send
	SendErr   error
	StatusErr error
	// Marks are the marks asked for, whole; MarkErr refuses each.
	Marks   []api.MarkParams
	MarkErr error
	// MarkAttention is the attention each mark answers the agent with, when
	// set.
	MarkAttention *api.Attention

	// AutomationsListed is what an automation listing answers;
	// AutomationErr fails every automation call. AutomationCalls are the
	// pauses, resumes, runs and removals asked for, as "pause host/name";
	// RunsOf are each automation's runs by address.
	AutomationsListed api.AutomationList
	AutomationErr     error
	AutomationCalls   []string
	RunsOf            map[string][]api.AutomationRun

	// remembered are the picker's settings stored, in order.
	remembered []string
}

// Writes lists every value remembered for key, in order.
func (f *Fake) Writes(key string) []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	var writes []string
	for _, entry := range f.remembered {
		if value, ok := strings.CutPrefix(entry, key+" "); ok {
			writes = append(writes, value)
		}
	}
	return writes
}

// LastSwitch is the Session last switched to, or the zero ref.
func (f *Fake) LastSwitch() api.SessionRef {
	f.mu.Lock()
	defer f.mu.Unlock()
	if len(f.Switched) == 0 {
		return api.SessionRef{}
	}
	return f.Switched[len(f.Switched)-1]
}

// Deps wires the fake into a core.
func (f *Fake) Deps() core.Deps {
	return core.Deps{Daemon: f, Browser: fakeOpener{}, Logger: slog.New(slog.DiscardHandler)}
}

// NewCore opens a core on initial and the fake's Remembered settings.
func (f *Fake) NewCore(initial api.SessionList) *core.Core {
	f.Categories, f.facets = initial.Categories, initial.Facets
	return core.New(f.Deps(), initial, f.Remembered)
}

func (f *Fake) List(context.Context) (api.SessionList, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Reloads++
	return api.SessionList{All: f.Rows, Agents: f.Running, Categories: f.Categories, Facets: f.facets}, f.ReloadErr
}

func (f *Fake) SwitchTo(_ context.Context, session api.Session, window string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.SwitchErr != nil {
		return f.SwitchErr
	}
	f.Switched = append(f.Switched, session.Ref())
	f.Windows = append(f.Windows, window)
	return nil
}

func (f *Fake) Mark(_ context.Context, params api.MarkParams) (api.MarkResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Marks = append(f.Marks, params)
	return api.MarkResult{Agent: api.Agent{ID: params.Agent, Attention: f.MarkAttention}}, f.MarkErr
}

func (f *Fake) Send(_ context.Context, params api.SendParams) (api.Send, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Sends = append(f.Sends, params)
	return api.Send{ID: "m1", Agent: params.Agent, Text: params.Text, State: api.SendQueued}, f.SendErr
}

func (f *Fake) SendStatus(_ context.Context, send string) (api.Send, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delivered := f.Delivered
	if delivered.State == "" {
		delivered.State = api.SendQueued
	}
	delivered.ID = send
	return delivered, f.StatusErr
}

func (f *Fake) Preview(_ context.Context, params api.SessionPreviewParams) (api.SessionPreview, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Previews = append(f.Previews, params)
	key := params.Session + params.Window
	return api.SessionPreview{Pane: "%" + key, Screen: f.Screens[key]}, f.PreviewErr
}

func (f *Fake) Read(_ context.Context, params api.ReadParams) (api.ReadResult, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Reads = append(f.Reads, params)
	return api.ReadResult{Agent: params.Agent, Reply: f.Replies[params.Agent], Screen: f.AgentScreens[params.Agent], ScreenHash: "h0"}, f.PreviewErr
}

func (f *Fake) History(_ context.Context, params api.HistoryParams) (api.History, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	page := api.History{Agent: params.Agent, Turns: f.Conversations[params.Agent]}
	if len(page.Turns) == 0 && f.Replies[params.Agent] != "" {
		page.Problem = "the fake has no conversation"
	}
	return page, f.PreviewErr
}

func (f *Fake) Input(_ context.Context, params api.InputParams) (api.InputResult, error) {
	f.mu.Lock()
	f.Inputs = append(f.Inputs, params)
	count, answer := len(f.Inputs), f.Answer
	f.mu.Unlock()
	if answer != nil {
		return answer(params)
	}
	return api.InputResult{Agent: params.Agent, Screen: fmt.Sprintf("after %d", count), ScreenHash: fmt.Sprintf("h%d", count), Changed: true, State: api.AgentAwaitingInput}, nil
}

func (f *Fake) SetCategory(_ context.Context, session api.Session, name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.CategoryID, f.Category = session.ID, name
	return f.SetCategoryErr
}

// SetLabel records the label.
func (f *Fake) SetLabel(_ context.Context, session api.Session, label string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Labelled = append(f.Labelled, session.ID+" "+label)
	return f.SetCategoryErr
}

// Create records the Session, marking one whose name the Host makes unique.
func (f *Fake) Create(_ context.Context, params api.SessionCreateParams) (api.Created, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	made := params.Host + "/" + params.Name + " " + params.Dir
	if params.Unique {
		made += " unique"
	}
	f.Created = append(f.Created, made)
	return api.Created{ID: "$new", Name: params.Name}, f.CreateErr
}

func (f *Fake) OpenRepo(_ context.Context, params api.RepoOpenParams) (api.RepoOpened, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Created = append(f.Created, params.Host+"/"+params.Name+" "+params.Dir)
	return api.RepoOpened{Session: "$new", SessionName: params.Name, Warnings: f.OpenWarnings}, f.CreateErr
}

// CreateWorktree records the worktree; its Session is named after the line.
func (f *Fake) CreateWorktree(_ context.Context, params api.WorktreeCreateParams) (api.WorktreeCreated, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	var line string
	if params.Start.Derive != nil {
		line = params.Start.Derive.Line
	} else {
		line = params.Start.New.Line
	}
	made := params.Host + ":" + params.Dir + "@" + line
	if params.Agent != "" {
		made += " " + params.Agent + ": " + params.Prompt
	}
	f.Created, f.Worktrees = append(f.Created, made), append(f.Worktrees, params)
	return api.WorktreeCreated{Session: "$wt", SessionName: line}, f.CreateErr
}

// Spawn records the Session the agent starts in.
func (f *Fake) Spawn(_ context.Context, params api.SpawnParams) (api.Spawned, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	made := params.Host + "/" + params.Name + " " + params.Dir
	if params.Unique {
		made += " unique"
	}
	f.Created, f.Spawns = append(f.Created, made+" "+params.Kind+": "+params.Prompt), append(f.Spawns, params)
	return api.Spawned{Agent: "a1", Session: "$ag", SessionName: params.Name}, f.CreateErr
}

func (f *Fake) RecoverPane(_ context.Context, p api.RecoverParams) (api.Recovered, error) {
	f.Recoveries = append(f.Recoveries, p)
	return api.Recovered{}, nil
}

func (f *Fake) Stopped(_ context.Context, _ string) (api.Stopped, error) {
	return api.Stopped{Agents: f.StoppedAgents}, nil
}

func (f *Fake) Resume(_ context.Context, params api.ResumeParams) (api.Spawned, error) {
	f.Resumes = append(f.Resumes, params)
	return api.Spawned{Agent: "a998"}, nil
}

func (f *Fake) RestartAgent(_ context.Context, params api.RestartParams) (api.Restarted, error) {
	f.Restarts = append(f.Restarts, params)
	return api.Restarted{Run: "a999"}, nil
}

// Fork records the fork, which starts in a new Session called its name, or
// "fork" when it names none; CreateErr fails it.
func (f *Fake) Fork(_ context.Context, params api.ForkParams) (api.Spawned, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Forks = append(f.Forks, params)
	return api.Spawned{Agent: "a2", Session: "$fork", SessionName: cmp.Or(params.Name, "fork")}, f.CreateErr
}

// Agents answers from HostAgents and AgentsErr.
func (f *Fake) Agents(_ context.Context, on string) (api.AgentKinds, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.HostAgents[on], f.AgentsErr[on]
}

// Repos answers from HostRepos and ReposErr.
func (f *Fake) Repos(_ context.Context, on string) ([]api.Repo, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.HostRepos[on], f.ReposErr[on]
}

func (f *Fake) Remove(_ context.Context, target api.Session) api.Removed {
	f.mu.Lock()
	f.Removed = target.ID
	started, release := f.RemoveStarted, f.RemoveRelease
	f.mu.Unlock()
	if started != nil {
		started <- target.ID
		<-release
		return api.Removed{Ref: target.Ref(), Refreshed: true}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	removed := api.Removed{Ref: target.Ref(), Current: api.SessionList{All: f.Rows}, Refreshed: true}
	if f.RemoveErr != nil {
		removed.Failure = f.RemoveErr.Error()
	}
	return removed
}

func (f *Fake) Remember(_ context.Context, key, value string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.remembered = append(f.remembered, key+" "+value)
	return f.RememberErr
}

// LookupName is the name of the one lookup a Fake runs.
const LookupName = "fake"

func (f *Fake) RefreshMetadata(ctx context.Context) (api.MetadataRefresh, error) {
	var pass api.MetadataRefresh
	for _, row := range f.Rows {
		result, err := f.Enrich(ctx, row, true)
		if err != nil {
			return pass, err
		}
		pass.Sessions = append(pass.Sessions, api.RefreshedSession{Ref: row.Ref(), ShortID: row.ShortID, Result: result})
	}
	return pass, nil
}

// Enrich answers with LookupResult and LookupErr, the way one lookup of
// project, line and review would; what it does not find keeps the
// row's.
func (f *Fake) Enrich(_ context.Context, session api.Session, force bool) (api.SessionEnrichResult, error) {
	f.mu.Lock()
	f.LookupForces = append(f.LookupForces, force)
	found, err := f.LookupResult, f.LookupErr
	f.mu.Unlock()
	lookup := api.Lookup{Name: LookupName, Applied: true}
	hasData := found.Project != "" || found.Review.Found()
	switch {
	case err != nil && !hasData:
		return api.SessionEnrichResult{Lookups: []api.Lookup{{Name: LookupName, State: api.LookupFailed, Error: err.Error()}}, Metadata: session.Metadata}, nil
	case err != nil:
		lookup.State, lookup.Error = api.LookupStale, err.Error()
	case found.Review.Found():
		lookup.State = api.LookupPresent
	default:
		lookup.State = api.LookupAbsent
	}
	if found.Project == "" {
		found.Project = session.Metadata.Project
	}
	if found.Line == "" {
		found.Line = session.Metadata.Line
	}
	return api.SessionEnrichResult{Lookups: []api.Lookup{lookup}, Metadata: found}, nil
}

type fakeOpener struct{}

func (fakeOpener) Open(string) error { return nil }

// Restore records the host and answers with RestoreReport and RestoreErr.
func (f *Fake) Restore(_ context.Context, host string) (api.RestoreReport, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.Restores = append(f.Restores, host)
	return f.RestoreReport, f.RestoreErr
}

func (f *Fake) Automations(context.Context) (api.AutomationList, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.AutomationsListed, f.AutomationErr
}

func (f *Fake) PauseAutomation(_ context.Context, address string, paused bool) error {
	verb := "resume"
	if paused {
		verb = "pause"
	}
	return f.automationCall(verb + " " + address)
}

func (f *Fake) RunAutomation(_ context.Context, address string) (api.AutomationRun, error) {
	return api.AutomationRun{ID: "r1", Trigger: "manual"}, f.automationCall("run " + address)
}

func (f *Fake) RemoveAutomation(_ context.Context, address string) error {
	return f.automationCall("remove " + address)
}

func (f *Fake) AutomationRuns(_ context.Context, p api.AutomationRunsParams) (api.AutomationRuns, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return api.AutomationRuns{Runs: f.RunsOf[p.Automation]}, f.AutomationErr
}

func (f *Fake) automationCall(call string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.AutomationCalls = append(f.AutomationCalls, call)
	return f.AutomationErr
}

func (*Fake) Skills(context.Context, api.AgentSkillsParams) (api.AgentSkills, error) {
	return api.AgentSkills{}, nil
}

func (f *Fake) Models(_ context.Context, _, kind string) (api.AgentModels, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return api.AgentModels{Models: f.KindModels[kind]}, nil
}
