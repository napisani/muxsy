package core

import (
	"context"
	"encoding/json"
	"log/slog"
	"maps"
	"slices"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/ui/picker/quickjump"
	"github.com/napisani/muxsy/internal/ui/picker/sortorder"
	"github.com/napisani/muxsy/internal/ui/present"
)

// Daemon is the picker's daemon, which acts on every host's Sessions.
type Daemon interface {
	// List reads every host's Sessions.
	List(ctx context.Context) (api.SessionList, error)
	// SwitchTo moves the client that opened the picker to a Session, on this
	// host or another, showing its window when one is named, and clears the
	// Session's alert.
	SwitchTo(ctx context.Context, session api.Session, window string) error
	// Preview reads the active pane of a Session or one of its windows.
	Preview(ctx context.Context, params api.SessionPreviewParams) (api.SessionPreview, error)
	// Read reads an agent's screen or last reply.
	Read(ctx context.Context, params api.ReadParams) (api.ReadResult, error)
	// History reads the latest turns of an agent's conversation.
	History(ctx context.Context, params api.HistoryParams) (api.History, error)
	// Input presses keys or types text into a waiting agent's pane.
	Input(ctx context.Context, params api.InputParams) (api.InputResult, error)
	// Send queues a message for an agent, and SendStatus follows it.
	Send(ctx context.Context, params api.SendParams) (api.Send, error)
	SendStatus(ctx context.Context, send string) (api.Send, error)
	// SetCategory stores a Session's Category; empty is the default.
	SetCategory(ctx context.Context, session api.Session, category string) error
	// SetLabel sets a label from key=value, or removes it from key=.
	SetLabel(ctx context.Context, session api.Session, label string) error
	// Create makes a Session on a Host.
	Create(ctx context.Context, params api.SessionCreateParams) (api.Created, error)
	OpenRepo(ctx context.Context, params api.RepoOpenParams) (api.RepoOpened, error)
	// CreateWorktree makes a worktree on a Host and its Session.
	CreateWorktree(ctx context.Context, params api.WorktreeCreateParams) (api.WorktreeCreated, error)
	// Spawn starts an agent on a Host.
	Spawn(ctx context.Context, params api.SpawnParams) (api.Spawned, error)
	// Fork starts an agent on a copy of another's conversation, on its Host.
	Fork(ctx context.Context, params api.ForkParams) (api.Spawned, error)
	RecoverPane(ctx context.Context, params api.RecoverParams) (api.Recovered, error)
	RestartAgent(ctx context.Context, params api.RestartParams) (api.Restarted, error)
	// Stopped lists a Host's agents with no run; Resume starts one again.
	Stopped(ctx context.Context, on string) (api.Stopped, error)
	Resume(ctx context.Context, params api.ResumeParams) (api.Spawned, error)
	// Repos lists the repos a Host offers.
	Repos(ctx context.Context, on string) ([]api.Repo, error)
	// Agents lists the agents a Host can start, and its default.
	Agents(ctx context.Context, on string) (api.AgentKinds, error)
	// Models lists the models an agent kind on a Host can start on.
	Models(ctx context.Context, on, kind string) (api.AgentModels, error)
	Skills(ctx context.Context, params api.AgentSkillsParams) (api.AgentSkills, error)
	// Remove removes a Session; a failure is the Removed's Failure.
	Remove(ctx context.Context, session api.Session) api.Removed
	// Enrich looks a Session's project and review up.
	Enrich(ctx context.Context, session api.Session, force bool) (api.SessionEnrichResult, error)
	RefreshMetadata(ctx context.Context) (api.MetadataRefresh, error)
	// Restore rebuilds a Host's Sessions from the layout pinned when its
	// multiplexer restarted; an empty host is the daemon's own.
	Restore(ctx context.Context, host string) (api.RestoreReport, error)
	// Mark sets what the person marks on an agent: seen, snooze, settle, pin.
	Mark(ctx context.Context, params api.MarkParams) (api.MarkResult, error)
	// Remember stores one of the picker's settings for its next launch.
	Remember(ctx context.Context, key, value string) error
	// Automations lists every host's automations; a host that could not be
	// asked is a warning.
	Automations(ctx context.Context) (api.AutomationList, error)
	// PauseAutomation pauses or resumes the automation at address, and
	// RunAutomation runs it now.
	PauseAutomation(ctx context.Context, address string, paused bool) error
	RunAutomation(ctx context.Context, address string) (api.AutomationRun, error)
	// RemoveAutomation removes one added through the API.
	RemoveAutomation(ctx context.Context, address string) error
	// AutomationRuns are an automation's latest runs, newest last.
	AutomationRuns(ctx context.Context, params api.AutomationRunsParams) (api.AutomationRuns, error)
}

// Opener shows a web page in the person's browser.
type Opener interface {
	Open(url string) error
}

// Deps is everything a Core needs from outside.
type Deps struct {
	Self    string
	Daemon  Daemon
	Browser Opener
	Logger  *slog.Logger
}

// The settings the picker remembers between launches.
const (
	SettingSort     = "sort"
	SettingCategory = "category"
	// SettingTags holds the quick-jump tags, so a Session keeps its tag
	// from one launch to the next.
	SettingTags = "tags"
)

type operationKind uint8

const (
	operationIdle operationKind = iota
	operationSwitching
	operationMovingCategory
	operationCreating
	operationRestarting
	operationRecovering
	operationResuming
)

// operation is the one switch, category move or create that may be in flight.
type operation struct {
	kind operationKind
	ref  api.SessionRef
}

// Core holds the Sessions a view shows and the operations in flight. It is
// not safe for concurrent use; see the package comment.
type Core struct {
	deps Deps
	rows []api.Session
	// inboxRows are the inbox's rows, kept until the rows or agents change.
	inboxRows []present.InboxRow
	// facets and views filter and group each list.
	facets present.Facets
	views  map[Screen]facetView
	// viewWrites stores the views' settings in the order they were chosen.
	viewWrites settingWrites
	// marking are the agents, by address, whose mark has not answered.
	marking            map[string]bool
	hostStates         []api.HostState
	capabilities       *api.Capabilities
	agents             []api.Agent
	paneAgents         present.PaneAgents
	lookups            map[api.SessionRef]*lookup
	refreshingMetadata bool
	lookupGeneration   uint64
	tabs               tabs
	category           string
	sortOrder          sortorder.Order
	operation          operation
	removals           map[api.SessionRef]struct{}
	batch              batch
	// tags are every quick-jump tag given this launch, kept for Sessions
	// that went so a filter never jumps to a newcomer under an old tag.
	tags      map[string]string
	savedTags string
	// creating is the new-session form and what it has asked the daemon.
	creating createFlow
	// unfolded are the Sessions whose windows are listed under them.
	unfolded     map[api.SessionRef]bool
	previewShown bool
	previewReply bool
	previews     map[previewKey]Preview
	previewing   map[previewKey]bool
	replyingTo   string
	draft        Prompt
	failedReply  failedReply
	skills       promptSkills
	skillRequest uint64
	automations  automationLists
	// answer is the waiting agent being answered, nil when none is, and
	// answerNote what its latest event means, until taken.
	answer     *answer
	answerNote *AnswerNote
	// at is the screen shown and the dialog open over it.
	at screens
	// forking is the open fork form, nil when none is.
	forking *ForkForm
}

// New opens a Core on every host's Sessions and the settings remembered from
// the last launch.
func New(deps Deps, initial api.SessionList, remembered map[string]string) *Core {
	c := &Core{
		deps:       deps,
		lookups:    make(map[api.SessionRef]*lookup),
		removals:   make(map[api.SessionRef]struct{}),
		tags:       make(map[string]string),
		savedTags:  remembered[SettingTags],
		unfolded:   make(map[api.SessionRef]bool),
		previews:   make(map[previewKey]Preview),
		previewing: make(map[previewKey]bool),
		creating:   createFlow{daemon: deps.Daemon},
	}
	c.tags = restoredTags(c.savedTags)
	c.replaceRows(initial)
	c.applyPreferences(remembered)
	return c
}

func (c *Core) applyPreferences(settings map[string]string) {
	c.sortOrder = sortorder.Parse(settings[SettingSort])
	c.category = c.tabs.Selected(settings[SettingCategory])
	c.previewShown = settings[SettingPreview] != "off"
	c.previewReply = settings[SettingPreviewText] == "agent"
	c.applyFacetPreferences(settings)
}

// Rows is every visible Session, most recently attached first. Callers must
// not change it.
func (c *Core) Rows() []api.Session { return c.rows }

// CategoryRows is the active tab's Sessions in Sort Order.
func (c *Core) CategoryRows() []api.Session {
	rows := make([]api.Session, 0, len(c.rows))
	for _, row := range c.rows {
		if c.categoryOf(row) == c.category {
			rows = append(rows, row)
		}
	}
	return SortRows(rows, c.sortOrder)
}

// Categories lists the configured Categories in order.
func (c *Core) Categories() []string { return slices.Clone(c.tabs.names) }

// ActiveCategory is the Category being shown.
func (c *Core) ActiveCategory() string { return c.category }

// Tabs includes the read-only fallback only while a visible session needs it.
func (c *Core) Tabs() []string { return slices.Clone(c.tabs.shown) }

// categoryOf is the tab session is under.
func (c *Core) categoryOf(session api.Session) string {
	return c.facets.Of(session.Facets, api.FacetCategory)[0]
}

// UnknownCategory reports whether session's Category is not configured.
func (c *Core) UnknownCategory(session api.Session) bool {
	return c.facets.Unlisted(session.Facets, api.FacetCategory)
}

func (c *Core) SortOrder() sortorder.Order { return c.sortOrder }

// Tag is a Session's quick-jump tag.
func (c *Core) Tag(ref api.SessionRef) string { return c.tags[ref.String()] }

// Status is the icons of the agents in a Session's panes.
func (c *Core) Status(row api.Session) string { return present.Status(row, c.agents) }

// Agents are the coding agents running in every host's panes. Callers must
// not change it.
func (c *Core) Agents() []api.Agent { return c.agents }

// PaneAgents are the agents by the pane each runs in, indexed as the list
// arrives so a view names every window without scanning them all.
func (c *Core) PaneAgents() present.PaneAgents { return c.paneAgents }

// HostStates is the state of every remote Host's link.
func (c *Core) HostStates() []api.HostState { return c.hostStates }

// CapabilitiesOf returns the policy last reported by the owning host.
func (c *Core) CapabilitiesOf(host string) *api.Capabilities {
	if host == "" || host == "local" {
		return c.capabilities
	}
	for _, peer := range c.hostStates {
		if peer.Name == host {
			return peer.Capabilities
		}
	}
	return nil
}

func (c *Core) HasAutomationHost() bool {
	if c.capabilities == nil || c.capabilities.Automations {
		return true
	}
	return slices.ContainsFunc(c.hostStates, func(peer api.HostState) bool {
		return peer.Capabilities == nil || peer.Capabilities.Automations
	})
}

// RemoteHosts lists the other hosts a Session can be created on.
func (c *Core) RemoteHosts() []string {
	names := make([]string, 0, len(c.hostStates))
	for _, state := range c.hostStates {
		names = append(names, state.Name)
	}
	return names
}

// Removing is the set of Sessions with a Removal pending. Callers must not
// change it.
func (c *Core) Removing() map[api.SessionRef]struct{} { return c.removals }

// Busy reports whether a foreground operation is in flight.
func (c *Core) Busy() bool { return c.operation.kind != operationIdle }

// Idle reports that nothing is in flight.
func (c *Core) Idle() bool { return !c.Busy() && len(c.removals) == 0 }

// Blocked reports whether action must be ignored right now.
func (c *Core) Blocked(action Action) bool {
	return blocked(action, c.Busy(), len(c.removals) > 0)
}

// Apply folds a finished Task's Event into the Core's state. It reports false
// for an Event that no longer matches what is in flight, which a view must
// ignore.
func (c *Core) Apply(event Event) bool {
	switch ev := event.(type) {
	case SwitchFinished:
		if c.operation.kind != operationSwitching || c.operation.ref != ev.Ref {
			return false
		}
		// A successful switch leaves the operation set: the view closes,
		// unless it has a warning to show.
		if ev.Err != nil || ev.Warning != "" {
			c.operation = operation{}
		}
	case CreateFinished, ForkFinished:
		if c.operation.kind != operationCreating {
			return false
		}
		c.operation = operation{}
	case RecoveryFinished:
		if c.operation.kind != operationRecovering {
			return false
		}
		c.operation = operation{}
	case RestartFinished:
		if c.operation.kind != operationRestarting {
			return false
		}
		c.operation = operation{}
		if ev.Refreshed {
			c.replaceRows(ev.Current)
		}
	case ResumeFinished:
		if c.operation.kind != operationResuming {
			return false
		}
		c.operation = operation{}
	case CategoryMoved:
		if c.operation.kind != operationMovingCategory || c.operation.ref != ev.Ref {
			return false
		}
		c.operation = operation{}
		if ev.Refreshed {
			c.replaceRows(ev.Current)
		}
	case RemovalFinished:
		if _, found := c.removals[ev.Outcome.Ref]; !found {
			return false
		}
		delete(c.removals, ev.Outcome.Ref)
		if ev.Outcome.Refreshed {
			c.replaceRows(ev.Outcome.Current)
		}
	case SnapshotChanged:
		c.replaceRows(ev.Current)
		if ev.Preferences != nil {
			c.applyPreferences(ev.Preferences)
		}
		c.answerListed()
		c.dropGone()
	case MetadataRefreshed:
		c.refreshingMetadata = false
		for _, entry := range ev.Result.Sessions {
			if entry.Error == "" {
				c.recordLookups(EnrichFinished{Ref: entry.Ref, shortID: entry.ShortID, Result: entry.Result})
			}
		}
	case EnrichFinished:
		return ev.generation == c.lookupGeneration && c.recordLookups(ev)
	case SkillsLoaded:
		if ev.request != c.skills.request {
			return false
		}
		c.skills.loaded = &ev
	case ModelsLoaded, ChoicesLoaded:
		return c.creating.apply(ev)
	case PreviewLoaded:
		c.recordPreview(ev)
	case AgentMarked:
		c.applyMarked(ev)
	case ReplySent:
		c.rememberFailedReply(ev)
	case AnswerRead, AnswerRefreshed, AnswerSent:
		return c.applyAnswer(ev)
	case AutomationsLoaded:
		c.applyAutomations(ev)
	case RunsLoaded:
		if ev.load != c.automations.runsLoad {
			return false
		}
		c.applyRuns(ev)
	}
	return true
}

func (c *Core) replaceRows(current api.SessionList) {
	c.facets = present.NewFacets(current.Facets)
	c.setRows(current.Visible())
	t := newTabs(c.facets, c.rows)
	if !slices.Equal(t.names, c.tabs.names) {
		c.CancelChoice()
	}
	c.tabs = t
	c.category = t.Selected(c.category)
	c.hostStates, c.capabilities = current.HostStates, current.Capabilities
	c.agents = current.Agents
	c.paneAgents = present.IndexAgents(c.agents)
	c.inboxRows = nil
	c.prunePreviews()
}

// Every row gets a quick-jump tag, the one it had if it had one.
func (c *Core) setRows(rows []api.Session) {
	c.rows = append([]api.Session(nil), rows...)
	c.inboxRows = nil
	present.ByRecency(c.rows)
	keys := make([]string, len(c.rows))
	for index := range c.rows {
		c.applyLookups(&c.rows[index])
		keys[index] = c.rows[index].Ref().String()
	}
	c.tags = quickjump.AssignStable(keys, c.tags)
}

// restoredTags are the remembered tags a quick-jump key could type, each
// used once; the rest are dropped and given anew, since anyone who may call
// ui.set could have stored them.
func restoredTags(saved string) map[string]string {
	var stored map[string]string
	_ = json.Unmarshal([]byte(saved), &stored)
	uses := make(map[string]int, len(stored))
	for _, tag := range stored {
		uses[tag]++
	}
	tags := make(map[string]string, len(stored))
	for ref, tag := range stored {
		if uses[tag] == 1 && quickjump.Valid(tag) {
			tags[ref] = tag
		}
	}
	return tags
}

// SaveTags remembers the tags of the Sessions shown now, for the next
// launch; it returns nil when they are what was last remembered.
func (c *Core) SaveTags() Task {
	shown := make(map[string]string, len(c.rows))
	for _, row := range c.rows {
		key := row.Ref().String()
		shown[key] = c.tags[key]
	}
	var saved map[string]string
	if json.Unmarshal([]byte(c.savedTags), &saved) == nil && maps.Equal(saved, shown) {
		return nil
	}
	encoded, err := json.Marshal(shown)
	if err != nil {
		return nil
	}
	c.savedTags = string(encoded)
	return func() Event {
		return TagsSaved{Err: c.remember(SettingTags, string(encoded))}
	}
}
