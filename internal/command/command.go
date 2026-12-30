// Package command owns every external process muxsy starts, locally or
// on another Host over SSH.
package command

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"syscall"
	"time"
)

// Runner executes one command and returns its standard output. A command that
// runs and fails returns an error wrapping *ExitError.
type Runner interface {
	Run(ctx context.Context, name string, args ...string) ([]byte, error)
}

// InputRunner is a Runner that can also give a command data on its standard
// input, which keeps that data out of argv and the command log.
type InputRunner interface {
	Runner
	RunInput(ctx context.Context, input []byte, name string, args ...string) ([]byte, error)
}

// RunInput runs a command with input on its standard input, or fails when
// runner cannot pass input.
func RunInput(ctx context.Context, runner Runner, input []byte, name string, args ...string) ([]byte, error) {
	inputRunner, ok := runner.(InputRunner)
	if !ok {
		return nil, fmt.Errorf("%s: this runner cannot pass standard input", name)
	}
	return inputRunner.RunInput(ctx, input, name, args...)
}

// BoundedRunner is a Runner that can stop a command that prints too much.
type BoundedRunner interface {
	Runner
	RunBounded(ctx context.Context, limit int, name string, args ...string) ([]byte, error)
}

// RunBounded runs a command that fails with ErrOutputLimit once it prints more
// than limit bytes, or fails when runner cannot tell.
func RunBounded(ctx context.Context, runner Runner, limit int, name string, args ...string) ([]byte, error) {
	bounded, ok := runner.(BoundedRunner)
	if !ok {
		return nil, fmt.Errorf("%s: this runner cannot bound output", name)
	}
	return bounded.RunBounded(ctx, limit, name, args...)
}

// DefaultTimeout bounds a command whose context has no deadline.
const DefaultTimeout = 10 * time.Second

const (
	processExitGrace   = time.Second
	maxDiagnosticBytes = 8 * 1024
	maxCommandBytes    = 200
)

// ExitError describes a command that started and exited unsuccessfully.
type ExitError struct {
	Command string
	Code    int
	Stderr  string
	Err     error
}

func (e *ExitError) Error() string {
	command := e.Command
	if len(command) > maxCommandBytes {
		command = command[:maxCommandBytes] + "…"
	}
	if e.Stderr == "" {
		return fmt.Sprintf("%s: %v", command, e.Err)
	}
	return fmt.Sprintf("%s: %v: %s", command, e.Err, e.Stderr)
}

func (e *ExitError) Unwrap() error { return e.Err }

// ExitCode reports the status of a command that ran and failed. It reports
// false for errors that did not come from a finished command.
func ExitCode(err error) (int, bool) {
	var exit *ExitError
	if !errors.As(err, &exit) {
		return 0, false
	}
	return exit.Code, true
}

// Local runs commands as child processes of muxsy. A timed-out command
// is killed with its whole process group and reports context.DeadlineExceeded.
type Local struct{}

func (local Local) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	return local.run(ctx, nil, 0, name, args...)
}

func (local Local) RunInput(ctx context.Context, input []byte, name string, args ...string) ([]byte, error) {
	return local.run(ctx, input, 0, name, args...)
}

// ErrOutputLimit means a command produced more than its caller can display.
var ErrOutputLimit = errors.New("the command printed more than muxsy reads")

func (local Local) RunBounded(ctx context.Context, limit int, name string, args ...string) ([]byte, error) {
	return local.run(ctx, nil, limit, name, args...)
}

func (Local) run(ctx context.Context, input []byte, limit int, name string, args ...string) ([]byte, error) {
	ctx, cmd, cancel := localCommand(ctx, name, args...)
	defer cancel()
	if input != nil {
		cmd.Stdin = bytes.NewReader(input)
	}
	var stderr boundedBuffer
	cmd.Stderr = &stderr
	var output []byte
	var err error
	if limit > 0 {
		stdout := outputBuffer{limit: limit}
		cmd.Stdout = &stdout
		err = cmd.Run()
		if stdout.exceeded {
			return nil, ErrOutputLimit
		}
		output = stdout.buffer.Bytes()
	} else {
		output, err = cmd.Output()
	}
	if err == nil {
		return output, nil
	}
	commandLine := Line(name, args...)
	if ctx.Err() != nil {
		return output, &ExitError{Command: commandLine, Code: -1, Stderr: strings.TrimSpace(stderr.String()), Err: ctx.Err()}
	}
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		return output, &ExitError{Command: commandLine, Code: exitErr.ExitCode(), Stderr: strings.TrimSpace(stderr.String()), Err: err}
	}
	return output, fmt.Errorf("%s: %w", commandLine, err)
}

func localCommand(ctx context.Context, name string, args ...string) (context.Context, *exec.Cmd, context.CancelFunc) {
	cancel := func() {}
	if _, ok := ctx.Deadline(); !ok {
		ctx, cancel = context.WithTimeout(ctx, DefaultTimeout)
	}
	cmd := exec.CommandContext(ctx, name, args...)
	// Hook scripts and repos' teardowns spawn children that would outlive a
	// killed parent and hold its output pipes open.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error {
		err := syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		if errors.Is(err, syscall.ESRCH) {
			return os.ErrProcessDone
		}
		return err
	}
	cmd.WaitDelay = processExitGrace
	return ctx, cmd, cancel
}

// ScanNUL streams records with backpressure so a caller can stop a large listing early.
func (Local) ScanNUL(ctx context.Context, visit func(string) error, name string, args ...string) error {
	ctx, cmd, cancel := localCommand(ctx, name, args...)
	defer cancel()
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	var stderr boundedBuffer
	cmd.Stderr = &stderr
	if err = cmd.Start(); err != nil {
		return err
	}
	scan := bufio.NewScanner(stdout)
	scan.Split(func(data []byte, eof bool) (int, []byte, error) {
		if i := bytes.IndexByte(data, 0); i >= 0 {
			return i + 1, data[:i], nil
		}
		if eof && len(data) > 0 {
			return 0, nil, io.ErrUnexpectedEOF
		}
		return 0, nil, nil
	})
	for scan.Scan() {
		if err = ctx.Err(); err != nil {
			break
		}
		if err = visit(scan.Text()); err != nil {
			break
		}
	}
	if err == nil {
		err = scan.Err()
	}
	if err != nil {
		_ = cmd.Cancel()
	}
	waitErr := cmd.Wait()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil {
		return err
	}
	if waitErr != nil {
		return fmt.Errorf("%s: %w: %s", name, waitErr, strings.TrimSpace(stderr.String()))
	}
	return nil
}

// Line renders a command for diagnostics and for a POSIX shell to run.
func Line(name string, args ...string) string {
	words := make([]string, 0, len(args)+1)
	words = append(words, Quote(name))
	for _, arg := range args {
		words = append(words, Quote(arg))
	}
	return strings.Join(words, " ")
}

// Quote makes one argument a single word for a POSIX shell.
func Quote(arg string) string {
	if arg == "" {
		return "''"
	}
	safe := true
	for _, r := range arg {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("@%+=:,./_-", r)) {
			safe = false
			break
		}
	}
	if safe {
		return arg
	}
	return "'" + strings.ReplaceAll(arg, "'", `'\''`) + "'"
}

type outputBuffer struct {
	buffer   bytes.Buffer
	limit    int
	exceeded bool
}

func (b *outputBuffer) Write(p []byte) (int, error) {
	if len(p) > b.limit-b.buffer.Len() {
		b.exceeded = true
		return 0, ErrOutputLimit
	}
	return b.buffer.Write(p)
}

type boundedBuffer struct{ buffer bytes.Buffer }

func (b *boundedBuffer) Write(data []byte) (int, error) {
	length := len(data)
	remaining := maxDiagnosticBytes - b.buffer.Len()
	if remaining <= 0 {
		return length, nil
	}
	if len(data) > remaining {
		data = data[:remaining]
	}
	_, _ = b.buffer.Write(data)
	return length, nil
}

func (b *boundedBuffer) String() string { return b.buffer.String() }

// StartDetached starts a long-lived process in its own session, in /, with
// standard input and output discarded and standard error appended to logPath.
// Variables in set, as KEY=VALUE, are added to its environment, and those
// named in unset removed. The channel yields the process's exit, should it
// exit while this process runs.
func StartDetached(name string, args []string, logPath string, set []string, unset ...string) (<-chan error, error) {
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", logPath, err)
	}
	defer logFile.Close()
	cmd := exec.Command(name, args...)
	cmd.Dir = "/"
	cmd.Stderr = logFile
	// A new session has no controlling terminal, so closing the terminal that
	// started it sends no hangup.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	for _, variable := range os.Environ() {
		key, _, _ := strings.Cut(variable, "=")
		if !slices.Contains(unset, key) {
			cmd.Env = append(cmd.Env, variable)
		}
	}
	// A variable both inherited and set takes the later, set value.
	cmd.Env = append(cmd.Env, set...)
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start %s: %w", name, err)
	}
	exited := make(chan error, 1)
	go func() { exited <- cmd.Wait() }()
	return exited, nil
}

// Background starts name and returns at once; the channel yields its exit.
// Ending ctx kills it.
func Background(ctx context.Context, name string, args ...string) (<-chan error, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start %s: %w", name, err)
	}
	exited := make(chan error, 1)
	go func() {
		err := cmd.Wait()
		if err != nil && stderr.Len() > 0 {
			err = fmt.Errorf("%s: %w: %s", name, err, lastLine(stderr.String()))
		}
		exited <- err
	}()
	return exited, nil
}

// Lines starts name and calls line with each line it writes to stdout, until
// it exits or ctx ends, which kills it. The channel yields its exit once every
// line is handled.
func Lines(ctx context.Context, line func([]byte), name string, args ...string) (<-chan error, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("start %s: %w", name, err)
	}
	exited := make(chan error, 1)
	go func() {
		lines := bufio.NewScanner(stdout)
		lines.Buffer(nil, 1<<20)
		for lines.Scan() {
			line(lines.Bytes())
		}
		err := cmd.Wait()
		if err != nil && stderr.Len() > 0 {
			err = fmt.Errorf("%s: %w: %s", name, err, lastLine(stderr.String()))
		}
		exited <- err
	}()
	return exited, nil
}

// Converser is a Runner that can also hold a conversation with a long-running
// command: write to its standard input while reading its output.
type Converser interface {
	Runner
	Converse(ctx context.Context, line func([]byte), name string, args ...string) (io.WriteCloser, <-chan error, error)
}

// Converse starts name through runner and returns its standard input; line,
// the channel and ending ctx behave as for Lines. It fails when runner cannot
// hold a conversation.
func Converse(ctx context.Context, runner Runner, line func([]byte), name string, args ...string) (io.WriteCloser, <-chan error, error) {
	converser, ok := runner.(Converser)
	if !ok {
		return nil, nil, fmt.Errorf("%s: this runner cannot hold a conversation", name)
	}
	return converser.Converse(ctx, line, name, args...)
}

// maxLine bounds one line a conversation reads: a terminal's output arrives a
// line per read of its program's output.
const maxLine = 4 << 20

func (Local) Converse(ctx context.Context, line func([]byte), name string, args ...string) (io.WriteCloser, <-chan error, error) {
	cmd := exec.CommandContext(ctx, name, args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.WaitDelay = processExitGrace
	var stderr boundedBuffer
	cmd.Stderr = &stderr
	stdin, err := cmd.StdinPipe()
	if err != nil {
		return nil, nil, err
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return nil, nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, nil, fmt.Errorf("start %s: %w", name, err)
	}
	exited := make(chan error, 1)
	go func() {
		lines := bufio.NewScanner(stdout)
		lines.Buffer(nil, maxLine)
		for lines.Scan() {
			line(lines.Bytes())
		}
		scanErr := lines.Err()
		// A reader that stopped early leaves the command blocked on a full pipe.
		if scanErr != nil {
			_ = syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL)
		}
		err := cmd.Wait()
		switch {
		case scanErr != nil:
			err = fmt.Errorf("%s: %w", name, scanErr)
		case err != nil && stderr.String() != "":
			err = fmt.Errorf("%s: %w: %s", name, err, lastLine(stderr.String()))
		}
		exited <- err
	}()
	return stdin, exited, nil
}

// Find is the path of the program name on PATH.
func Find(name string) (string, error) { return exec.LookPath(name) }

// InteractiveCommand prepares argv for a caller that owns the terminal.
func InteractiveCommand(argv []string, dir string, env []string) *exec.Cmd {
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Dir = dir
	if len(env) > 0 {
		cmd.Env = append(cmd.Environ(), env...)
	}
	return cmd
}

// Interact runs argv on the given terminal streams until it exits. A
// non-zero exit is an error naming the status.
func Interact(argv []string, stdin io.Reader, stdout, stderr io.Writer) error {
	cmd := InteractiveCommand(argv, "", nil)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = stdin, stdout, stderr
	err := cmd.Run()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return fmt.Errorf("%s", exit.String())
	}
	return err
}
