package sandbox

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// Multiplexer is one a sandbox's daemon can watch, as a test reaches it
// without muxsy: its private server, and the sessions a person would make,
// remove and look at there.
type Multiplexer interface {
	// Name is init.lua's multiplexer for it.
	Name() string
	programs() []string
	// env points its programs at the sandbox's server and config alone.
	env(s *Sandbox) []string
	prepare(s *Sandbox) error
	newSession(s *Sandbox, name string) error
	killSession(s *Sandbox, name string) error
	// show attaches a client to session, as a person looking at it.
	show(s *Sandbox, session string) error
	stop(s *Sandbox)
}

// The multiplexers a sandbox can run.
var (
	Tmux    Multiplexer = tmuxServer{}
	Zellij  Multiplexer = zellijServer{}
	WezTerm Multiplexer = weztermServer{}
)

// Multiplexers lists every multiplexer a sandbox can run.
func Multiplexers() []Multiplexer { return []Multiplexer{Tmux, Zellij, WezTerm} }

// On makes the sandbox's daemon watch m.
func On(m Multiplexer) Option { return func(s *Sandbox) { s.Multiplexer = m } }

// EachMultiplexer runs test once per multiplexer, as ForEachMultiplexer
// picks them, each in a sandbox of its own whose daemon watches it.
func EachMultiplexer(t *testing.T, test func(t *testing.T, s *Sandbox), options ...Option) {
	t.Helper()
	ForEachMultiplexer(t, func(t *testing.T, m Multiplexer) {
		test(t, New(t, append(slices.Clone(options), On(m))...))
	})
}

// ForEachMultiplexer runs test once per multiplexer, in parallel: those
// $MUXSY_E2E_MULTIPLEXERS names, comma-separated, which must all be
// installed, else every one installed here.
func ForEachMultiplexer(t *testing.T, test func(t *testing.T, m Multiplexer)) {
	t.Helper()
	required := strings.FieldsFunc(os.Getenv("MUXSY_E2E_MULTIPLEXERS"), func(r rune) bool { return r == ',' || r == ' ' })
	for _, name := range required {
		if !slices.ContainsFunc(Multiplexers(), func(m Multiplexer) bool { return m.Name() == name }) {
			t.Fatalf("MUXSY_E2E_MULTIPLEXERS names %q, which the sandbox cannot run", name)
		}
	}
	for _, m := range Multiplexers() {
		t.Run(m.Name(), func(t *testing.T) {
			missing := installed(m)
			switch {
			case len(required) > 0 && !slices.Contains(required, m.Name()):
				t.Skipf("MUXSY_E2E_MULTIPLEXERS leaves out %s", m.Name())
			case missing != nil && len(required) > 0:
				t.Fatal(missing)
			case missing != nil:
				t.Skip(missing)
			}
			t.Parallel()
			test(t, m)
		})
	}
}

func installed(m Multiplexer) error {
	for _, program := range m.programs() {
		if _, err := exec.LookPath(program); err != nil {
			return fmt.Errorf("%s is not installed", program)
		}
	}
	return nil
}

// NewSession starts a detached session on the sandbox's server, as a person
// would with the multiplexer's own command.
func (s *Sandbox) NewSession(name string) {
	s.t.Helper()
	if err := s.Multiplexer.newSession(s, name); err != nil {
		s.t.Fatal(err)
	}
}

// KillSession removes a session with the multiplexer's own command.
func (s *Sandbox) KillSession(name string) {
	s.t.Helper()
	if err := s.Multiplexer.killSession(s, name); err != nil {
		s.t.Fatal(err)
	}
}

// Show attaches a client to session, as a person looking at it, in a
// terminal of the sandbox's tmux server; a multiplexer that needs no client
// to change a session is left as it is.
func (s *Sandbox) Show(session string) {
	s.t.Helper()
	if err := s.Multiplexer.show(s, session); err != nil {
		s.t.Fatal(err)
	}
}

// run runs a command in the sandbox, failing with its output.
func (s *Sandbox) run(name string, args ...string) (string, error) {
	output, err := s.Command(name, args...).CombinedOutput()
	if err != nil {
		return "", fmt.Errorf("%s %s: %w\n%s", name, strings.Join(args, " "), err, output)
	}
	return string(output), nil
}

// until polls check for a few seconds, as a server lists what it was asked
// to make a moment later.
func until(what string, check func() bool) error {
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline); time.Sleep(50 * time.Millisecond) {
		if check() {
			return nil
		}
	}
	return errors.New(what)
}

type tmuxServer struct{}

func (tmuxServer) Name() string                { return "tmux" }
func (tmuxServer) programs() []string          { return []string{"tmux"} }
func (tmuxServer) env(*Sandbox) []string       { return nil }
func (tmuxServer) prepare(*Sandbox) error      { return nil }
func (tmuxServer) show(*Sandbox, string) error { return nil }

// stop leaves the server to Close, which stops it for every multiplexer.
func (tmuxServer) stop(*Sandbox) {}

func (tmuxServer) newSession(s *Sandbox, name string) error {
	_, err := s.run("tmux", "new-session", "-d", "-s", name, "-x", "120", "-y", "40")
	return err
}

func (tmuxServer) killSession(s *Sandbox, name string) error {
	_, err := s.run("tmux", "kill-session", "-t", name)
	return err
}

type zellijServer struct{}

func (zellijServer) Name() string       { return "zellij" }
func (zellijServer) programs() []string { return []string{"zellij"} }

func (zellijServer) env(s *Sandbox) []string {
	return []string{"ZELLIJ_SOCKET_DIR=" + filepath.Join(s.Root, "zellij"), "ZELLIJ_CONFIG_DIR=" + filepath.Join(s.Root, "zellij-config")}
}

func (zellijServer) prepare(s *Sandbox) error {
	config := filepath.Join(s.Root, "zellij-config")
	if err := os.MkdirAll(config, 0o700); err != nil {
		return err
	}
	settings := "show_startup_tips false\nshow_release_notes false\nsession_serialization false\n"
	return os.WriteFile(filepath.Join(config, "config.kdl"), []byte(settings), 0o600)
}

func (z zellijServer) newSession(s *Sandbox, name string) error {
	if _, err := s.run("zellij", "attach", "--create-background", name); err != nil {
		return err
	}
	return until("zellij session "+name+" has no pane", func() bool {
		output, err := s.Command("zellij", "--session", name, "action", "list-panes", "--json").Output()
		return err == nil && strings.Contains(string(output), `"is_plugin": false`)
	})
}

// killSession leaves nothing to resurrect, as the sandbox's config keeps
// no sessions.
func (zellijServer) killSession(s *Sandbox, name string) error {
	_, err := s.run("zellij", "kill-session", name)
	return err
}

// show attaches a client: Zellij opens a tab only in a session one shows.
func (zellijServer) show(s *Sandbox, session string) error {
	if _, err := s.run("tmux", "new-session", "-d", "-x", "160", "-y", "48", "zellij", "attach", session); err != nil {
		return err
	}
	return until("no client came to show "+session, func() bool {
		output, err := s.Command("zellij", "--session", session, "action", "list-clients").Output()
		return err == nil && strings.Count(strings.TrimSpace(string(output)), "\n") >= 1
	})
}

func (zellijServer) stop(s *Sandbox) { _ = s.Command("zellij", "kill-all-sessions", "--yes").Run() }

type weztermServer struct{}

func (weztermServer) Name() string       { return "wezterm" }
func (weztermServer) programs() []string { return []string{"wezterm", "wezterm-mux-server"} }

// env gives WezTerm a runtime directory of the sandbox's, where its mux
// server listens and no GUI of the user's is found.
func (weztermServer) env(s *Sandbox) []string {
	return []string{"XDG_RUNTIME_DIR=" + filepath.Join(s.Root, "wezterm"), "WEZTERM_CONFIG_FILE=" + filepath.Join(s.Root, "wezterm.lua")}
}

func (weztermServer) prepare(s *Sandbox) error {
	if err := os.MkdirAll(filepath.Join(s.Root, "wezterm"), 0o700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(s.Root, "wezterm.lua"), []byte("return {}\n"), 0o600)
}

// pane is one entry of wezterm cli list, as much as the sandbox reads.
type pane struct {
	ID        int    `json:"pane_id"`
	Workspace string `json:"workspace"`
}

func (weztermServer) panes(s *Sandbox) ([]pane, bool) {
	output, err := s.Command("wezterm", "cli", "--no-auto-start", "list", "--format", "json").Output()
	var panes []pane
	if err != nil || json.Unmarshal(output, &panes) != nil {
		return nil, false
	}
	return panes, true
}

func (w weztermServer) newSession(s *Sandbox, name string) error {
	var err error
	if _, running := w.panes(s); running {
		_, err = s.run("wezterm", "cli", "--no-auto-start", "spawn", "--new-window", "--workspace", name)
	} else {
		// The daemonized server keeps none of the command's output open.
		err = s.Command("wezterm-mux-server", "--daemonize", "--config", "default_workspace="+strconv.Quote(name)).Run()
	}
	if err != nil {
		return fmt.Errorf("open WezTerm workspace %s: %w", name, err)
	}
	return until("WezTerm lists no workspace "+name, func() bool {
		panes, _ := w.panes(s)
		return slices.ContainsFunc(panes, func(p pane) bool { return p.Workspace == name })
	})
}

func (w weztermServer) killSession(s *Sandbox, name string) error {
	panes, _ := w.panes(s)
	for _, p := range panes {
		if p.Workspace != name {
			continue
		}
		if _, err := s.run("wezterm", "cli", "--no-auto-start", "kill-pane", "--pane-id", strconv.Itoa(p.ID)); err != nil {
			return err
		}
	}
	return nil
}

func (weztermServer) show(*Sandbox, string) error { return nil }

func (weztermServer) stop(s *Sandbox) {
	data, err := os.ReadFile(filepath.Join(s.Root, "wezterm", "wezterm", "pid"))
	if err != nil {
		return
	}
	if pid, err := strconv.Atoi(strings.TrimSpace(string(data))); err == nil {
		_ = syscall.Kill(pid, syscall.SIGTERM)
	}
}
