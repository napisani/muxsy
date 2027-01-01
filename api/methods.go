package api

import (
	"encoding/json"
	"errors"
	"strings"
	"time"
)

const (
	MethodSessionList         = "session.list"
	MethodSessionSwitch       = "session.switch"
	MethodSessionCreate       = "session.create"
	MethodSessionRemove       = "session.remove"
	MethodSessionSet          = "session.set"
	MethodSessionEnrich       = "session.enrich"
	MethodRefreshMetadata     = "session.refresh_metadata"
	MethodSessionRecover      = "session.recover"
	MethodSessionPreview      = "session.preview"
	MethodSessionChanges      = "session.changes"
	MethodSessionFiles        = "session.files"
	MethodSessionFile         = "session.file"
	MethodSessionSearch       = "session.search"
	MethodSessionCancelSearch = "session.cancel_search"
	MethodSessionDiff         = "session.diff_context"
	MethodSubscribe           = "events.subscribe"
	// MethodUIGet and MethodUISet keep each client's own settings, which the
	// daemon stores without reading them.
	// MethodUIConfig reads a client's opaque Lua configuration.
	MethodUIConfig    = "ui.config"
	MethodUIGet       = "ui.get"
	MethodUISet       = "ui.set"
	MethodUIFeedback  = "ui.feedback"
	MethodWebPlugins  = "web.plugins"
	MethodWidgetOpen  = "widget.open"
	MethodWidgetUse   = "widget.use"
	MethodWidgetList  = "widget.list"
	MethodWidgetState = "widget.state"
	// MethodWidgetMerge merges a patch into a widget's state for an agent,
	// MethodWidgetFrames lists the frames that have one open and
	// MethodWidgetRun runs code in one. A browser holds MethodWidgetAttend
	// for each frame and answers with MethodWidgetAnswer (6.0).
	MethodWidgetMerge  = "widget.merge"
	MethodWidgetFrames = "widget.frames"
	MethodWidgetRun    = "widget.run"
	MethodWidgetAttend = "widget.attend"
	MethodWidgetAnswer = "widget.answer"
	// MethodWidgetPin copies a Session's widget to its host's Home, where
	// MethodWidgetPinned lists it until MethodWidgetUnpin removes it (6.0).
	MethodWidgetPin           = "widget.pin"
	MethodWidgetPinned        = "widget.pinned"
	MethodWidgetUnpin         = "widget.unpin"
	MethodWidgetSave          = "widget.save"
	MethodWidgetRemove        = "widget.remove"
	MethodWidgetLibraryRemove = "widget.library.remove"
	MethodWidgetTemplates     = "widget.templates"
	MethodWidgetRead          = "widget.read"
	MethodWidgetReport        = "widget.report"
	MethodPairCreate          = "pair.create"
	MethodPairList            = "pair.list"
	MethodPairRevoke          = "pair.revoke"
	// MethodSessionCheckout and MethodSessionCache serve another host's daemon,
	// which looks up this host's Sessions and keeps the answers here.
	MethodSessionCheckout = "session.checkout"
	MethodSessionCache    = "session.cache"
	// MethodClientRegister is called by attach-client, on its own host, just
	// before it becomes a tmux client; MethodClientSwitch by the daemon of
	// the host whose window shows that client.
	MethodClientRegister = "client.register"
	MethodClientSwitch   = "client.switch"
	// The orchestration methods: a message to an agent, its delivery, a wait
	// for the turn it started, an agent's screen or reply, and the record of
	// what agents did.
	MethodSend       = "agent.send"
	MethodSendStatus = "agent.send_status"
	MethodQueue      = "agent.queue"
	MethodUnsend     = "agent.unsend"
	MethodWait       = "agent.wait"
	MethodRead       = "agent.read"
	// MethodHistory reads an agent's conversation (5.1).
	MethodHistory = "agent.history"
	MethodSpawn   = "agent.spawn"
	// MethodFork starts a new agent on a copy of an agent's conversation
	// (3.12).
	MethodFork    = "agent.fork"
	MethodRestart = "agent.restart"
	// MethodStopped lists a host's agents that have no run, and
	// MethodResume starts one again on its conversation (3.38).
	MethodStopped    = "agent.stopped"
	MethodResume     = "agent.resume"
	MethodAgentKinds = "agent.kinds"
	// MethodAgentModels lists the models an agent kind can start on (3.7).
	MethodAgentModels = "agent.models"
	// MethodAgentSkills lists the skills discoverable for an agent (3.16).
	MethodAgentSkills = "agent.skills"
	// MethodInput presses keys or types text into a waiting agent's pane,
	// for a person answering it (3.8).
	MethodInput = "agent.input"
	// MethodMark sets what a person marks on an agent: seen, snooze, settle,
	// pin (3.11).
	MethodMark           = "agent.mark"
	MethodAuditQuery     = "audit.query"
	MethodFeedbackSubmit = "feedback.submit"
	MethodFeedbackIntent = "feedback.intent"
	// MethodEvent is the notification that carries one Event to a subscriber.
	MethodEvent = "events.event"
)

// Methods are every method the daemon serves, as hello's caps list them.
var Methods = []string{
	MethodSessionList, MethodSessionSwitch, MethodSessionCreate, MethodSessionRemove, MethodSessionSet, MethodSessionEnrich, MethodRefreshMetadata, MethodSessionRecover, MethodSessionPreview, MethodSessionChanges, MethodSessionFiles, MethodSessionFile, MethodSessionSearch, MethodSessionCancelSearch, MethodSessionDiff, MethodSubscribe,
	MethodUIConfig, MethodUIGet, MethodUISet, MethodUIFeedback,
	MethodWebPlugins, MethodPluginReport, MethodPluginNew, MethodPluginCall, MethodPluginTools, MethodPluginTool, MethodWidgetOpen, MethodWidgetUse, MethodWidgetList, MethodWidgetState, MethodWidgetMerge, MethodWidgetFrames, MethodWidgetRun, MethodWidgetAttend, MethodWidgetAnswer, MethodWidgetPin, MethodWidgetPinned, MethodWidgetUnpin, MethodWidgetSave, MethodWidgetRemove, MethodWidgetLibraryRemove, MethodWidgetTemplates, MethodWidgetRead, MethodWidgetReport,
	MethodPairCreate, MethodPairList, MethodPairRevoke,
	MethodSessionCheckout, MethodSessionCache, MethodClientRegister, MethodClientSwitch,
	MethodSend, MethodSendStatus, MethodQueue, MethodUnsend, MethodWait, MethodRead, MethodHistory, MethodInput, MethodMark, MethodSpawn, MethodFork, MethodRestart, MethodStopped, MethodResume, MethodAgentKinds, MethodAgentModels, MethodAgentSkills, MethodAuditQuery, MethodFeedbackSubmit, MethodFeedbackIntent,
	MethodRepoList, MethodRepoStatus, MethodRepoTrust, MethodRepoOpen,
	MethodWorktreeList, MethodWorktreeCreate, MethodWorktreeRemove, MethodWorktreeMerge,
	MethodWorktreeAdopt, MethodWorktreePrune, MethodWorktreeSetup, MethodWorktreeSetupDone,
	MethodAutomationAdd, MethodAutomationUpdate, MethodAutomationReport, MethodAutomationRemove, MethodAutomationSet, MethodAutomationRun, MethodAutomationList, MethodAutomationRuns,
	MethodHostCheck, MethodMeshStatus, MethodConfigShow, MethodConfigValidate, MethodConfigReload, MethodConfigTypes,
	MethodDocsList, MethodDocsRead,
	MethodRestoreRun, MethodRestoreDiscard,
}

// Caller names the client a method acts for. The daemon runs outside any
// terminal, so the caller names the client, or the pane or session it runs
// over and the daemon finds the client showing it.
type Caller struct {
	Client string `json:"client,omitempty"`
	Pane   string `json:"pane,omitempty"`
	// Session is for a caller in a tmux popup, which is no pane: tmux gives
	// it only the session its client shows. Params that embed Caller have a
	// session of their own, which a "session" key here would be lost under.
	Session string `json:"client_session,omitempty"`
	// Multiplexer is the one the caller runs in: "tmux", "rex" (3.13),
	// "zellij" or "wezterm" (3.40), so a daemon watching another refuses it
	// rather than misreading its ids.
	Multiplexer string `json:"multiplexer,omitempty"`
}

// CallerVariables are those CallerFrom reads, and the others each
// multiplexer sets in its terminals beside them: a process started for a
// caller but outside its terminal, such as a daemon, must not inherit them.
var CallerVariables = []string{
	"TMUX", "TMUX_PANE", "ZELLIJ", "ZELLIJ_SESSION_NAME", "ZELLIJ_PANE_ID",
	"REX_BLOCK", "REX_CLIENT", "REX_SESSION", "WEZTERM_PANE",
}

// CallerFrom is the caller a command is, from where it runs: in tmux, its
// pane, or in a popup the session in $TMUX ("socket,pid,session-number"); in
// a Zellij terminal, its pane, which Zellij numbers within its session, so
// "session:terminal_N"; in a Rex terminal, its block, and the app in
// $REX_CLIENT when a Rex action that started it named one; in a WezTerm
// pane, its pane. A multiplexer is asked before those it may run inside:
// tmux first, the terminal emulators last. Outside all of them it is empty.
func CallerFrom(getenv func(string) string) Caller {
	if pane := getenv("TMUX_PANE"); pane != "" {
		return Caller{Pane: pane, Multiplexer: "tmux"}
	}
	fields := strings.Split(getenv("TMUX"), ",")
	if len(fields) == 3 && fields[2] != "" && strings.Trim(fields[2], "0123456789") == "" {
		return Caller{Session: "$" + fields[2], Multiplexer: "tmux"}
	}
	if session, pane := getenv("ZELLIJ_SESSION_NAME"), getenv("ZELLIJ_PANE_ID"); session != "" && pane != "" && strings.Trim(pane, "0123456789") == "" {
		return Caller{Pane: session + ":terminal_" + pane, Multiplexer: "zellij"}
	}
	if block := getenv("REX_BLOCK"); block != "" {
		return Caller{Pane: block, Client: getenv("REX_CLIENT"), Multiplexer: "rex"}
	}
	if pane := getenv("WEZTERM_PANE"); pane != "" {
		return Caller{Pane: pane, Multiplexer: "wezterm"}
	}
	return Caller{}
}

// SessionSwitchParams moves the caller's client to Session, a multiplexer
// session id, showing its Window when one is named.
type SessionSwitchParams struct {
	Session string `json:"session"`
	// Host, ShortID and Name name another host's Session, which its daemon
	// checks is still the one picked.
	Host    string `json:"host,omitempty"`
	ShortID string `json:"short_id,omitempty"`
	Name    string `json:"name,omitempty"`
	// Window is the id of one of the Session's windows, which becomes the one
	// it shows.
	Window string `json:"window,omitempty"`
	Caller
}

// SessionPreviewParams reads the active pane of one of Host's Sessions: of
// Window when one is named, else of the window the Session shows. Session is
// its short id or multiplexer id. The result is a SessionPreview.
type SessionPreviewParams struct {
	Host    string `json:"host,omitempty"`
	Session string `json:"session"`
	Window  string `json:"window,omitempty"`
	// Pane reads that pane of the session instead of a window's active one (3.37).
	Pane string `json:"pane,omitempty"`
}

// SessionPreview is a pane's visible screen as the multiplexer captured it,
// colors as escape sequences.
type SessionPreview struct {
	Pane   string `json:"pane"`
	Screen string `json:"screen"`
}

// SessionCreateParams creates a Session named Name on Host; an empty Host is
// the daemon's own. The result is a Created.
type SessionCreateParams struct {
	Host string `json:"host,omitempty"`
	Name string `json:"name"`
	// Dir is where the session starts, absolute on its host; empty is that
	// host's home directory.
	Dir string `json:"dir,omitempty"`
	// Unique takes Name, or Name with the first "-N" no session of the host
	// has; the result names the session made.
	Unique bool `json:"unique,omitempty"`
}

// SessionRemoveParams removes Session, first moving the caller's client away
// if it shows it. Name is the name the caller saw, which must still be the
// Session's. The result is a Removed.
type SessionRemoveParams struct {
	Session SessionRef `json:"session"`
	Name    string     `json:"name"`
	Caller
}

// The settings session.set changes.
const (
	SettingCategory = "category"
	// SettingLabel sets one label, as key=value; key= removes it (4.2).
	SettingLabel         = "label"
	SettingAlert         = "alert"
	SettingRemoveBlocked = "remove-blocked"
)

// SessionSetParams changes one setting of the Session at an address: its
// short id or name, optionally after its host. An empty Value clears it.
type SessionSetParams struct {
	Session string `json:"session"`
	// Setting is SettingCategory, SettingAlert or SettingRemoveBlocked.
	Setting string `json:"setting"`
	Value   string `json:"value"`
}

// SessionEnrichParams looks up a Session's project and review, on this
// host or another; Name is what the caller shows it as.
type SessionEnrichParams struct {
	Host    string `json:"host"`
	ShortID string `json:"short_id"`
	Name    string `json:"name"`
	// Force bypasses a fresh cached answer.
	Force bool `json:"force,omitempty"`
}

// SessionEnrichResult is each lookup's answer, and the Session's Metadata
// with every answer applied.
type SessionEnrichResult struct {
	Lookups  []Lookup `json:"lookups"`
	Metadata Metadata `json:"metadata"`
}

// MetadataRefresh reports the sessions checked by one manual pass.
type MetadataRefresh struct {
	AlreadyRunning bool               `json:"already_running"`
	Sessions       []RefreshedSession `json:"sessions"`
	Failed         int                `json:"failed"`
}

type RefreshedSession struct {
	Ref     SessionRef          `json:"ref"`
	ShortID string              `json:"short_id"`
	Result  SessionEnrichResult `json:"result"`
	Error   string              `json:"error,omitempty"`
}

// LookupState is where one lookup stands for a Session.
type LookupState string

const (
	LookupUnknown LookupState = "unknown"
	LookupAbsent  LookupState = "absent"
	LookupPresent LookupState = "present"
	LookupStale   LookupState = "stale"
	LookupFailed  LookupState = "failed"
)

// Lookup is one lookup's answer; Applied when it wrote into the Metadata.
type Lookup struct {
	Name    string      `json:"name"`
	State   LookupState `json:"state"`
	Error   string      `json:"error,omitempty"`
	Applied bool        `json:"applied,omitempty"`
}

// UIGetParams names the UI for ui.get (remembered state) or ui.config
// (operator configuration).
type UIGetParams struct {
	UI string `json:"ui"`
}

// UISetParams stores one of the settings a client keeps under the name UI.
// An empty Value removes it.
type UISetParams struct {
	UI    string `json:"ui"`
	Key   string `json:"key"`
	Value string `json:"value"`
}

// SessionCheckoutParams names one of the daemon's own Sessions by short id, with
// the name the caller shows it as.
type SessionCheckoutParams struct {
	Session string `json:"session"`
	Name    string `json:"name"`
}

// SessionCheckoutResult is the checkout of a Session's first pane and the
// answers cached for it.
type SessionCheckoutResult struct {
	Checkout Checkout `json:"checkout"`
	// Found is false when the pane is not in a checkout with an origin.
	Found   bool   `json:"found"`
	Project string `json:"project,omitempty"`
	Review  string `json:"review,omitempty"`
}

// The answers session.cache keeps.
const (
	CacheProject = "project"
	CacheReview  = "review"
)

// SessionCacheParams keeps a looked-up answer for one of the daemon's own
// Sessions; Key is CacheProject or CacheReview.
type SessionCacheParams struct {
	Session string `json:"session"`
	Name    string `json:"name"`
	Key     string `json:"key"`
	Value   string `json:"value"`
}

// ClientRegisterParams says the process PID is about to become the tmux
// client of the host window ID.
type ClientRegisterParams struct {
	ID  string `json:"id"`
	PID int    `json:"pid"`
}

// ClientRegisterResult is the Session the client attaches to: the one it
// last showed, or the landing session.
type ClientRegisterResult struct {
	Session string `json:"session"`
}

// ClientSwitchParams shows one of the daemon's own Sessions in the host
// window ID.
type ClientSwitchParams struct {
	ID      string `json:"id"`
	Session string `json:"session"`
	Name    string `json:"name"`
	// Window is the id of the Session's window to show.
	Window string `json:"window,omitempty"`
}

// SendParams is a message for an agent: its id ("a3"), a session holding
// one agent, or either after another host's name ("supermicro/a3"). The
// result is a Send.
type SendParams struct {
	// Agent is a run (a3), its pane, a session with one agent, or an
	// identity (g3, 3.39): a live identity's message goes to its run.
	Agent string `json:"agent"`
	Text  string `json:"text"`
	// Wake resumes a stopped identity with Text as its first prompt; without
	// it, a send to a stopped identity is refused (3.39).
	Wake bool `json:"wake,omitempty"`
	// From names the sending agent when another host's daemon forwards its
	// message; a caller's own agent is found from its process.
	From *Sender `json:"from,omitempty"`
	// Widget is the id of the widget in the agent's session a person sent it
	// from; the agent is told which, so it can answer there (3.45).
	Widget string `json:"widget,omitempty"`
	// Via names what else a person sent it through, such as a plugin (3.45).
	Via string `json:"via,omitempty"`
}

// QueueParams names the agent whose queue agent.queue reads (3.45).
type QueueParams struct {
	Agent string `json:"agent"`
}

// UnsendParams names a send to take off the queue (3.45).
type UnsendParams struct {
	Send string `json:"send"`
	// From is as SendParams.From: an agent's call is refused.
	From *Sender `json:"from,omitempty"`
}

// SendStatusParams names a send: "m3", or "supermicro/m3" for one another
// host delivers.
type SendStatusParams struct {
	Send string `json:"send"`
}

// WaitParams waits for the turn a send started, or for an agent's turn by
// its own id. A wait outlives a lost connection: call again with WaitID.
type WaitParams struct {
	WaitID string `json:"wait_id,omitempty"`
	Send   string `json:"send,omitempty"`
	Agent  string `json:"agent,omitempty"`
	Turn   string `json:"turn,omitempty"`
	// TimeoutSeconds bounds the whole wait, from its first call: zero
	// answers at once with where things stand, and none waits ten minutes.
	TimeoutSeconds *float64 `json:"timeout_seconds,omitempty"`
}

// The answers a wait gives. WaitPending is a wait still running when one
// call's hold ends; call again with its WaitID.
const (
	WaitReached    = "reached"
	WaitTimedOut   = "timed_out"
	WaitNeedsInput = "needs_input"
	WaitExited     = "exited"
	WaitPending    = "pending"
)

// WaitResult is how a wait ended, or WaitPending.
type WaitResult struct {
	WaitID string `json:"wait_id"`
	Result string `json:"result"`
	// Agent and State are the agent waited on and what it is doing, or
	// while a send has not gone, the send's state and Reason why.
	Agent  string `json:"agent,omitempty"`
	State  string `json:"state,omitempty"`
	Reason string `json:"reason,omitempty"`
}

// ReadParams reads an agent's screen, or with LastReply its latest answer,
// empty before it has written its session file.
type ReadParams struct {
	Agent string `json:"agent"`
	// Lines adds that much scrollback to the screen.
	Lines     int  `json:"lines,omitempty"`
	LastReply bool `json:"last_reply,omitempty"`
	// Colors reads the visible screen with its colors as escape sequences,
	// and no scrollback (3.8).
	Colors bool `json:"colors,omitempty"`
}

// ReadResult is the screen, with escape sequences only when Colors asked for
// them, or the reply. ScreenHash names the visible screen and cursor, for
// agent.input (3.8).
type ReadResult struct {
	Agent      string `json:"agent"`
	Screen     string `json:"screen,omitempty"`
	ScreenHash string `json:"screen_hash,omitempty"`
	Reply      string `json:"reply,omitempty"`
}

// HistoryParams reads a page of an agent's conversation: its latest Limit
// turns, 10 for none given and at most 50, or those before a History's Older.
type HistoryParams struct {
	Agent  string `json:"agent"`
	Before string `json:"before,omitempty"`
	Limit  int    `json:"limit,omitempty"`
	// Detail asks for each step's input and output too (6.0).
	Detail bool `json:"detail,omitempty"`
}

// History is a page of a conversation, oldest first, from the agent's own
// record of it. A page can hold fewer turns than asked for.
type History struct {
	Agent string `json:"agent"`
	Turns []Turn `json:"turns"`
	// Older is Before for the turns before these, empty at the first.
	Older string `json:"older,omitempty"`
	// Problem is why there is no conversation to read, though the agent may
	// have a last reply.
	Problem string `json:"problem,omitempty"`
}

// Turn is a prompt and what came of it.
type Turn struct {
	// ID stays the same between reads.
	ID string `json:"id"`
	// Prompt is as its sender wrote it. The fields after it say who that was
	// when it is known not to be a person typing: an agent, what a person sent
	// it through, a widget or an automation, as a Send has them.
	Prompt     string `json:"prompt"`
	From       string `json:"from,omitempty"`
	Via        string `json:"via,omitempty"`
	Widget     string `json:"widget,omitempty"`
	Automation string `json:"automation,omitempty"`
	// Steps are the latest steps the agent took before its answer, and
	// StepCount all of them.
	Steps     []TurnStep `json:"steps,omitempty"`
	StepCount int        `json:"step_count,omitempty"`
	// Answer is what the agent said after its last step, in Markdown.
	Answer string `json:"answer,omitempty"`
	// Cut is set when the prompt or the answer was too long to send whole.
	Cut bool `json:"cut,omitempty"`
	// Running is the agent still at work on it, and Outcome how it ended, when
	// the record says.
	Running bool         `json:"running,omitempty"`
	Outcome AgentOutcome `json:"outcome,omitempty"`
	Began   time.Time    `json:"began,omitzero"`
	Ended   time.Time    `json:"ended,omitzero"`
}

// TurnStep is a tool called and what it was called on, or, without a Tool,
// something the agent said on the way. Text can have several lines, such as a
// script's; an early step of a long turn has only its first.
type TurnStep struct {
	// Widget is the id returned by a widget_open that made a new widget.
	Widget string `json:"widget,omitempty"`
	Call   string `json:"call,omitempty"`
	Tool   string `json:"tool,omitempty"`
	Text   string `json:"text,omitempty"`
	// Input is the call's arguments and Output what the tool answered, when
	// asked for with Detail and the agent's record has them. Long text in
	// either is cut, and a turn's earliest steps have neither once its
	// latest fill 64 KiB (6.0).
	Input  json.RawMessage `json:"input,omitempty"`
	Output string          `json:"output,omitempty"`
}

// InputParams answers what Agent waits on, an approval, a question or a
// dialog, by pressing Keys or typing Text in its pane: exactly one.
// ScreenHash names the screen the caller last saw, from agent.read or the
// input before; nothing is typed when the screen has changed since
// (CodeScreenChanged), when the agent waits on nothing (CodeNotWaiting), or
// when an agent, or a command muxsy runs for a hook or automation, makes the
// call (CodeAgentCaller). The result is an InputResult (3.8).
type InputParams struct {
	Agent      string `json:"agent"`
	ScreenHash string `json:"screen_hash"`
	// Keys are InputKeys names, or single printable characters, typed as
	// they are. Text holds printable characters only: no newline.
	Keys []string `json:"keys,omitempty"`
	Text string   `json:"text,omitempty"`
	// From names the agent behind a call another host's daemon forwards,
	// which is refused.
	From *Sender `json:"from,omitempty"`
}

// MarkAction is one thing a person does to an agent's marks (3.11).
type MarkAction string

const (
	// MarkSeen says the person has seen the agent up to Through.
	MarkSeen MarkAction = "seen"
	// MarkSnooze hides the agent until Until, unless it asks or fails again.
	MarkSnooze   MarkAction = "snooze"
	MarkUnsnooze MarkAction = "unsnooze"
	// MarkSettle hides the agent until it next changes state.
	MarkSettle   MarkAction = "settle"
	MarkUnsettle MarkAction = "unsettle"
	MarkPin      MarkAction = "pin"
	MarkUnpin    MarkAction = "unpin"
)

// MarkParams marks Agent for the person calling (3.11). Until, which must be
// after now and within 30 days, is required by snooze. Through is the time a
// seen covers, the Attention.ReturnedAt the caller showed; it is never later
// than now, and is now when left out. For settle, a nonzero Through requires
// the same ReturnedAt (3.26). From names the agent behind a call
// another host's daemon forwards, which is refused, as an agent's own call
// is, with CodeAgentCaller: only a person marks.
type MarkParams struct {
	Agent   string     `json:"agent"`
	Action  MarkAction `json:"action"`
	Until   time.Time  `json:"until,omitzero"`
	Through time.Time  `json:"through,omitzero"`
	From    *Sender    `json:"from,omitempty"`
}

// MarkResult is the agent as marked, with its Attention.
type MarkResult struct {
	Agent Agent `json:"agent"`
}

// InputKeys are the keys agent.input presses by name, as tmux names them.
// No control key is one: Ctrl-C interrupts or quits an agent.
var InputKeys = []string{"Enter", "Escape", "Tab", "BTab", "Space", "BSpace", "Up", "Down", "Left", "Right", "Home", "End", "PageUp", "PageDown"}

// ScreenNow is the screen a CodeScreenChanged refusal of agent.input
// carries; false for any other error.
func ScreenNow(err error) (InputResult, bool) {
	var refusal *Error
	var now InputResult
	if !errors.As(err, &refusal) || refusal.Code != CodeScreenChanged || json.Unmarshal(refusal.Data, &now) != nil {
		return InputResult{}, false
	}
	return now, true
}

// InputResult is the agent's screen once the input settled, with its
// colors, and the ScreenHash the next input names; Changed reports whether
// the input changed it, and State is the agent's state.
type InputResult struct {
	Agent      string     `json:"agent"`
	Screen     string     `json:"screen"`
	ScreenHash string     `json:"screen_hash"`
	Changed    bool       `json:"changed"`
	State      AgentState `json:"state"`
}

// SpawnParams starts an agent of Kind on this host: in a new session called
// Name, or a window of the session In names. Dir is where it starts; with
// Worktree, a new worktree of Dir's repository on Branch from Base, empty
// fields following init.lua's templates. Prompt is its first message. The
// result is a Spawned.
type SpawnParams struct {
	// Host is the host the agent starts on, unless In names a session of
	// another; empty is the daemon's own.
	Host string `json:"host,omitempty"`
	Kind string `json:"kind"`
	AgentTuning
	Name     string          `json:"name,omitempty"`
	In       string          `json:"in,omitempty"`
	Dir      string          `json:"dir"`
	Worktree *WorktreeTarget `json:"worktree,omitempty"`
	Prompt   string          `json:"prompt,omitempty"`
	// Unique takes Name, or Name with the first "-N" no session of the host
	// has, for a new session; the result names the session made.
	Unique bool `json:"unique,omitempty"`
	// Labels are the new agent's own; it also takes the labels of the agent
	// that starts it, its own winning on the same key (3.39).
	Labels map[string]string `json:"labels,omitempty"`
	// From names an agent on another host whose daemon forwarded the call.
	From *Sender `json:"from,omitempty"`
}

// StoppedParams asks Host, empty for the daemon's own, for its agents that
// have no run and reported within the last StoppedWithin, newest first, at
// most StoppedLimit. The result is Stopped.
type StoppedParams struct {
	Host string `json:"host,omitempty"`
	// Select keeps only the agents it names (3.39).
	Select *Selector `json:"select,omitempty"`
}

// StoppedWithin and StoppedLimit bound the agents agent.stopped lists; an
// older one still resumes by its id.
const (
	StoppedWithin = 7 * 24 * time.Hour
	StoppedLimit  = 50
)

type Stopped struct {
	Agents []StoppedAgent `json:"agents"`
}

// StoppedAgent is an agent whose runs have all ended: its id (g3), where its
// latest run was, and when it last reported.
type StoppedAgent struct {
	ID          string    `json:"id"`
	Host        string    `json:"host,omitempty"`
	Kind        string    `json:"kind"`
	Dir         string    `json:"dir,omitempty"`
	Session     string    `json:"session,omitempty"`
	SessionName string    `json:"session_name,omitempty"`
	Seen        time.Time `json:"seen"`
	// Initiator is who started the agent, and Labels its labels (3.39).
	Initiator *Initiator        `json:"initiator,omitempty"`
	Labels    map[string]string `json:"labels,omitempty"`
}

// ResumeParams starts the agent Agent (g3, or supermicro/g3) again on its
// conversation: in a new window of the session its latest run was in, or,
// when that session is gone, in a new session of its name in the agent's
// directory. An agent with a live run is refused. The result is Spawned.
type ResumeParams struct {
	AgentTuning
	Agent string `json:"agent"`
}

// ForkParams starts a new agent of Agent's kind on a copy of its
// conversation, on Agent's host, leaving Agent as it is. The new agent gets a
// new worktree called Name, branched from the line Agent has checked out, and
// its session; with Here, a new session called Name in Agent's own
// directory. An empty Name is Agent's session's with "-fork", or with the
// first free "-N"; a Name the repo already has as a line is refused for a
// worktree, which must start from Agent's line. Prompt, when set, is the new
// agent's first message. The result is Spawned (3.12).
type ForkParams struct {
	AgentTuning
	Agent  string `json:"agent"`
	Name   string `json:"name,omitempty"`
	Here   bool   `json:"here,omitempty"`
	Prompt string `json:"prompt,omitempty"`
	// Labels are as agent.spawn's (3.39).
	Labels map[string]string `json:"labels,omitempty"`
	// From names an agent on another host whose daemon forwarded the call.
	From *Sender `json:"from,omitempty"`
}

// RestartTimeout bounds the stop and resume of an agent in its pane.
const RestartTimeout = 20 * time.Second

// RestartParams names the exact local run to replace (3.22).
type RestartParams struct {
	Run string `json:"run"`
}

type Restarted struct {
	Run      string   `json:"run"`
	Warnings []string `json:"warnings,omitempty"`
}

// AgentKindsParams asks Host which agents it can start; empty is the
// daemon's own. The result is AgentKinds.
type AgentKindsParams struct {
	Host string `json:"host,omitempty"`
}

// AgentKinds are the agent kinds a host can start, in a stable order, and
// the one it starts by default: init.lua's default_agent, else the first
// installed; empty when it has none.
type AgentKinds struct {
	Default   string   `json:"default"`
	Installed []string `json:"installed"`
	// Options are what a spawn of each installed kind may choose (3.7).
	Options []AgentOptions `json:"options,omitempty"`
}

// AgentTuning is the model an agent starts on, as its own model flag takes
// it, and how hard it reasons, in its own word for it (3.7). Empty fields are
// init.lua's for the kind, else the agent's own config.
type AgentTuning struct {
	Model  string `json:"model,omitempty"`
	Effort string `json:"effort,omitempty"`
}

// AgentOptions are the efforts Kind takes, lowest first, empty when each
// model says (see agent.models), and init.lua's model and effort for it.
type AgentOptions struct {
	// FixedModel means the program accepts no model or effort override (3.44).
	FixedModel bool     `json:"fixed_model,omitempty"`
	Kind       string   `json:"kind"`
	Efforts    []string `json:"efforts,omitempty"`
	AgentTuning
}

// AgentModelsParams asks Host which models Kind can start on; empty Host
// is the daemon's own.
type AgentModelsParams struct {
	Host string `json:"host,omitempty"`
	Kind string `json:"kind"`
}

// AgentModels are the models the agent lists, and when it listed them: a
// host keeps the list six hours before asking the agent again.
type AgentModels struct {
	Models   []AgentModel `json:"models"`
	ListedAt time.Time    `json:"listed_at"`
}

// AgentModel is a model as the agent's model flag takes it, with the
// efforts it takes, lowest first: its own, else the agent's; none when
// neither says.
type AgentModel struct {
	ID      string   `json:"id"`
	Efforts []string `json:"efforts,omitempty"`
}

// AgentSkillsParams selects either a running Agent, or Kind and optional
// Host and Dir. An empty Dir selects the target host's home directory.
type AgentSkillsParams struct {
	Agent   string `json:"agent,omitempty"`
	Host    string `json:"host,omitempty"`
	Kind    string `json:"kind,omitempty"`
	Dir     string `json:"dir,omitempty"`
	Refresh bool   `json:"refresh,omitempty"`
}

// AgentSkills is the selected program's filesystem catalog.
type AgentSkills struct {
	Skills   []AgentSkill `json:"skills"`
	ListedAt time.Time    `json:"listed_at"`
}

// AgentSkill carries display metadata and the native text to insert.
type AgentSkill struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Insert      string `json:"insert"`
}

// Event types: a Session appeared, changed or went, or the list's own fields
// (categories, warnings, this host's agents) changed.
const (
	EventSessionAdded   = "session.added"
	EventSessionChanged = "session.changed"
	EventSessionRemoved = "session.removed"
	EventListChanged    = "list.changed"
	// EventHostChanged carries a remote host's link state and agents.
	EventHostChanged = "host.changed"
	// EventHostRemoved takes away a host no longer in the hosts list, with
	// its rows and agents.
	EventHostRemoved = "host.removed"
	// EventAutomationChanged says Host's automations changed, for a client
	// to list them again; it changes nothing in the SessionList (3.7).
	EventAutomationChanged = "automation.changed"
	// EventPluginSignal is a passing signal from a plugin's backend to the
	// pages that are open; it changes nothing in the SessionList (6.0).
	EventPluginSignal = "plugin.signal"
)

// Event is one numbered change to the daemon's SessionList, or a notice of
// a change elsewhere.
type Event struct {
	Seq  uint64 `json:"seq"`
	Type string `json:"type"`
	// Session is the added or changed Session; a removed one has only its
	// Host and ShortID.
	Session *Session `json:"session,omitempty"`
	// List carries a list.changed event's fields, and a host.changed
	// event's host state and agents; its rows are left empty.
	List *SessionList `json:"list,omitempty"`
	// Host is the host an automation.changed event is about.
	Host string `json:"host,omitempty"`
	// Plugin and Signal are a plugin.signal event's (6.0).
	Plugin string `json:"plugin,omitempty"`
	Signal string `json:"signal,omitempty"`
	// Relayed marks an event about another host's sessions, which a daemon
	// never passes on: relaying is one hop.
	Relayed bool `json:"relayed,omitempty"`
}

// SubscribeParams resumes after event After of Generation; zero, another
// daemon's generation, or a number the daemon no longer holds starts from a
// snapshot.
type SubscribeParams struct {
	After      uint64 `json:"after,omitempty"`
	Generation string `json:"generation,omitempty"`
	// Own asks for this host's own sessions only, as another host's daemon
	// does: relaying is one hop.
	Own bool `json:"own,omitempty"`
}

// SubscribeResult is where a subscription is synchronized: either List, the
// state after event Seq, or Events, the ones after After up to Seq. Events
// numbered after Seq follow as notifications.
type SubscribeResult struct {
	Seq uint64 `json:"seq"`
	// Generation names this daemon's numbering, for a later resume.
	Generation string       `json:"generation"`
	List       *SessionList `json:"list,omitempty"`
	Events     []Event      `json:"events,omitempty"`
}

// PairCreateParams mints a code for the labeled browser or peer.
type PairCreateParams struct {
	Label string      `json:"label"`
	Kind  PairingKind `json:"kind"`
}

// PairCode is a single-use code another host exchanges at PairPath for a
// token, before Expires.
type PairCode struct {
	Code    string    `json:"code"`
	Expires time.Time `json:"expires"`
}

// PairRevokeParams revokes the pairing with this id, or the only one with
// this label.
type PairRevokeParams struct {
	Pairing string `json:"pairing"`
}

// NetworkOpen is the first encrypted message. Only one operation runs per socket.
type NetworkOpen struct {
	Op     string `json:"op"`
	Code   string `json:"code,omitempty"`
	Token  string `json:"token,omitempty"`
	Ticket string `json:"ticket,omitempty"`
	Pane   string `json:"pane,omitempty"`
	// Host is the linked host whose pane a browser's terminal opens; empty is
	// the daemon asked (4.3). A daemon before it opens its own pane instead, so
	// send it only for a HostState with Terminals.
	Host string `json:"host,omitempty"`
}

// NetworkReply uses HTTP status numbers inside the encrypted channel.
type NetworkReply struct {
	Status int    `json:"status"`
	ID     string `json:"id,omitempty"`
	Token  string `json:"token,omitempty"`
	Ticket string `json:"ticket,omitempty"`
}

// PairExchange is PairPath's request; PairToken its answer, shown once.
type PairExchange struct {
	Code string `json:"code"`
}

type PairToken struct {
	ID    string `json:"id"`
	Token string `json:"token"`
}

// Ticket is TicketPath's answer: it opens one WebSocket at RPCPath, given as
// the ticket query parameter.
type Ticket struct {
	Ticket string `json:"ticket"`
}
