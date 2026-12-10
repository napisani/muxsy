package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/napisani/muxsy/api/apiclient"
	"github.com/napisani/muxsy/internal/command"
)

// paneRow is one pane a fakeTmux reports.
type paneRow struct {
	SessionID, SessionName, LastAttached string
	WindowID, PaneID, WindowName         string
	WindowIndex                          int
	WindowActive                         bool
}

// fakeTmux answers the tmux commands the daemon sends. Everything else, such
// as git, fails, so sessions look unmanaged.
type fakeTmux struct {
	windows  []paneRow
	current  string
	failWith error
	calls    []string
}

func (f *fakeTmux) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	f.calls = append(f.calls, command.Line(name, args...))
	if f.failWith != nil {
		return nil, f.failWith
	}
	if name != "tmux" {
		return nil, &command.ExitError{Command: name, Code: 1, Err: errors.New("exit status 1")}
	}
	if len(args) > 0 && args[0] == "-u" {
		args = args[1:]
	}
	switch args[0] {
	case "list-panes":
		if !strings.HasPrefix(args[3], "#{session_id}") {
			return nil, nil
		}
		return []byte(f.rows(args[3])), nil
	case "display-message":
		if len(args) > 3 && args[2] == "-t" {
			for _, window := range f.windows {
				if window.SessionID == args[3] {
					return []byte(strings.ReplaceAll(args[4], "#{session_name}", window.SessionName) + "\n"), nil
				}
			}
			return []byte("\n"), nil
		}
		return []byte(f.current + "\n"), nil
	case "new-session":
		name, format := "", "#{session_id}"
		for index := 1; index+1 < len(args); index++ {
			switch args[index] {
			case "-s":
				name = args[index+1]
			case "-F":
				format = args[index+1]
			}
		}
		if f.has(name) {
			return nil, &command.ExitError{Command: "tmux", Code: 1, Stderr: "duplicate session: " + name, Err: errors.New("exit status 1")}
		}
		id := fmt.Sprintf("$%d", 100+len(f.windows))
		f.windows = append(f.windows, paneRow{SessionID: id, SessionName: name})
		output := strings.ReplaceAll(strings.ReplaceAll(format, "#{session_id}", id), "#{session_name}", name)
		return []byte(output + "\n"), nil
	case "has-session":
		if !f.has(args[2]) {
			return nil, &command.ExitError{Command: "tmux", Code: 1, Stderr: "can't find session: " + args[2], Err: errors.New("exit status 1")}
		}
		return nil, nil
	case "kill-session":
		remaining := f.windows[:0]
		for _, window := range f.windows {
			if window.SessionID != args[2] && window.SessionName != args[2] {
				remaining = append(remaining, window)
			}
		}
		f.windows = remaining
		return nil, nil
	}
	return nil, nil
}

func (f *fakeTmux) has(target string) bool {
	for _, window := range f.windows {
		if window.SessionID == target || window.SessionName == target {
			return true
		}
	}
	return false
}

// rows answers a snapshot in format.
var formatToken = regexp.MustCompile(`#\{[^}]*\}`)

func (f *fakeTmux) rows(format string) string {
	var builder strings.Builder
	for _, w := range f.windows {
		fields := map[string]string{
			"#{session_id}": w.SessionID, "#{session_name}": w.SessionName, "#{session_created}": "1" + strings.TrimPrefix(w.SessionID, "$"),
			"#{session_last_attached}": w.LastAttached, "#{window_id}": w.WindowID,
			"#{window_index}": strconv.Itoa(w.WindowIndex), "#{window_active}": activeFlag(w.WindowActive), "#{pane_id}": w.PaneID,
			"#{pane_dead}": "0", "#{window_name}": w.WindowName,
			"#{pane_active}": "0", "#{pane_left}": "0", "#{pane_top}": "0", "#{pane_width}": "80", "#{pane_height}": "24",
			"#{window_width}": "80", "#{window_height}": "24", "#{pane_current_command}": "", "#{pane_current_path}": "",
		}
		var line []string
		// A text field is wrapped in an escaping modifier, whose pattern holds
		// the separator itself; the fake has none to escape, so it answers for
		// the variable inside.
		for _, token := range formatToken.FindAllString(format, -1) {
			if cut := strings.LastIndex(token, ":"); strings.HasPrefix(token, "#{s/") && cut >= 0 {
				token = "#{" + strings.TrimSuffix(token[cut+1:], "}") + "}"
			}
			line = append(line, fields[token])
		}
		builder.WriteString(strings.Join(line, "\x1f") + "\x1e\n")
	}
	return builder.String()
}

func activeFlag(active bool) string {
	if active {
		return "1"
	}
	return "0"
}

func testEnv(local *fakeTmux) (environment, *bytes.Buffer) {
	var stderr bytes.Buffer
	return environment{local: local, logger: slog.New(slog.DiscardHandler), self: "laptop", stderr: &stderr}, &stderr
}

// withConfig points env at a freshly written init.lua.
func withConfig(t *testing.T, env environment, lua string) environment {
	t.Helper()
	env.configPath = filepath.Join(t.TempDir(), "init.lua")
	if err := os.WriteFile(env.configPath, []byte(lua), 0o644); err != nil {
		t.Fatal(err)
	}
	return env
}

func TestNewLoggerWritesOnlyWhenAPathIsSet(t *testing.T) {
	logger, closeLog := newLogger("", os.Stderr)
	logger.Info("ignored")
	if err := closeLog(); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(t.TempDir(), "tp.log")
	logger, closeLog = newLogger(path, os.Stderr)
	logger.Debug("command", "host", "local")
	if err := closeLog(); err != nil {
		t.Fatal(err)
	}
	contents, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(contents), "msg=command host=local") {
		t.Fatalf("log=%q err=%v", contents, err)
	}
}

func TestTUIRejectsInvalidViewsBeforeConnecting(t *testing.T) {
	env, stderr := testEnv(&fakeTmux{})
	for _, args := range [][]string{{"tui", "bogus"}, {"tui", "inbox", "create"}} {
		stderr.Reset()
		if code := runWith(args, env); code != 2 || !strings.Contains(stderr.String(), "inbox|automations|create") {
			t.Errorf("%q: code=%d stderr=%q", args, code, stderr.String())
		}
	}
}

func TestCommandsSitUnderTheNounTheyActOn(t *testing.T) {
	env, stderr := testEnv(&fakeTmux{})
	for _, args := range [][]string{{"session"}, {"session", "rename", "x"}, {"agent", "nope"}, {"host"}, {"internal"}} {
		stderr.Reset()
		if code := runWith(args, env); code != 2 || !strings.HasPrefix(stderr.String(), "usage: muxsy COMMAND") {
			t.Errorf("%q: code=%d stderr=%q", args, code, stderr.String())
		}
	}
	if !strings.Contains(stderr.String(), "internal") {
		t.Errorf("usage omits the internal helpers:\n%s", stderr.String())
	}
}

// ssh names its control sockets far longer than the daemon's own, so a
// runtime directory can fit one and not the other.
func TestTheSSHSocketDirectoryMustFitSSHsSocketNames(t *testing.T) {
	short, err := os.MkdirTemp("/tmp", "mxs")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(short) })
	t.Setenv("MUXSY_RUNTIME_DIR", short)
	if dir, err := privateControlDir(); err != nil || dir != short {
		t.Fatalf("dir=%q err=%v", dir, err)
	}
	// Room for daemon.sock, not for ssh's names.
	long := filepath.Join(short, strings.Repeat("d", apiclient.MaxSocketPath-len(sshSocketName)-len(short)))
	t.Setenv("MUXSY_RUNTIME_DIR", long)
	var tooLong *apiclient.PathTooLongError
	if _, err := privateControlDir(); !errors.As(err, &tooLong) {
		t.Fatalf("err=%v", err)
	}
}
