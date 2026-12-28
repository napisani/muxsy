package agents_test

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	agentsapi "github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/kinds"
	"github.com/napisani/muxsy/internal/mux"

	"github.com/napisani/muxsy/e2e/agents"
	"github.com/napisani/muxsy/e2e/agents/fakes"
	"github.com/napisani/muxsy/e2e/sandbox"
)

// reading is what muxsy reads from an agent's screen.
type reading struct {
	Composer agentsapi.Composer
	Screen   agentsapi.Screen
}

func read(program agentsapi.Program, view mux.View) reading {
	var r reading
	if prompt, ok := program.(agentsapi.Prompt); ok {
		r.Composer = prompt.Composer(view)
		if r.Composer.Session != "" {
			r.Composer.Session = "session"
		}
	}
	if watcher, ok := program.(agentsapi.ScreenWatcher); ok {
		r.Screen = watcher.ReadScreen(view.Screen)
		// The text typed and answered differs from the recording's; that
		// there is some does not.
		for _, text := range []*string{&r.Screen.Composer, &r.Screen.Turn, &r.Screen.Reply} {
			if *text != "" {
				*text = "text"
			}
		}
	}
	return r
}

// recorded is the screen the real program showed, kept in the agent's
// Recordings.
func recorded(t *testing.T, agent agents.Agent, name string) mux.View {
	t.Helper()
	dir := filepath.Join(sandbox.ModuleRoot(), agent.Recordings())
	screen, err := os.ReadFile(filepath.Join(dir, name+".txt"))
	if err != nil {
		t.Fatal(err)
	}
	cursor, err := os.ReadFile(filepath.Join(dir, name+".cursor"))
	if err != nil {
		t.Fatal(err)
	}
	var x, y int
	if _, err := fmt.Sscan(string(cursor), &x, &y); err != nil {
		t.Fatal(err)
	}
	return mux.ParseView(string(screen), x, y)
}

// live is the fake's screen now, as muxsy captures it.
func live(t *testing.T, s *sandbox.Sandbox) mux.View {
	t.Helper()
	screen := s.Tmux("capture-pane", "-e", "-p", "-t", "=fake:")
	var x, y int
	if _, err := fmt.Sscanf(s.Tmux("display", "-p", "-t", "=fake:", "#{cursor_x} #{cursor_y}"), "%d %d", &x, &y); err != nil {
		t.Fatal(err)
	}
	return mux.ParseView(screen+"\n", x, y)
}

// A fake is faithful where muxsy looks: in each state, muxsy's parsers read
// the fake's screen as they read the real program's recorded one.
func TestEachFakeReadsAsTheRealProgram(t *testing.T) {
	for _, agent := range fakes.All() {
		program := agent.Program().Name
		t.Run(program, func(t *testing.T) {
			t.Parallel()
			s := sandbox.New(t)
			s.Tmux(append([]string{"new-session", "-d", "-s", "fake", "-x", "120", "-y", "40"}, fakes.Command(agent)...)...)
			parser := kinds.All()[agentsapi.Kind(program)]
			for _, step := range append(slices.Clone(agents.CommonFidelity), agent.Fidelity()...) {
				if step.Text != "" {
					s.Tmux("send-keys", "-t", "=fake:", "-l", step.Text)
				}
				if len(step.Keys) > 0 {
					s.Tmux(append([]string{"send-keys", "-t", "=fake:"}, step.Keys...)...)
				}
				time.Sleep(step.Wait)
				if step.State == "" {
					continue
				}
				want := read(parser, recorded(t, agent, step.State))
				s.Eventually(5*time.Second, func() (bool, string) {
					view := live(t, s)
					got := read(parser, view)
					return got == want, fmt.Sprintf("%s: muxsy reads the fake as %+v and the real %s as %+v\n%s", step.State, got, program, want, strings.TrimRight(view.Screen, "\n"))
				})
			}
			if hooks, ok := parser.(agentsapi.Hooks); ok {
				compareHooks(t, s, agent, hooks)
			}
		})
	}
}

// hookReading is what muxsy reads from one hook: the event, its detail and
// tool, and which of the rest it carries; ids and texts differ by run.
type hookReading struct {
	Event, Detail, Tool                                string
	Session, Turn, Transcript, Reply, Subagent, Prompt bool
	Model, Effort                                      bool
}

func readHooks(t *testing.T, hooks agentsapi.Hooks, path string) map[string][]hookReading {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	read := make(map[string][]hookReading)
	for _, line := range strings.Split(strings.TrimSpace(string(data)), "\n") {
		event, ok := hooks.FromHook([]byte(line))
		if !ok {
			t.Fatalf("muxsy cannot read a hook in %s: %s", path, line)
		}
		reading := hookReading{
			Event: event.Event, Detail: event.Detail, Tool: event.Tool,
			Session: event.Session != "", Turn: event.Turn != "", Transcript: event.Transcript != "",
			Reply: event.Reply != "", Subagent: event.Subagent != "", Prompt: event.Prompt != "",
			Model: event.Selection.Model != "", Effort: event.Selection.Effort != "",
		}
		if !slices.Contains(read[event.Event], reading) {
			read[event.Event] = append(read[event.Event], reading)
		}
	}
	return read
}

// compareHooks checks muxsy reads each hook the fake ran as it reads the
// same hook in the real program's recording. Hooks the recording lacks
// cannot be compared, but some must be.
func compareHooks(t *testing.T, s *sandbox.Sandbox, agent agents.Agent, hooks agentsapi.Hooks) {
	t.Helper()
	logs, _ := filepath.Glob(filepath.Join(s.Agents(), fakes.Command(agent)[0]+".*.hooks.jsonl"))
	if len(logs) != 1 {
		t.Fatalf("the fake kept %d hook logs", len(logs))
	}
	real := readHooks(t, hooks, filepath.Join(sandbox.ModuleRoot(), agent.Recordings(), "hooks.jsonl"))
	compared := 0
	for event, readings := range readHooks(t, hooks, logs[0]) {
		recorded, ok := real[event]
		if !ok {
			continue
		}
		compared++
		for _, reading := range readings {
			if !slices.Contains(recorded, reading) {
				t.Errorf("muxsy reads the fake's %s hook as %+v and the real one's as %+v", event, reading, recorded)
			}
		}
	}
	if compared == 0 {
		t.Error("the fake ran no hook the recording has")
	}
}
