package command

import (
	"bytes"
	"context"
	"errors"
	"go/parser"
	"go/token"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestLocalReturnsStdoutAndExitDiagnostics(t *testing.T) {
	output, err := Local{}.Run(context.Background(), "sh", "-c", "printf out")
	if err != nil || string(output) != "out" {
		t.Fatalf("output=%q err=%v", output, err)
	}
	_, err = Local{}.Run(context.Background(), "sh", "-c", "printf 'tmux detail\n' >&2; exit 3")
	code, ok := ExitCode(err)
	if !ok || code != 3 {
		t.Fatalf("ExitCode(%v) = %d, %v", err, code, ok)
	}
	var exit *ExitError
	if !errors.As(err, &exit) || exit.Stderr != "tmux detail" || !strings.HasPrefix(exit.Command, "sh -c") {
		t.Fatalf("err=%v", err)
	}
}

func TestLocalBoundsPreviewOutputWithoutReturningAPartialResult(t *testing.T) {
	local := Local{}
	if output, err := local.RunBounded(t.Context(), 4, "printf", "%s", "four"); err != nil || string(output) != "four" {
		t.Fatalf("output = %q, error = %v", output, err)
	}
	if output, err := local.RunBounded(t.Context(), 4, "printf", "%s", "longer"); !errors.Is(err, ErrOutputLimit) || output != nil {
		t.Fatalf("output = %q, error = %v", output, err)
	}
}

func TestLocalTimeoutKillsChildProcesses(t *testing.T) {
	dir := t.TempDir()
	marker := filepath.Join(dir, "child-survived")
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	started := time.Now()
	_, err := Local{}.Run(ctx, "sh", "-c", "(sleep 1; touch "+marker+") & wait")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err=%v, want deadline exceeded", err)
	}
	if elapsed := time.Since(started); elapsed > time.Second {
		t.Fatalf("timeout returned after %s", elapsed)
	}
	time.Sleep(1100 * time.Millisecond)
	if _, err := os.Stat(marker); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("child survived timeout: %v", err)
	}
}

func TestQuoteSurvivesAPOSIXShell(t *testing.T) {
	for _, arg := range []string{"plain", "with space", "it's", "#{session_id}\t#{@opt}", "$3", "", "a\\b", "~home", "-flag"} {
		output, err := exec.Command("sh", "-c", "printf %s "+Quote(arg)).Output()
		if err != nil || string(output) != arg {
			t.Fatalf("Quote(%q) = %s -> %q, %v", arg, Quote(arg), output, err)
		}
	}
	if Quote("list-windows") != "list-windows" {
		t.Fatalf("safe word quoted: %s", Quote("list-windows"))
	}
}

type recordingRunner struct {
	name string
	args []string
	out  []byte
	err  error
}

func (r *recordingRunner) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	r.name, r.args = name, append([]string(nil), args...)
	return r.out, r.err
}

func TestSSHRunBuildsSharedConnectionCommand(t *testing.T) {
	local := &recordingRunner{out: []byte("ok")}
	ssh := SSH{Target: "nick@10.0.0.2", ControlDir: "/cache/muxsy", local: local}
	output, err := ssh.Run(context.Background(), "tmux", "list-windows", "-a", "-F", "#{session_id}\t#{session_name}")
	if err != nil || string(output) != "ok" {
		t.Fatalf("output=%q err=%v", output, err)
	}
	want := []string{
		"-o", "BatchMode=yes", "-o", "ConnectTimeout=3", "-o", "ControlMaster=auto",
		"-o", "ControlPath=/cache/muxsy/ssh-%C", "-o", "ControlPersist=10m",
		"nick@10.0.0.2", "--", `exec "$SHELL" -lc 'tmux list-windows -a -F '\''#{session_id}	#{session_name}'\'''`,
	}
	if local.name != "ssh" || !reflect.DeepEqual(local.args, want) {
		t.Fatalf("argv = %s %#v", local.name, local.args)
	}
}

func TestSSHRunMarksTransportFailuresUnreachable(t *testing.T) {
	local := &recordingRunner{err: &ExitError{Command: "ssh", Code: 255, Stderr: "debug\nssh: connect to host m port 22: Operation timed out", Err: errors.New("exit status 255")}}
	_, err := SSH{Target: "m", local: local}.Run(context.Background(), "tmux", "list-windows")
	if !errors.Is(err, ErrUnreachable) || err.Error() != "cannot reach m: ssh: connect to host m port 22: Operation timed out: host unreachable" {
		t.Fatalf("err=%v", err)
	}
	for stderr, unreachable := range map[string]bool{
		"Connection closed by 10.0.0.2 port 22": true,
		"remote hook: exiting 255":              false,
		"":                                      false,
	} {
		local.err = &ExitError{Command: "ssh", Code: 255, Stderr: stderr, Err: errors.New("exit status 255")}
		_, err = SSH{Target: "m", local: local}.Run(context.Background(), "tmux", "list-windows")
		if errors.Is(err, ErrUnreachable) != unreachable {
			t.Errorf("stderr %q: err=%v, unreachable want %v", stderr, err, unreachable)
		}
	}
	local.err = &ExitError{Command: "ssh", Code: 1, Err: errors.New("exit status 1")}
	_, err = SSH{Target: "m", local: local}.Run(context.Background(), "tmux", "list-windows")
	if errors.Is(err, ErrUnreachable) {
		t.Fatalf("remote command failure marked unreachable: %v", err)
	}
}

func TestSSHRunDistinguishesAuthenticationFailuresFromNetworkFailures(t *testing.T) {
	for _, tc := range []struct {
		name, stderr string
		want         error
	}{
		{"unknown key", "No ED25519 host key is known for m.\nHost key verification failed.", ErrSSHHostKeyUnverified},
		{"changed key", "WARNING: REMOTE HOST IDENTIFICATION HAS CHANGED!\nHost key verification failed.", ErrSSHHostKeyChanged},
		{"revoked key", "WARNING: REVOKED HOST KEY DETECTED!\nHost key verification failed.", ErrSSHHostKeyChanged},
		{"login denied", "nick@m: Permission denied (publickey).", ErrSSHLoginDenied},
	} {
		t.Run(tc.name, func(t *testing.T) {
			local := &recordingRunner{err: &ExitError{Command: "ssh", Code: 255, Stderr: tc.stderr}}
			_, err := SSH{Target: "m", local: local}.Run(t.Context(), "true")
			if !errors.Is(err, tc.want) || errors.Is(err, ErrUnreachable) {
				t.Fatalf("error = %v, want a distinct %q diagnostic", err, tc.want)
			}
		})
	}
}

func TestLoginShellLinePreservesArguments(t *testing.T) {
	cmd := exec.Command("sh", "-c", loginShellLine(Line("printf", "%s|", "a b", "'q'", "$3")))
	cmd.Env = append(os.Environ(), "SHELL=/bin/sh", "HOME="+t.TempDir())
	output, err := cmd.Output()
	if err != nil {
		t.Fatal(err)
	}
	if string(output) != "a b|'q'|$3|" {
		t.Fatalf("output=%q", output)
	}
}

func TestLoggedRecordsCommandsOnlyWhenDebugIsEnabled(t *testing.T) {
	var buffer bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buffer, &slog.HandlerOptions{Level: slog.LevelDebug}))
	inner := &recordingRunner{err: &ExitError{Command: "tmux", Code: 1, Stderr: "no server", Err: errors.New("exit status 1")}}
	_, _ = Logged(inner, logger, "supermicro").Run(context.Background(), "tmux", "list-windows")
	line := buffer.String()
	for _, want := range []string{"msg=command", "host=supermicro", `cmd="tmux list-windows"`, "exit=1", "no server", "ms="} {
		if !strings.Contains(line, want) {
			t.Fatalf("log line missing %q: %s", want, line)
		}
	}
	buffer.Reset()
	_, _ = Logged(inner, slog.New(slog.DiscardHandler), "local").Run(context.Background(), "tmux", "list-windows")
	if buffer.Len() != 0 {
		t.Fatalf("discard logger wrote %q", buffer.String())
	}
}

// Only this package may start processes, so every command passes through a
// Runner and its logging.
func TestOnlyCommandPackageImportsOSExec(t *testing.T) {
	root := filepath.Join("..", "..")
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if entry.IsDir() {
			switch entry.Name() {
			case "agent", ".agents", ".git":
				return filepath.SkipDir
			}
			// A nested module, such as the e2e suite, is not muxsy's own code.
			if _, err := os.Stat(filepath.Join(path, "go.mod")); err == nil && path != root {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") || filepath.Dir(path) == filepath.Join(root, "internal", "command") {
			return nil
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.ImportsOnly)
		if err != nil {
			return err
		}
		for _, spec := range file.Imports {
			if spec.Path.Value == `"os/exec"` {
				t.Errorf("%s imports os/exec", path)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

func TestLocalRunInputFeedsStandardInput(t *testing.T) {
	output, err := Local{}.RunInput(context.Background(), []byte("line one\nline two"), "cat")
	if err != nil || string(output) != "line one\nline two" {
		t.Fatalf("output=%q err=%v", output, err)
	}
}

// inputRecorder records the standard input it is given.
type inputRecorder struct {
	recordingRunner
	input []byte
}

func (r *inputRecorder) RunInput(ctx context.Context, input []byte, name string, args ...string) ([]byte, error) {
	r.input = input
	return r.Run(ctx, name, args...)
}

func TestRunInputPassesThroughSSHAndTheLogWithoutLoggingTheInput(t *testing.T) {
	var buffer bytes.Buffer
	logger := slog.New(slog.NewTextHandler(&buffer, &slog.HandlerOptions{Level: slog.LevelDebug}))
	local := &inputRecorder{}
	runner := Logged(SSH{Target: "m", local: local}, logger, "m")
	if _, err := RunInput(context.Background(), runner, []byte("secret prompt"), "tmux", "load-buffer", "-"); err != nil {
		t.Fatal(err)
	}
	if string(local.input) != "secret prompt" || local.name != "ssh" {
		t.Fatalf("input=%q name=%q", local.input, local.name)
	}
	if line := buffer.String(); !strings.Contains(line, "stdin_bytes=13") || strings.Contains(line, "secret") {
		t.Fatalf("log line: %s", line)
	}
}

func TestRunInputRefusesARunnerWithoutInput(t *testing.T) {
	runner := &recordingRunner{}
	if _, err := RunInput(context.Background(), runner, []byte("x"), "tmux"); err == nil || runner.name != "" {
		t.Fatalf("err=%v ran=%q", err, runner.name)
	}
}

func TestSSHInteractiveAllowsPromptsAndQuotesTheCommand(t *testing.T) {
	words := NewSSH("nick@10.0.0.2", "/cache").Interactive("muxsy", "internal", "attach-client", "--id", "mbp.ttys004")
	if strings.Contains(strings.Join(words, " "), "BatchMode") || words[0] != "ssh" || words[1] != "-t" {
		t.Fatalf("words=%#v", words)
	}
	remote := words[len(words)-1]
	if remote != `exec "$SHELL" -lc 'muxsy internal attach-client --id mbp.ttys004'` || words[len(words)-2] != "--" || words[len(words)-3] != "nick@10.0.0.2" {
		t.Fatalf("words=%#v", words)
	}
}

func TestMoshOpensThroughTheSharedConnection(t *testing.T) {
	words := NewSSH("nick@10.0.0.2", "/cache").Mosh("muxsy", "internal", "attach-client", "--id", "mbp.ttys004")
	if words[0] != "mosh" || !strings.Contains(words[1], "ControlPath=/cache/ssh-%C") || words[2] != "nick@10.0.0.2" {
		t.Fatalf("words=%#v", words)
	}
	if words[len(words)-1] != `exec "$SHELL" -lc 'muxsy internal attach-client --id mbp.ttys004'` {
		t.Fatalf("words=%#v", words)
	}
}

func TestADetachedProcessGetsTheVariablesSetAndLosesTheOnesUnset(t *testing.T) {
	t.Setenv("MUXSY_TEST_KEPT", "kept")
	t.Setenv("MUXSY_TEST_REPLACED", "old")
	t.Setenv("MUXSY_TEST_UNSET", "gone")
	logPath := filepath.Join(t.TempDir(), "log")
	exited, err := StartDetached("sh", []string{"-c", `echo "$MUXSY_TEST_KEPT,$MUXSY_TEST_REPLACED,$MUXSY_TEST_UNSET" >&2`}, logPath,
		[]string{"MUXSY_TEST_REPLACED=new"}, "MUXSY_TEST_UNSET")
	if err != nil {
		t.Fatal(err)
	}
	if err := <-exited; err != nil {
		t.Fatal(err)
	}
	logged, err := os.ReadFile(logPath)
	if err != nil || string(logged) != "kept,new,\n" {
		t.Fatalf("logged=%q err=%v", logged, err)
	}
}

func TestLinesHandsOverEachLineBeforeTheExit(t *testing.T) {
	var lines []string
	exited, err := Lines(context.Background(), func(line []byte) { lines = append(lines, string(line)) }, "printf", `one\ntwo\n`)
	if err != nil {
		t.Fatal(err)
	}
	if err := <-exited; err != nil || !slices.Equal(lines, []string{"one", "two"}) {
		t.Fatalf("lines=%q err=%v", lines, err)
	}
}

func TestConverseReadsWhatItWritesBackUntilItsInputCloses(t *testing.T) {
	var lines []string
	stdin, exited, err := Converse(context.Background(), Local{}, func(line []byte) { lines = append(lines, string(line)) }, "cat")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := stdin.Write([]byte("one\ntwo\n")); err != nil {
		t.Fatal(err)
	}
	_ = stdin.Close()
	if err := <-exited; err != nil || !slices.Equal(lines, []string{"one", "two"}) {
		t.Fatalf("lines=%q err=%v", lines, err)
	}
}

func TestConverseNeedsARunnerThatCanHoldOne(t *testing.T) {
	if _, _, err := Converse(context.Background(), plain{}, func([]byte) {}, "cat"); err == nil {
		t.Fatal("a plain runner held a conversation")
	}
}

type plain struct{}

func (plain) Run(context.Context, string, ...string) ([]byte, error) { return nil, nil }
