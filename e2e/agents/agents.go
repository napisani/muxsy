// Package agents is what the end-to-end tests know of each agent program
// muxsy knows. Each program has a package of its own implementing Agent,
// named for its command, as muxsy's internal/agents has, and package fakes
// lists them. Tests ask the interface, never a program's name: what one
// program does differently belongs in its package. This package also holds
// what the fakes share: a terminal, keys, turns and hooks.
package agents

import (
	"time"

	"github.com/napisani/muxsy/api"
)

// Agent is one agent program: the fake that stands in for it, and what
// tests may expect of the real one.
type Agent interface {
	// Program is the fake, run under the real program's command name.
	Program() Program
	// AdapterPath is where, under home, the program loads the adapter
	// `muxsy agent adapter` prints for it.
	AdapterPath(home string) string
	// MCPServer is the MCP server called muxsy that the program's arguments
	// register, read as the program reads them; false when they register
	// none.
	MCPServer(args []string) (MCPServer, bool)
	// ReportsFailure is whether the program reports a turn that failed
	// apart from one that ended.
	ReportsFailure() bool
	Resources() ResourceSamples
	// Fidelity is the steps that drive the fake, after the common ones,
	// through the states its real program was recorded in.
	Fidelity() []Step
	// Recordings is the directory, under muxsy's module root, holding the
	// real program's recorded screens and hooks.
	Recordings() string
}

// ResourceSamples are the fake's successful turn measurements and its failure code.
type ResourceSamples struct {
	Context    *api.ContextEstimate
	Usage      *api.TokenUsage
	DurationMS *int64
	Failure    string
}

// MCPServer is an MCP server a program is told to start.
type MCPServer struct {
	Command []string
	Env     map[string]string
}

// Step drives a fake, then checks muxsy reads its screen as it reads the
// real program's recorded State. Each field is optional.
type Step struct {
	// Text is typed literally; Keys are tmux key names, sent after it.
	Text string
	Keys []string
	// Wait passes before the check.
	Wait time.Duration
	// State names the recording in the agent's Recordings.
	State string
}

// CommonFidelity drives every fake through the states every program shows:
// idle, a draft, and working.
var CommonFidelity = []Step{
	{State: "idle"},
	{Text: "a draft", State: "draft"},
	{Keys: []string{"C-u"}},
	{Text: "work [slow 3s]"},
	{Keys: []string{"Enter"}, State: "working"},
}

// Approver is a program that asks approval for an action.
type Approver interface {
	// AskingCommand starts the real program asking approval for writes, as
	// it did when recorded, whatever the user's own settings allow.
	AskingCommand() []string
}

// Truster is a real program that asks, in a directory it has not seen,
// whether to trust it, which holds a spawn's first prompt until answered.
type Truster interface {
	// Trust is the keys that answer the question the screen asks, if any.
	// An error is a question a test must not answer for the user, as one
	// that changes their settings.
	Trust(screen string) (keys []string, err error)
}

// Recorder is a real program that keeps records of its sessions in the
// user's home.
type Recorder interface {
	// Records is the directory, under home, of the records of sessions run
	// in dir.
	Records(home, dir string) string
}
