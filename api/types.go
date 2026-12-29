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
	Project string `json:"project,omitempty"`
	// Line is the line of work the Session's checkout is on: a Git branch.
	Line   string     `json:"line,omitempty"`
	Review LineReview `json:"review,omitzero"`
	Work   Work       `json:"work,omitzero"`
}

// Equal reports whether m and other say the same.
func (m Metadata) Equal(other Metadata) bool {
	return m.Project == other.Project && m.Line == other.Line && m.Work == other.Work && m.Review.equal(other.Review)
}

// Work is what a Session's checkout holds that others may not have. A count is
// left out when there is none and when it is not known, so none is a claim
// that everything is published.
type Work struct {
	// Base is the line the work will join.
	Base string `json:"base,omitempty"`
	// Uncommitted counts edited and new files, Ahead the commits no remote
	// has, and Behind the base's commits the line lacks.
	Uncommitted int `json:"uncommitted,omitempty"`
	Ahead       int `json:"ahead,omitempty"`
	Behind      int `json:"behind,omitempty"`
}

// OnlyHere reports whether losing the checkout would lose work.
func (w Work) OnlyHere() bool { return w.Uncommitted > 0 || w.Ahead > 0 }

// Checks is how the checks a review's host runs on it stand, all together.
type Checks string

const (
	ChecksNone    Checks = ""
	ChecksPending Checks = "pending"
	ChecksPassing Checks = "passing"
	ChecksFailing Checks = "failing"
)

// Verdict is what a review's reviewers say, all together.
type Verdict string

const (
	VerdictNone             Verdict = ""
	VerdictNeeded           Verdict = "needed"
	VerdictApproved         Verdict = "approved"
	VerdictChangesRequested Verdict = "changes-requested"
)

// ReviewState is where a review stands.
type ReviewState string

const (
	ReviewDraft  ReviewState = "draft"
	ReviewOpen   ReviewState = "open"
	ReviewMerged ReviewState = "merged"
	ReviewClosed ReviewState = "closed"
)

// LineReview is where others read a Session's line, in words any host of
// reviews has; the zero LineReview is none.
type LineReview struct {
	// ID is the host's own, which only it reads. Label is how it writes it,
	// such as #42, and Noun what it calls one, such as pull request.
	ID    string      `json:"id,omitempty"`
	Label string      `json:"label,omitempty"`
	Noun  string      `json:"noun,omitempty"`
	Title string      `json:"title,omitempty"`
	URL   string      `json:"url,omitempty"`
	State ReviewState `json:"state,omitempty"`
	// Base is the line it joins.
	Base    string  `json:"base,omitempty"`
	Verdict Verdict `json:"verdict,omitempty"`
	Checks  Checks  `json:"checks,omitempty"`
	// Failing names the checks that failed, and Comments counts the
	// reviewers' comments still open.
	Failing  []string     `json:"failing,omitempty"`
	Comments int          `json:"comments,omitempty"`
	Stack    *ReviewStack `json:"stack,omitempty"`
}

func (r LineReview) equal(other LineReview) bool {
	if (r.Stack == nil) != (other.Stack == nil) || r.Stack != nil && *r.Stack != *other.Stack {
		return false
	}
	return r.ID == other.ID && r.Label == other.Label && r.Noun == other.Noun && r.Title == other.Title && r.URL == other.URL &&
		r.State == other.State && r.Base == other.Base && r.Verdict == other.Verdict && r.Checks == other.Checks &&
		r.Comments == other.Comments && slices.Equal(r.Failing, other.Failing)
}

// ReviewStack is a review's place in a chain of reviews, each joining the one
// below. Root is the bottom one's ID, which every member shares.
type ReviewStack struct {
	Position int    `json:"position"`
	Total    int    `json:"total"`
	Root     string `json:"root"`
	// Below and Above are its neighbors.
	Below ReviewLink `json:"below,omitzero"`
	Above ReviewLink `json:"above,omitzero"`
}

// ReviewLink is another review: its label, and its address when known.
type ReviewLink struct {
	Label string `json:"label"`
	URL   string `json:"url,omitempty"`
}

// Found reports whether there is a review.
func (r LineReview) Found() bool { return r.ID != "" }

// Called is what the review's host calls one, or "review" when it is unknown.
func (r LineReview) Called() string {
	if r.Noun == "" {
		return "review"
	}
	return r.Noun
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

// Checkout is the source-control state of a Session's first pane.
type Checkout struct {
	RemoteURL string `json:"remote_url"`
	Line      string `json:"line"`
	// UpstreamRemote is the upstream remote's URL, or its name when the name
	// is itself a URL; it is empty for an upstream in the same repository.
	UpstreamRemote string `json:"upstream_remote,omitempty"`
	// UpstreamLine is the line tracked there, and UpstreamRef what is tracked
	// in the source control's own words, which a review's host may read.
	UpstreamLine string `json:"upstream_line,omitempty"`
	UpstreamRef  string `json:"upstream_ref,omitempty"`
	// DefaultLine is the repository's default line, when known.
	DefaultLine string `json:"default_line,omitempty"`
}

// Pairing is a host allowed to use this daemon over the network, without
// its token.
type Pairing struct {
	ID      string      `json:"id"`
	Label   string      `json:"label"`
	Kind    PairingKind `json:"kind,omitempty"`
	Created time.Time   `json:"created"`
}
