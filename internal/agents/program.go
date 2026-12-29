package agents

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/napisani/muxsy/internal/command"
	"github.com/napisani/muxsy/internal/mux"
)

// These are the seams between muxsy and one agent program. A new agent is a
// package implementing Program, and the optional interfaces it can, added to
// the registry in agents/kinds; nothing else names it.

// Reporter folds a report from the agent's adapter into its state.
type Reporter interface {
	Report(agent *Agent, event Event)
}

// Prompt reads, from the agent's screen, whether a message can be typed,
// and so whether a dialog holds the agent between turns.
type Prompt interface {
	Composer(view mux.View) Composer
}

// DialogReporter identifies programs that report their own questions even
// between turns. A missing editor alone does not imply a dialog.
type DialogReporter interface {
	ReportsDialogs()
}

// Replies reads the agent's latest answer from its session file.
type Replies interface {
	LastReply(path string) (string, error)
}

// Adapter is what makes the agent report to muxsy: an extension or a set of
// hooks, as `muxsy agent adapter` prints it.
type Adapter interface {
	Adapter() []byte
}

// Program is what muxsy needs of every agent program.
type Program interface {
	Reporter
	Prompt
	Replies
	Adapter
}

// Features describes adapter support independently of what a run has reported.
type Features struct {
	Model, Effort, Context, Usage, Duration, Compaction, Failure, ConversationTuning bool
}

func FeaturesOf(program Program) Features {
	if capable, ok := program.(interface{ Features() Features }); ok {
		return capable.Features()
	}
	return Features{}
}

// Hooks turns what a command hook reads on stdin into a report, for an
// agent whose adapter is a set of hooks running `muxsy internal agent-event`.
type Hooks interface {
	// FromHook reads the hook's stdin; false when it holds no report.
	FromHook(stdin []byte) (Event, bool)
}

// ScreenWatcher reads from the agent's screen what its reports leave out:
// whether it is busy, and a turn that ended without a report.
type ScreenWatcher interface {
	ReadScreen(text string) Screen
	// ApplyScreen folds a screen read in a poll into agent's state and
	// reports whether that changed.
	ApplyScreen(agent *Agent, screen Screen, now time.Time) bool
}

// Screen is what a ScreenWatcher reads from an agent's screen.
type Screen struct {
	// Notices counts the marks a turn ended without a report leaves.
	Notices int
	// Busy is the agent saying on screen that it is mid-turn.
	Busy bool
	// Ended is the agent's screen showing its last turn over; false when the
	// screen cannot tell.
	Ended bool
	// Composer is the text in the agent's composer, where an interrupted
	// prompt may be put back.
	Composer string
	// Turn is the latest prompt as the screen draws it, and Reply the answer
	// drawn below it, for a program that reports nothing: a turn begun and
	// ended between two reads still changes Turn.
	Turn, Reply string
}

// ScreenOnly is a program that reports nothing, which muxsy follows from its
// screen alone (its ScreenWatcher), and only when muxsy starts it: an agent
// of it is the process its pane runs, since no report names its own.
type ScreenOnly interface {
	ScreenOnly()
}

// HookImporter is a program that also runs the hooks other programs'
// settings configure, passing them its own payloads, as Devin runs Claude
// Code's: such a hook reports this program, read as its own.
type HookImporter interface {
	// RanHook reports whether a hook run with getenv was run by this program.
	RanHook(getenv func(string) string) bool
}

// Importer is the kind of the program of programs that ran a hook written
// for kind, run with getenv; false when kind's own program ran it.
func Importer(programs Programs, kind Kind, getenv func(string) string) (Kind, bool) {
	for other, program := range programs {
		if importer, ok := program.(HookImporter); ok && other != kind && importer.RanHook(getenv) {
			return other, true
		}
	}
	return "", false
}

// Launcher starts the agent, for `muxsy agent spawn`.
type Launcher interface {
	// Command is the program and arguments that start the agent, which the
	// agents setting in init.lua may replace.
	Command() []string
}

// MCPServer registers an MCP server for one run of the agent, so an agent
// muxsy starts can call muxsy without any setup of its own.
type MCPServer interface {
	// MCPArgs are the arguments that, added to the agent's command, make it
	// use the stdio MCP server command starts, with env set, under the name
	// "muxsy".
	MCPArgs(command []string, env map[string]string) []string
}

// Conversation is what an agent held a conversation in: its own session id
// and its session file, either of which may be unknown.
type Conversation struct {
	ID, Transcript string
}

// Quitter names the native keystrokes that quit an idle agent with an empty composer.
// The caller must guard the screen and observe exit before replacing the run.
type Quitter interface {
	QuitKeys() []string
}

// Resumer starts the agent again on a conversation it had.
type Resumer interface {
	// Resume is command with the arguments that make the agent resume c,
	// added before tuning and MCP arguments; false when c holds nothing the
	// agent can resume.
	Resume(command []string, c Conversation) ([]string, bool)
}

// Forker starts a new agent on a copy of a conversation it had, leaving the
// conversation itself as it was.
type Forker interface {
	// Fork is command with the arguments that start a copy of c in dir,
	// added before tuning and MCP arguments, once whatever the program needs
	// to find c from dir is in place. ErrNoConversation when c holds nothing
	// the agent can fork.
	Fork(command []string, c Conversation, dir string) ([]string, error)
}

// ErrNoConversation is a conversation an agent cannot find from what muxsy
// knows of it, as when its program has not reported its session yet.
var ErrNoConversation = errors.New("the agent has reported no conversation to start from")

// CanResume reports whether program can resume c.
func CanResume(program Program, c Conversation) bool {
	resumer, ok := program.(Resumer)
	if !ok {
		return false
	}
	_, ok = resumer.Resume([]string{"agent"}, c)
	return ok
}

// IDResumer is a Resumer that keeps conversations in a store of its own and
// finds one by its ID, so there is no session file for muxsy to check.
type IDResumer interface {
	ResumesByID()
}

// CheckResumable is why program cannot reopen exactly c, or nil when it can.
func CheckResumable(program Program, c Conversation) error {
	if c.ID == "" || !CanResume(program, c) {
		return ErrNoConversation
	}
	if _, ok := program.(IDResumer); ok {
		return nil
	}
	if !filepath.IsAbs(c.Transcript) {
		return errors.New("its session file is not known")
	}
	if info, err := os.Stat(c.Transcript); err != nil || !info.Mode().IsRegular() {
		return errors.New("its session file is gone")
	}
	return nil
}

// Tuner starts the agent on a model and a reasoning effort of its own.
type Tuner interface {
	// Efforts are the effort levels the agent takes, lowest first; nil
	// when only each model says.
	Efforts() []Effort
	// TuneArgs are the arguments that, added to its command, start it on
	// tuning; an empty field keeps the agent's own choice.
	TuneArgs(tuning Tuning) []string
}

// ModelLister lists the models the agent can start on, by running its
// command, the one that starts it, with the listing's arguments after.
type ModelLister interface {
	Models(ctx context.Context, run command.Runner, command []string) ([]Model, error)
}

// SetupChecker reads the agent's own config files to tell whether it reports
// to muxsy and can reach muxsy's MCP server, for `muxsy doctor`.
type SetupChecker interface {
	CheckSetup(env SetupEnv) []Finding
}

// Programs are the agent programs muxsy knows, by kind.
type Programs map[Kind]Program
