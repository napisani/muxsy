package api

import "time"

// The automation methods. An automation runs on the one host it names;
// add takes a host, and the others an address, "host/name" or a name of
// the called daemon's host.
const (
	MethodAutomationAdd    = "automation.add"
	MethodAutomationRemove = "automation.remove"
	MethodAutomationSet    = "automation.set"
	MethodAutomationRun    = "automation.run"
	MethodAutomationList   = "automation.list"
	MethodAutomationRuns   = "automation.runs"
)

// AutomationProtocol is the protocol a peer needs to take automation calls.
var AutomationProtocol = Protocol{Major: 3, Minor: 5}

// CloseAfterProtocol is the protocol a peer needs to take CloseAfter, which
// an older one would drop unsaid.
var CloseAfterProtocol = Protocol{Major: 5, Minor: 2}

// AutomationSpec is an automation as init.lua writes one, with its program
// as Lua source: the body of function(occ, muxsy). Times are read in the
// owning host's zone.
type AutomationSpec struct {
	Name     string            `json:"name"`
	Schedule *ScheduleSpec     `json:"schedule,omitempty"`
	Event    *EventSpec        `json:"event,omitempty"`
	Run      string            `json:"run,omitempty"`
	Prompt   string            `json:"prompt,omitempty"`
	Target   *AutomationTarget `json:"target,omitempty"`
	// Missed is "skip" or "once"; Cap is runs per hour; Timeout is a
	// duration such as "60s".
	Missed  string `json:"missed,omitempty"`
	Cap     int    `json:"cap,omitempty"`
	Timeout string `json:"timeout,omitempty"`
	// CloseAfter closes each session a run creates once its agent has
	// finished successfully and stayed idle that long, such as "10m"; empty
	// keeps it (5.2).
	CloseAfter string `json:"close_after,omitempty"`
}

// ScheduleSpec is one of every ("30m"), daily ("09:00") with weekdays
// ("mon"), and at ("2026-12-01 15:00").
type ScheduleSpec struct {
	Every    string   `json:"every,omitempty"`
	Daily    string   `json:"daily,omitempty"`
	Weekdays []string `json:"weekdays,omitempty"`
	At       string   `json:"at,omitempty"`
}

// EventSpec is the owning host's events an automation runs on: On is
// agent.settled, agent.asked or agent.exited, and the rest narrow it.
type EventSpec struct {
	On      string `json:"on"`
	Session string `json:"session,omitempty"`
	Kind    string `json:"kind,omitempty"`
	Outcome string `json:"outcome,omitempty"`
}

// AutomationTarget is the session a prompt goes to, the same one each run
// or a new one per run named from New, and how to start its agent.
type AutomationTarget struct {
	Session  string `json:"session,omitempty"`
	New      string `json:"new,omitempty"`
	Dir      string `json:"dir,omitempty"`
	Kind     string `json:"kind,omitempty"`
	Worktree string `json:"worktree,omitempty"`
	Profile  string `json:"profile,omitempty"`
	// AgentTuning tunes the agent the recipe starts.
	AgentTuning
	// ContinueConversation keeps one agent across runs, resumed when it has
	// stopped; it needs Session (3.38).
	ContinueConversation bool `json:"continue_conversation,omitempty"`
}

// AutomationAddParams adds Automation on Host; empty is the daemon's own.
type AutomationAddParams struct {
	Host       string         `json:"host,omitempty"`
	Automation AutomationSpec `json:"automation"`
	// From names the agent adding it when another host's daemon forwards
	// the call; a caller's own agent is found from its process.
	From *Sender `json:"from,omitempty"`
}

// AutomationParams names an automation by its address.
type AutomationParams struct {
	Automation string `json:"automation"`
}

// AutomationSetParams pauses or resumes an automation. A resume clears any
// pause but a shadowed one's.
type AutomationSetParams struct {
	Automation string `json:"automation"`
	Paused     bool   `json:"paused"`
}

// AutomationListParams lists every host's automations, or with Local only
// the called daemon's, as one daemon asks another.
type AutomationListParams struct {
	Local bool `json:"local,omitempty"`
}

// AutomationRunsParams asks for an automation's latest runs, newest last.
type AutomationRunsParams struct {
	Automation string `json:"automation"`
	Limit      int    `json:"limit,omitempty"`
}

// Automation is an automation and where it stands.
type Automation struct {
	// Address is "host/name".
	Address  string            `json:"address"`
	Host     string            `json:"host"`
	Name     string            `json:"name"`
	Source   AutomationSource  `json:"source"`
	Creator  AutomationCreator `json:"creator"`
	Schedule *ScheduleSpec     `json:"schedule,omitempty"`
	Event    *EventSpec        `json:"event,omitempty"`
	// Run is a runtime program's source, or "function" for one in init.lua.
	Run     string            `json:"run,omitempty"`
	Prompt  string            `json:"prompt,omitempty"`
	Target  *AutomationTarget `json:"target,omitempty"`
	Missed  string            `json:"missed"`
	Cap     int               `json:"cap"`
	Timeout string            `json:"timeout"`
	// CloseAfter is empty when its sessions stay open.
	CloseAfter string    `json:"close_after,omitempty"`
	NextDue    time.Time `json:"next_due,omitzero"`
	// Pause is why it is paused; empty runs.
	Pause    AutomationPause `json:"pause,omitempty"`
	Failures int             `json:"failures,omitempty"`
	LastRun  *AutomationRun  `json:"last_run,omitempty"`
}

// AutomationSource is where an automation is defined: init.lua, or added
// through the API.
type AutomationSource string

const (
	SourceConfig  AutomationSource = "config"
	SourceRuntime AutomationSource = "runtime"
	// SourcePlugin is a schedule a web plugin's backend registered (6.0).
	SourcePlugin AutomationSource = "plugin"
)

// AutomationPause is why an automation is paused: by a person, at its
// hourly cap, shadowed by an init.lua one of its name, or after failing.
type AutomationPause string

const (
	PausedByUser   AutomationPause = "user"
	PausedAtCap    AutomationPause = "cap"
	PausedShadowed AutomationPause = "shadowed"
	PausedFailing  AutomationPause = "failing"
)

// RunOutcome is how an automation's run came out; interrupted is a run the
// daemon stopped during.
type RunOutcome string

const (
	RunDone        RunOutcome = "done"
	RunSkipped     RunOutcome = "skipped"
	RunFailed      RunOutcome = "failed"
	RunInterrupted RunOutcome = "interrupted"
)

// AutomationCreator is who defined an automation: config, person or agent,
// and for an agent its kind and session. Pairing labels the paired host
// whose daemon forwarded the add.
type AutomationCreator struct {
	Kind      string `json:"kind"`
	Agent     string `json:"agent,omitempty"`
	Host      string `json:"host,omitempty"`
	AgentKind string `json:"agent_kind,omitempty"`
	Session   string `json:"session,omitempty"`
	Pairing   string `json:"pairing,omitempty"`
}

// AutomationList is every host's automations; a host it could not ask is
// a warning.
type AutomationList struct {
	Automations []Automation `json:"automations"`
	Warnings    []string     `json:"warnings,omitempty"`
}

// AutomationRun is one occurrence of an automation and what came of it.
type AutomationRun struct {
	AgentWork *AutomationWork `json:"agent_work,omitempty"`
	ID        string          `json:"id"`
	// Trigger is schedule, event or manual; Due when it was due.
	Trigger string    `json:"trigger"`
	Due     time.Time `json:"due"`
	Started time.Time `json:"started"`
	// Ended is zero while the run's program runs.
	Ended time.Time `json:"ended,omitzero"`
	// Outcome is empty while it runs; Reason says why it skipped or failed.
	Outcome RunOutcome       `json:"outcome,omitempty"`
	Reason  string           `json:"reason,omitempty"`
	Calls   []AutomationCall `json:"calls,omitempty"`
}

// AutomationWork sums completed agent turns, not the automation program's elapsed time.
type AutomationWork struct {
	DurationMS int64             `json:"duration_ms"`
	Tokens     *AutomationTokens `json:"tokens,omitempty"`
}

type AutomationTokens struct {
	Input  int64 `json:"input"`
	Output int64 `json:"output"`
}

// AutomationCall is one muxsy function a run called.
type AutomationCall struct {
	Fn     string `json:"fn"`
	Target string `json:"target,omitempty"`
	Send   string `json:"send,omitempty"`
	Exit   *int   `json:"exit,omitempty"`
	Error  string `json:"error,omitempty"`
}

// AutomationRuns are an automation's latest runs, newest last.
type AutomationRuns struct {
	Runs []AutomationRun `json:"runs"`
}
