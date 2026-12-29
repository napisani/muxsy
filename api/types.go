package api

import (
	"slices"
	"strings"
	"time"
)

// LocalHost is the host every daemon lists its own Sessions under.
const LocalHost = "local"

// SessionRef names a Session: the host it is on and its multiplexer id there.
type SessionRef struct {
	Host string `json:"host"`
	ID   string `json:"id"`
}

func (r SessionRef) String() string { return r.Host + "/" + r.ID }

// Remote reports whether the Session is another host's.
func (r SessionRef) Remote() bool { return r.Host != LocalHost }

// Freshness says how current a Session's row is.
type Freshness uint8

const (
	// Live rows are this host's, or come over a live link to their Host.
	Live Freshness = iota
	// Stored is a linked Host not reached yet.
	Stored
	// Stale rows are a Host's last known, while its link is down.
	Stale
)

// Session is one multiplexer session on a host.
type Session struct {
	Host string `json:"host"`
	// Instance is the multiplexer server holding the Session.
	Instance string `json:"instance,omitempty"`
	// ShortID is the id the Session's daemon minted; with the Host it is the
	// Session's address.
	ShortID      string    `json:"short_id,omitempty"`
	ID           string    `json:"id"`
	Name         string    `json:"name"`
	LastAttached string    `json:"last_attached"`
	Category     string    `json:"category,omitempty"`
	Alert        string    `json:"alert,omitempty"`
	Metadata     Metadata  `json:"metadata"`
	Freshness    Freshness `json:"freshness"`
	// Labels are a person's key=value tags, and Facets the values the Session
	// is filtered and grouped by, its agents' aside (4.2).
	Labels map[string]string   `json:"labels,omitempty"`
	Facets map[string][]string `json:"facets,omitempty"`
	// Hidden is set when a session.listing hook leaves the Session unlisted.
	Hidden bool `json:"hidden,omitempty"`
	// ScannedAt is when a remote row's Host last answered; zero for local rows.
	ScannedAt time.Time `json:"scanned_at"`
	// Windows are in multiplexer order.
	Windows []Window `json:"windows,omitempty"`
}

func (s Session) Ref() SessionRef { return SessionRef{Host: s.Host, ID: s.ID} }

// Window is one window of a Session.
type Window struct {
	ID    string `json:"id"`
	Index int    `json:"index"`
	Name  string `json:"name"`
	// Active is true for the window its Session shows.
	Active bool   `json:"active"`
	Panes  []Pane `json:"panes"`
	// Size is the window's, in cells, and Layout how its panes are split;
	// both are left out when the multiplexer reports none (3.10).
	Size   *Size   `json:"size,omitempty"`
	Layout *Layout `json:"layout,omitempty"`
}

// Pane is one pane of a Window. Active is the pane its window shows as
// selected; Dir and Program are its working directory and the name of its
// foreground program, left out when unknown; Rect places it in its window
// (3.10).
type Pane struct {
	ID      string         `json:"id"`
	Active  bool           `json:"active,omitempty"`
	Dead    bool           `json:"dead,omitempty"`
	Failure *LaunchFailure `json:"failure,omitempty"`
	Dir     string         `json:"dir,omitempty"`
	Program string         `json:"program,omitempty"`
	Rect    *Rect          `json:"rect,omitempty"`
}

// Size is a width and a height in cells.
type Size struct {
	Width  int `json:"width"`
	Height int `json:"height"`
}

// Rect places a pane in its window, in cells.
type Rect struct {
	Left   int `json:"left"`
	Top    int `json:"top"`
	Width  int `json:"width"`
	Height int `json:"height"`
}

// Layout is a pane, by its id, or a split of two layouts: the second beside
// the first when Horizontal, else below it, taking Percent of the whole (3.10).
type Layout struct {
	Pane       string  `json:"pane,omitempty"`
	Horizontal bool    `json:"horizontal,omitempty"`
	Percent    int     `json:"percent,omitempty"`
	First      *Layout `json:"first,omitempty"`
	Second     *Layout `json:"second,omitempty"`
}

// Metadata is what the lookups found for a Session's checkout.
type Metadata struct {
	Project     string      `json:"project,omitempty"`
	Branch      string      `json:"branch,omitempty"`
	PullRequest PullRequest `json:"pull_request"`
}

// CheckStatus is a pull request's combined CI checks.
type CheckStatus string

const (
	ChecksNone    CheckStatus = ""
	ChecksPending CheckStatus = "pending"
	ChecksPassing CheckStatus = "passing"
	ChecksFailing CheckStatus = "failing"
)

// ReviewStatus is a pull request's review decision.
type ReviewStatus string

const (
	ReviewNone             ReviewStatus = ""
	ReviewRequired         ReviewStatus = "required"
	ReviewApproved         ReviewStatus = "approved"
	ReviewChangesRequested ReviewStatus = "changes-requested"
)

// PullRequest is the GitHub pull request associated with a Session's branch.
type PullRequest struct {
	Found         bool         `json:"found"`
	Number        int          `json:"number,omitempty"`
	Title         string       `json:"title,omitempty"`
	URL           string       `json:"url,omitempty"`
	State         string       `json:"state,omitempty"`
	Draft         bool         `json:"draft,omitempty"`
	Checks        CheckStatus  `json:"checks,omitempty"`
	Review        ReviewStatus `json:"review,omitempty"`
	StackPosition int          `json:"stack_position,omitempty"`
	StackTotal    int          `json:"stack_total,omitempty"`
	// StackRoot is the number of the stack's bottom pull request, shared by every member.
	StackRoot int `json:"stack_root,omitempty"`
}

// HostState is the state of the link to a remote Host.
type HostState struct {
	Name      string    `json:"name"`
	Freshness Freshness `json:"freshness"`
	ScannedAt time.Time `json:"scanned_at"`
	// Err is the reason this launch's refresh failed.
	Err          string        `json:"error,omitempty"`
	Capabilities *Capabilities `json:"capabilities,omitempty"`
	// Terminals is set when a browser may stream the host's panes through the
	// daemon that lists it (4.3).
	Terminals bool `json:"terminals,omitempty"`
}

// SessionList is session.list's result: every host's Sessions, with the ones
// session.listing hooks hide marked, the categories init.lua configures, and
// problems a view should show, such as an init.lua that failed to load.
type SessionList struct {
	All        []Session `json:"all"`
	Categories []string  `json:"categories"`
	// Facets define the built-in facets (4.2).
	Facets       []Facet       `json:"facets,omitempty"`
	HostStates   []HostState   `json:"host_states"`
	Warnings     []string      `json:"warnings,omitempty"`
	Capabilities *Capabilities `json:"capabilities,omitempty"`
	// Agents are the coding agents running in every host's panes.
	Agents []Agent `json:"agents,omitempty"`
}

// UncategorizedLabel avoids hiding a declared category with the same name.
func UncategorizedLabel(categories []string) string {
	name := "Uncategorized"
	for slices.ContainsFunc(categories, func(c string) bool { return strings.EqualFold(c, name) }) {
		name += " (missing)"
	}
	return name
}

// Visible is All without the Hidden Sessions, in order.
func (l SessionList) Visible() []Session {
	visible := make([]Session, 0, len(l.All))
	for _, session := range l.All {
		if !session.Hidden {
			visible = append(visible, session)
		}
	}
	return visible
}

// AgentState is what an agent is doing.
type AgentState string

const (
	AgentWorking          AgentState = "working"
	AgentAwaitingApproval AgentState = "awaiting_approval"
	AgentAwaitingInput    AgentState = "awaiting_input"
	AgentSettled          AgentState = "settled"
	AgentUnknown          AgentState = "unknown"
	AgentExited           AgentState = "exited"
	// AgentBlocked is an agent its screen shows waiting on something no
	// report named, such as a plugin's dialog (3.8).
	AgentBlocked AgentState = "blocked"
)

// Asking reports whether an agent in s waits on someone, which agent.input
// answers.
func (s AgentState) Asking() bool {
	return s == AgentAwaitingApproval || s == AgentAwaitingInput || s == AgentBlocked
}

// AgentOutcome is how a settled agent's last turn ended.
type AgentOutcome string

const (
	OutcomeOK      AgentOutcome = "ok"
	OutcomeAborted AgentOutcome = "aborted"
	OutcomeErrored AgentOutcome = "errored"
)

// Agent is a coding agent running in a pane.
type Agent struct {
	Features  *AgentFeatures `json:"features,omitempty"`
	Resources AgentResources `json:"resources,omitzero"`
	ID        string         `json:"id"`
	// Identity is the durable agent this run belongs to, such as g3, which
	// outlives the run and resumes with agent.resume (3.38).
	Identity string `json:"identity,omitempty"`
	// Initiator is who started the agent, and Labels its labels (3.39).
	Initiator *Initiator        `json:"initiator,omitempty"`
	Labels    map[string]string `json:"labels,omitempty"`
	// Facets are the values the agent is filtered and grouped by, its
	// session's aside (4.2).
	Facets map[string][]string `json:"facets,omitempty"`
	// Host is the host the agent runs on, set on agents relayed from another
	// host's daemon.
	Host    string       `json:"host,omitempty"`
	Kind    string       `json:"kind"`
	Session string       `json:"session"`
	Pane    string       `json:"pane"`
	PID     int          `json:"pid,omitempty"`
	State   AgentState   `json:"state"`
	Outcome AgentOutcome `json:"outcome,omitempty"`
	// Model and Effort are the run's last native reports, independently
	// optional. SelectionSince is when this combination was first seen (3.49).
	Model          string        `json:"model,omitempty"`
	Effort         string        `json:"effort,omitempty"`
	SelectionSince time.Time     `json:"selection_since,omitzero"`
	Activity       AgentActivity `json:"activity,omitzero"`
	// Source is what last told the daemon the agent's state: hook, screen,
	// liveness or started.
	Source string    `json:"source"`
	Since  time.Time `json:"since"`
	// Restored is set for an agent read back after a daemon restart, until it
	// reports again.
	Restored bool `json:"restored,omitempty"`
	// Attention is what the agent needs from a person (3.11). A peer older
	// than 3.11 sends none.
	Attention *Attention `json:"attention,omitempty"`
}

// AgentActivity holds owning-host observations (3.49). The last turn can
// have a known end but no known start. Since on the agent times its state.
type AgentActivity struct {
	TurnStarted  time.Time `json:"turn_started,omitzero"`
	LastStarted  time.Time `json:"last_started,omitzero"`
	LastEnded    time.Time `json:"last_ended,omitzero"`
	LastActivity time.Time `json:"last_activity,omitzero"`
	LastTool     string    `json:"last_tool,omitempty"`
	ToolAt       time.Time `json:"tool_at,omitzero"`
	QueuedSince  time.Time `json:"queued_since,omitzero"`
}

// AttentionStatus is what an agent needs from a person.
type AttentionStatus string

const (
	// AttentionNeedsYou is an agent that asks, or whose last turn failed and
	// has not been seen.
	AttentionNeedsYou AttentionStatus = "needs_you"
	// AttentionUnread is one that came to rest after a turn that ended well,
	// or exited, since it was seen.
	AttentionUnread  AttentionStatus = "unread"
	AttentionWorking AttentionStatus = "working"
	// AttentionIdle is one with nothing to look at.
	AttentionIdle AttentionStatus = "idle"
	// AttentionSnoozed and AttentionSettled are ones a person hid.
	AttentionSnoozed AttentionStatus = "snoozed"
	AttentionSettled AttentionStatus = "settled"
)

// AttentionReason says why an agent is needs_you or unread.
type AttentionReason string

const (
	ReasonAsking   AttentionReason = "asking"
	ReasonFailed   AttentionReason = "failed"
	ReasonFinished AttentionReason = "finished"
	ReasonExited   AttentionReason = "exited"
)

// Attention is an agent's status and the marks a person set on it. It holds
// statuses and times only, so it changes when something happens, not as the
// clock runs.
type Attention struct {
	Status AttentionStatus `json:"status"`
	Reason AttentionReason `json:"reason,omitempty"`
	// ReturnedAt is when the agent last changed state, which sorts an inbox.
	ReturnedAt   time.Time `json:"returned_at"`
	SeenAt       time.Time `json:"seen_at,omitzero"`
	SettledAt    time.Time `json:"settled_at,omitzero"`
	SnoozedUntil time.Time `json:"snoozed_until,omitzero"`
	Pinned       bool      `json:"pinned,omitempty"`
}

// Known reports whether status is one this build knows.
func (s AttentionStatus) Known() bool {
	switch s {
	case AttentionNeedsYou, AttentionUnread, AttentionWorking, AttentionIdle, AttentionSnoozed, AttentionSettled:
		return true
	}
	return false
}

// Known reports whether reason is one this build knows, or none.
func (r AttentionReason) Known() bool {
	switch r {
	case "", ReasonAsking, ReasonFailed, ReasonFinished, ReasonExited:
		return true
	}
	return false
}

// Send is a message to an agent and how far its delivery got.
type Send struct {
	ID    string `json:"id"`
	Agent string `json:"agent"`
	Pane  string `json:"pane"`
	Kind  string `json:"kind"`
	Text  string `json:"text"`
	// State is one of the Send states below; Reason says why it is held or
	// dropped.
	State  string `json:"state"`
	Reason string `json:"reason,omitempty"`
	// From is the agent that sent it, empty for a person.
	From string `json:"from,omitempty"`
	// Message is what its sender wrote; Text may wrap it in more (3.45).
	Message string `json:"message,omitempty"`
	// Via is what a person sent it through, such as a widget's title (3.45).
	Via string `json:"via,omitempty"`
	// Widget is the id of the widget it was sent from (3.45).
	Widget string `json:"widget,omitempty"`
	// Automation is the one that sent it (3.45).
	Automation string    `json:"automation,omitempty"`
	Created    time.Time `json:"created"`
	Updated    time.Time `json:"updated"`
	// Dismissible is an indeterminate Send a person has not dismissed with
	// agent.unsend (4.1).
	Dismissible bool `json:"dismissible,omitempty"`
}

// A Send's states: queued is accepted, held waits behind a busy agent or a
// draft, submitting and submitted are its delivery, indeterminate may not
// have reached the agent, dropped was given up on, and removed was taken off
// the queue by a person (3.45).
const (
	SendQueued        = "queued"
	SendHeld          = "held"
	SendSubmitting    = "submitting"
	SendSubmitted     = "submitted"
	SendIndeterminate = "indeterminate"
	SendDropped       = "dropped"
	SendRemoved       = "removed"
)

// Queue is what an agent has yet to take, oldest first.
type Queue struct {
	Sends []Send `json:"sends"`
}

// Sender is the agent a message is from.
type Sender struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Session string `json:"session"`
	Host    string `json:"host"`
	// Identity is the sending run's durable agent, when it has one (3.39).
	Identity string `json:"identity,omitempty"`
}

// Created is a Session session.create made.
type Created struct {
	ID       string   `json:"id"`
	Name     string   `json:"name"`
	Warnings []string `json:"warnings,omitempty"`
}

// Removed is one finished removal: the list after it when Refreshed, the
// hooks' warnings, and why it failed, if it did.
type Removed struct {
	// Client identifies the local popup's terminal after its session goes away.
	Client    string      `json:"client,omitempty"`
	Ref       SessionRef  `json:"ref"`
	Current   SessionList `json:"current"`
	Refreshed bool        `json:"refreshed"`
	Warnings  []string    `json:"warnings,omitempty"`
	Failure   string      `json:"failure,omitempty"`
}

// Spawned is an agent agent.spawn started.
type Spawned struct {
	Agent   string `json:"agent"`
	Session string `json:"session"`
	// SessionName is the new session's name, when spawn made one.
	SessionName string `json:"session_name,omitempty"`
	Pane        string `json:"pane"`
	Dir         string `json:"dir"`
	// Worktree is the worktree the agent works in, when spawn made one or a
	// hook supplied it.
	Worktree string `json:"worktree,omitempty"`
	// Send is the first prompt's send id, held until the agent is ready.
	Send     string   `json:"send,omitempty"`
	Warnings []string `json:"warnings,omitempty"`
}

// AuditEntry is one thing an agent did through the daemon.
type AuditEntry struct {
	Time time.Time `json:"time"`
	// Agent is the acting agent's id, Kind its program and Pane where it runs.
	Agent string `json:"agent"`
	Kind  string `json:"kind"`
	Pane  string `json:"pane"`
	// Action is the method called, such as send or session.remove.
	Action string `json:"action"`
	Target string `json:"target,omitempty"`
	Detail string `json:"detail,omitempty"`
	// Error is why the action failed, empty when it succeeded.
	Error string `json:"error,omitempty"`
}

// AuditFilter is audit.query's params.
type AuditFilter struct {
	Agent  string    `json:"agent,omitempty"`
	Action string    `json:"action,omitempty"`
	Since  time.Time `json:"since,omitzero"`
	// Limit keeps the newest entries; zero keeps all.
	Limit int `json:"limit,omitempty"`
}

// GitFacts are the Git state of a Session's first pane.
type GitFacts struct {
	RemoteURL string `json:"remote_url"`
	Branch    string `json:"branch"`
	// UpstreamRemote is the upstream remote's URL, or its name when the name
	// is itself a URL; it is empty for an upstream in the same repository.
	UpstreamRemote string `json:"upstream_remote,omitempty"`
	// UpstreamRef is the branch's merge ref, such as refs/pull/12/head, or
	// empty when the branch tracks nothing.
	UpstreamRef string `json:"upstream_ref,omitempty"`
	// DefaultBranch is the repository's default branch, when known (3.45).
	DefaultBranch string `json:"default_branch,omitempty"`
}

// Pairing is a host allowed to use this daemon over the network, without
// its token.
type Pairing struct {
	ID      string      `json:"id"`
	Label   string      `json:"label"`
	Kind    PairingKind `json:"kind,omitempty"`
	Created time.Time   `json:"created"`
}
