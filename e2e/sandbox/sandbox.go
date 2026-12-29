// Package sandbox runs the real muxsy binary for end-to-end tests, each test
// in a world of its own: its own directories, its own daemon and its own
// multiplexer server, tmux's unless the test picks another, which can never
// be the user's.
package sandbox

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/napisani/muxsy/api/apiclient"
	"github.com/napisani/muxsy/e2e/agents/fakes"
)

// built is where Main built muxsy and the fake agents for this test
// process.
var built string

// Main builds muxsy from this checkout, runs the tests and removes the build.
// Call it from each test package's TestMain.
func Main(m *testing.M) {
	code, err := Run(m)
	if err != nil {
		fmt.Fprintln(os.Stderr, "e2e:", err)
		code = 1
	}
	// TestMain's contract: the process exits with the tests' status.
	os.Exit(code)
}

// Run builds muxsy, runs the tests and removes the build, for a TestMain
// that has more to set up and tear down around them, as a browser's does.
func Run(m *testing.M) (int, error) {
	// A test run from inside tmux must not hand its $TMUX to a terminal or
	// a tmux it starts: $TMUX overrides the sandbox's server.
	for _, name := range []string{"TMUX", "TMUX_PANE"} {
		if err := os.Unsetenv(name); err != nil {
			return 0, err
		}
	}
	if dir := os.Getenv(builtVariable); dir != "" {
		built = dir
		return m.Run(), nil
	}
	dir, err := os.MkdirTemp("", "muxsy-e2e-build")
	if err != nil {
		return 0, err
	}
	defer os.RemoveAll(dir)
	if err := Build(dir); err != nil {
		return 0, err
	}
	built = dir
	return m.Run(), nil
}

// builtVariable names a directory Build filled, so that the packages of one
// run share its binaries. Without it each package builds its own.
const builtVariable = "MUXSY_E2E_BUILT"

// pace is how many times faster than released the tests' muxsy waits.
const pace = "4"

// tags adds the forge that is not GitHub to muxsy, for SetReview, and leaves
// the bundled readers out for the tests that install them.
func tags() string {
	if os.Getenv("MUXSY_E2E_UNBUNDLED") == "1" {
		return "muxsy_e2e,muxsy_unbundled"
	}
	return "muxsy_e2e"
}

// Build puts everything the sandboxes run in dir: muxsy, the fake agents,
// the adapters they load and the tmux shim.
func Build(dir string) error {
	root := ModuleRoot()
	for _, target := range []struct{ name, from, pkg string }{
		{"muxsy", root, "./cmd/muxsy"}, {"fake", filepath.Join(root, "e2e"), "./agents/fake"},
	} {
		cmd := exec.Command("go", "build", "-tags", tags(), "-ldflags", "-X github.com/napisani/muxsy/internal/pace.rate="+pace, "-o", filepath.Join(dir, target.name), target.pkg)
		cmd.Dir, cmd.Stderr = target.from, os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("build %s: %w", target.name, err)
		}
	}
	for _, agent := range fakes.All() {
		name := agent.Program().Name
		adapter, err := exec.Command(filepath.Join(dir, "muxsy"), "agent", "adapter", name).Output()
		if err != nil {
			return fmt.Errorf("muxsy agent adapter %s: %w", name, err)
		}
		if err := os.WriteFile(adapterIn(dir, name), adapter, 0o600); err != nil {
			return err
		}
	}
	return buildTmux(filepath.Join(dir, "tmux"))
}

func adapterIn(dir, program string) string { return filepath.Join(dir, "adapter-"+program) }

// buildTmux writes the shim that sends every tmux call, the daemon's
// included, to a private server. A test makes about a hundred calls, and a
// shell to start each costs more than tmux does, so it is compiled where
// there is a C compiler.
func buildTmux(path string) error {
	realTmux, err := exec.LookPath("tmux")
	if err != nil {
		// New skips the tests that need it.
		return nil
	}
	const source = `#include <stdlib.h>
#include <string.h>
#include <unistd.h>
int main(int argc, char **argv) {
  char **args = malloc((argc + 5) * sizeof *args);
  if (!args) return 1;
  args[0] = "tmux", args[1] = "-L", args[2] = "mxe", args[3] = "-f", args[4] = "/dev/null";
  memcpy(args + 5, argv + 1, argc * sizeof *args);
  execv(TMUX, args);
  return 127;
}
`
	if compiler, err := exec.LookPath("cc"); err == nil {
		cmd := exec.Command(compiler, "-x", "c", "-O1", "-DTMUX="+strconv.Quote(realTmux), "-o", path, "-")
		cmd.Stdin = strings.NewReader(source)
		if cmd.Run() == nil {
			return nil
		}
	}
	return os.WriteFile(path, fmt.Appendf(nil, "#!/bin/sh\nexec %q -L mxe -f /dev/null \"$@\"\n", realTmux), 0o755)
}

// ModuleRoot is muxsy's own module, the parent of this e2e module.
func ModuleRoot() string {
	dir, err := os.Getwd()
	for err == nil {
		if data, readErr := os.ReadFile(filepath.Join(dir, "go.mod")); readErr == nil && bytes.HasPrefix(data, []byte("module github.com/napisani/muxsy\n")) {
			return dir
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	// Every test needs muxsy's source to build it; elsewhere none can run.
	panic("e2e: run from inside pub/muxsy")
}

// Sandbox is one test's world.
type Sandbox struct {
	// t is the test the helper methods fail; Open leaves it nil.
	t testing.TB
	// Root holds everything else; it sits under /tmp, since a unix socket's
	// path must stay short.
	Root string
	// Bin is first on PATH: muxsy, the tmux shim, and the fake agents,
	// which shadow the user's own agents further down PATH.
	Bin string
	// Home is the sandbox's home directory, where its commands run; with
	// RealAgents its processes get the user's own.
	Home    string
	Runtime string
	State   string
	// Config is the init.lua the daemon loads; WriteConfig creates it.
	Config string
	// Multiplexer is the one the daemon watches, tmux unless On picks
	// another; a tmux server runs beside any, for terminals and viewers.
	Multiplexer Multiplexer
	// real runs the user's own agents; see RealAgents.
	real bool

	mu      sync.Mutex
	clients []*apiclient.Client
}

// ErrNoTmux reports a machine without tmux, on which no sandbox can run.
var ErrNoTmux = errors.New("tmux is not installed")

// Option changes how a sandbox is made.
type Option func(*Sandbox)

// RealAgents runs the user's own agent programs instead of the fakes, with
// the user's home directory, where their logins and the adapters dotfiles
// installs live; tmux, the daemon and its files stay the sandbox's. They cost
// inference, so only the opt-in conformance tests use it.
func RealAgents(s *Sandbox) { s.real = true }

// New makes a sandbox that cleans up after the test, and fails the test if
// anything it started outlives it.
func New(t testing.TB, options ...Option) *Sandbox {
	t.Helper()
	s, err := Open(options...)
	if errors.Is(err, ErrNoTmux) {
		t.Skip(err)
	}
	if err != nil {
		t.Fatal(err)
	}
	s.t = t
	t.Cleanup(func() {
		s.closeClients()
		if t.Failed() {
			t.Log(s.DaemonLog())
			t.Log(s.screens())
		}
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	})
	return s
}

// Open makes a sandbox for a caller without a testing.TB, such as a test
// script's setup, which must Close it.
func Open(options ...Option) (*Sandbox, error) {
	if built == "" {
		return nil, errors.New("sandbox: call sandbox.Main from TestMain")
	}
	if _, err := exec.LookPath("tmux"); err != nil {
		return nil, ErrNoTmux
	}
	root, err := os.MkdirTemp("/tmp", "mxe")
	if err != nil {
		return nil, err
	}
	s := &Sandbox{
		Root: root, Bin: filepath.Join(root, "bin"), Home: filepath.Join(root, "home"),
		Runtime: filepath.Join(root, "run"), State: filepath.Join(root, "state"), Config: filepath.Join(root, "init.lua"),
		Multiplexer: Tmux,
	}
	for _, option := range options {
		option(s)
	}
	if err := installed(s.Multiplexer); err != nil {
		return nil, err
	}
	for _, dir := range []string{s.Bin, s.Home, s.State, filepath.Join(root, "tmux")} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
	}
	links := map[string]string{"muxsy": "muxsy", "tmux": "tmux"}
	if !s.real {
		// The fake binary runs the fake its command says.
		for _, name := range fakes.Commands() {
			links[name] = "fake"
		}
	}
	for name, target := range links {
		if err := os.Symlink(filepath.Join(built, target), filepath.Join(s.Bin, name)); err != nil {
			return nil, err
		}
	}
	// Both names a system's browser goes by, so no test opens the user's own.
	for _, name := range []string{"open", "xdg-open"} {
		if err := os.WriteFile(filepath.Join(s.Bin, name), fmt.Appendf(nil, "#!/bin/sh\nprintf %%s \"$1\" > %q\n", s.openedPage()), 0o755); err != nil {
			return nil, err
		}
	}
	if err := s.Multiplexer.prepare(s); err != nil {
		return nil, err
	}
	if s.Multiplexer != Tmux {
		if err := os.WriteFile(s.Config, []byte(s.multiplexerLine()), 0o600); err != nil {
			return nil, err
		}
	}
	if !s.real {
		if err := s.installAdapters(); err != nil {
			return nil, err
		}
	}
	return s, nil
}

// multiplexerLine is init.lua's choice of the sandbox's multiplexer, which
// tmux, the default, needs none of.
func (s *Sandbox) multiplexerLine() string {
	if s.Multiplexer == Tmux {
		return ""
	}
	return fmt.Sprintf("multiplexer = %q\n", s.Multiplexer.Name())
}

// installAdapters puts each agent's adapter where the agent loads it, as
// dotfiles does.
func (s *Sandbox) installAdapters() error {
	for _, agent := range fakes.All() {
		program, path := agent.Program().Name, agent.AdapterPath(s.Home)
		adapter, err := os.ReadFile(adapterIn(built, program))
		if err != nil {
			return err
		}
		if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return err
		}
		if err := os.WriteFile(path, adapter, 0o600); err != nil {
			return err
		}
	}
	return nil
}

// Env is the environment every process in the sandbox runs with. It drops
// TMUX and TMUX_PANE: $TMUX would point tmux at the user's server.
func (s *Sandbox) Env() []string {
	home := s.Home
	if s.real {
		home, _ = os.UserHomeDir()
	}
	env := []string{
		"PATH=" + s.Bin + string(os.PathListSeparator) + os.Getenv("PATH"),
		"HOME=" + home,
		"XDG_CONFIG_HOME=" + filepath.Join(home, ".config"),
		"XDG_CACHE_HOME=" + filepath.Join(home, ".cache"),
		"XDG_STATE_HOME=" + filepath.Join(home, ".local", "state"),
		"TMUX_TMPDIR=" + filepath.Join(s.Root, "tmux"),
		"MUXSY_RUNTIME_DIR=" + s.Runtime,
		"MUXSY_STATE_DIR=" + s.State,
		"MUXSY_CONFIG=" + s.Config,
		"MUXSY_E2E_AGENTS=" + s.Agents(),
		"MUXSY_E2E_FORGE=" + s.forgeFile(),
		"SHELL=/bin/sh",
		"TERM=xterm-256color",
		"LANG=en_US.UTF-8",
	}
	for _, name := range []string{"USER", "LOGNAME", "TMPDIR"} {
		if value, ok := os.LookupEnv(name); ok {
			env = append(env, name+"="+value)
		}
	}
	return append(env, s.Multiplexer.env(s)...)
}

// WriteConfig writes init.lua, after the sandbox's choice of multiplexer; a
// running daemon reloads it within seconds.
func (s *Sandbox) WriteConfig(lua string) {
	s.t.Helper()
	if err := os.WriteFile(s.Config, []byte(s.multiplexerLine()+lua), 0o600); err != nil {
		s.t.Fatal(err)
	}
}

// Command is name run in the sandbox, from its home directory: the
// sandbox's own muxsy or tmux shim, else the program on PATH.
func (s *Sandbox) Command(name string, args ...string) *exec.Cmd {
	path := name
	if _, err := os.Stat(filepath.Join(s.Bin, name)); err == nil {
		path = filepath.Join(s.Bin, name)
	}
	cmd := exec.Command(path, args...)
	cmd.Env, cmd.Dir = s.Env(), s.Home
	return cmd
}

// Tmux runs tmux on the private server and returns its trimmed output,
// failing the test when it fails.
func (s *Sandbox) Tmux(args ...string) string {
	s.t.Helper()
	output, err := s.Command("tmux", args...).CombinedOutput()
	if err != nil {
		s.t.Fatalf("tmux %s: %v\n%s", strings.Join(args, " "), err, output)
	}
	return strings.TrimSpace(string(output))
}

// screens is what every tmux pane shows, for a failed test's log: the only
// trace of an agent that never reported.
func (s *Sandbox) screens() string {
	panes, err := s.Command("tmux", "list-panes", "-a", "-F", "#{pane_id} #{pane_current_command} #{session_name}").Output()
	if err != nil {
		return "no tmux panes"
	}
	var out strings.Builder
	for pane := range strings.Lines(string(panes)) {
		id, _, _ := strings.Cut(pane, " ")
		screen, _ := s.Command("tmux", "capture-pane", "-p", "-t", id).Output()
		fmt.Fprintf(&out, "--- pane %s%s\n", pane, strings.TrimSpace(string(screen)))
	}
	return out.String()
}

// Result is a finished muxsy command.
type Result struct {
	Stdout, Stderr string
	Code           int
}

// Muxsy runs a muxsy command to completion.
func (s *Sandbox) Muxsy(args ...string) Result {
	s.t.Helper()
	cmd := s.Command("muxsy", args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &stdout, &stderr
	err := cmd.Run()
	result := Result{Stdout: stdout.String(), Stderr: stderr.String()}
	var exit *exec.ExitError
	switch {
	case errors.As(err, &exit):
		result.Code = exit.ExitCode()
	case err != nil:
		s.t.Fatalf("muxsy %s: %v", strings.Join(args, " "), err)
	}
	return result
}

// AddSSHHost has the sandbox's ssh reach name as config says: ssh reads
// ~/.ssh/config from the user database, not $HOME, so an ssh shim first on
// PATH names the sandbox's own config.
func (s *Sandbox) AddSSHHost(name, config string) {
	s.t.Helper()
	path := filepath.Join(s.Root, "ssh", "config")
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		s.t.Fatal(err)
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		s.t.Fatal(err)
	}
	_, err = fmt.Fprintf(file, "Host %s\n  %s\n", name, config)
	if closeErr := file.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		s.t.Fatal(err)
	}
	realSSH, err := exec.LookPath("ssh")
	if err != nil {
		s.t.Skip("ssh is not installed")
	}
	shim := fmt.Sprintf("#!/bin/sh\nexec %q -F %q \"$@\"\n", realSSH, path)
	if err := os.WriteFile(filepath.Join(s.Bin, "ssh"), []byte(shim), 0o755); err != nil {
		s.t.Fatal(err)
	}
}

// Agents is where each fake agent writes the arguments it ran with, as
// <program>.<pid>.json.
func (s *Sandbox) Agents() string { return filepath.Join(s.Root, "agents") }

// Paths are the sandbox daemon's files.
func (s *Sandbox) Paths() apiclient.Paths { return apiclient.Paths{Dir: s.Runtime} }

// Client connects to the sandbox's daemon, starting it as the CLI would.
// The connection closes when the test ends.
func (s *Sandbox) Client() *apiclient.Client {
	s.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	client, err := apiclient.Connect(ctx, s.Paths(), s.startDaemon)
	if err != nil {
		s.t.Fatalf("connect to the daemon: %v\n%s", err, s.DaemonLog())
	}
	s.mu.Lock()
	s.clients = append(s.clients, client)
	s.mu.Unlock()
	return client
}

// startDaemon starts `muxsy daemon` in a session of its own, as the CLI does.
func (s *Sandbox) startDaemon() (<-chan error, error) {
	cmd := s.Command("muxsy", "daemon")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	return exited, nil
}

// StopDaemon stops the daemon and waits until it has exited.
func (s *Sandbox) StopDaemon() {
	s.t.Helper()
	s.closeClients()
	if result := s.Muxsy("daemon", "stop"); result.Code != 0 {
		s.t.Fatalf("muxsy daemon stop: %s%s", result.Stdout, result.Stderr)
	}
}

// DaemonLog is the daemon's log, for a failure message.
func (s *Sandbox) DaemonLog() string {
	data, _ := os.ReadFile(s.Paths().Log())
	return "daemon log:\n" + string(data)
}

// Eventually polls check until it holds, failing the test with what it last
// reported after timeout.
func (s *Sandbox) Eventually(timeout time.Duration, check func() (bool, string)) {
	s.t.Helper()
	deadline := time.Now().Add(timeout)
	for {
		ok, last := check()
		if ok {
			return
		}
		if time.Now().After(deadline) {
			s.t.Fatalf("not within %s: %s", timeout, last)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

func (s *Sandbox) closeClients() {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, client := range s.clients {
		_ = client.Close()
	}
	s.clients = nil
}

// Close stops what the sandbox started and removes it, reporting any
// process that outlived it.
func (s *Sandbox) Close() error {
	_ = s.Command("muxsy", "daemon", "stop").Run()
	s.Multiplexer.stop(s)
	_ = s.Command("tmux", "kill-server").Run()
	leaked := s.leaked()
	for _, line := range leaked {
		var pid int
		if _, err := fmt.Sscan(line, &pid); err == nil {
			_ = syscall.Kill(pid, syscall.SIGKILL)
		}
	}
	_ = os.RemoveAll(s.Root)
	if len(leaked) > 0 {
		return fmt.Errorf("processes outlived the test:\n%s", strings.Join(leaked, "\n"))
	}
	return nil
}

// Processes lists the processes running in the sandbox, as "pid command
// args", known by the runtime directory in their environment.
func (s *Sandbox) Processes() []string {
	// BSD-style options, as procps reads them too.
	output, err := exec.Command("ps", "ewwax", "-o", "pid=,command=").Output()
	if err != nil {
		return nil
	}
	marker := "MUXSY_RUNTIME_DIR=" + s.Runtime
	var running []string
	for _, line := range strings.Split(string(output), "\n") {
		if !strings.Contains(line, marker+" ") && !strings.HasSuffix(line, marker) {
			continue
		}
		// ps prints the environment after the arguments; the first
		// NAME=value ends them.
		var kept []string
		for _, field := range strings.Fields(line) {
			if len(kept) > 1 && strings.Contains(field, "=") && field[0] >= 'A' && field[0] <= 'Z' {
				break
			}
			kept = append(kept, field)
		}
		running = append(running, strings.Join(kept, " "))
	}
	return running
}

// leaked lists the processes still running in the sandbox, giving those
// exiting as the test ends a moment.
func (s *Sandbox) leaked() []string {
	var leaked []string
	for range 50 {
		if leaked = s.Processes(); len(leaked) == 0 {
			return nil
		}
		time.Sleep(100 * time.Millisecond)
	}
	return leaked
}
