package command

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
)

// ErrUnreachable marks a failure of the SSH connection itself, as opposed to
// the remote command it carried.
var ErrUnreachable = errors.New("host unreachable")

// sshTransportFailure is the status ssh reserves for its own errors.
const sshTransportFailure = 255

// SSH runs commands on Target through one shared connection per host. It
// never prompts: a host that needs a password or a new host key fails.
type SSH struct {
	Target     string
	ControlDir string
	local      Runner
}

// NewSSH returns an SSH runner whose connection sockets live in controlDir.
func NewSSH(target, controlDir string) SSH {
	return SSH{Target: target, ControlDir: controlDir, local: Local{}}
}

func (s SSH) connectionArgs() []string {
	return []string{
		"-o", "ConnectTimeout=3",
		"-o", "ControlMaster=auto",
		// %C hashes the connection so the path stays under the Unix socket limit.
		"-o", "ControlPath=" + filepath.Join(s.ControlDir, "ssh-%C"),
		"-o", "ControlPersist=10m",
	}
}

// BatchArgs are the ssh options for non-interactive commands.
func (s SSH) BatchArgs() []string {
	return append([]string{"-o", "BatchMode=yes"}, s.connectionArgs()...)
}

// Run executes name with args on the remote host's login shell. A failed
// connection returns an error matching ErrUnreachable.
func (s SSH) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	return s.run(ctx, nil, name, args...)
}

// RunInput is Run with input on the remote command's standard input.
func (s SSH) RunInput(ctx context.Context, input []byte, name string, args ...string) ([]byte, error) {
	return s.run(ctx, input, name, args...)
}

func (s SSH) run(ctx context.Context, input []byte, name string, args ...string) ([]byte, error) {
	argv := append(s.BatchArgs(), s.Target, "--", loginShellLine(Line(name, args...)))
	local := s.local
	if local == nil {
		local = Local{}
	}
	var output []byte
	var err error
	if input == nil {
		output, err = local.Run(ctx, "ssh", argv...)
	} else {
		output, err = RunInput(ctx, local, input, "ssh", argv...)
	}
	var exit *ExitError
	if errors.As(err, &exit) && exit.Code == sshTransportFailure && fromSSH(lastLine(exit.Stderr)) {
		return output, fmt.Errorf("cannot reach %s: %s: %w", s.Target, lastLine(exit.Stderr), ErrUnreachable)
	}
	return output, err
}

// sshFailures are messages ssh prints without its "ssh:" prefix.
var sshFailures = []string{
	"Host key verification failed",
	"Permission denied (",
	"Connection closed by",
	"Connection reset by",
	"Connection refused",
	"Connection timed out",
	"kex_exchange_identification",
	"Could not resolve hostname",
	"No route to host",
	"Network is unreachable",
	"Operation timed out",
	"Control socket connect",
	"mux_client",
}

// fromSSH reports whether a status-255 message came from ssh itself rather
// than from a remote command that exited 255.
func fromSSH(message string) bool {
	if strings.HasPrefix(message, "ssh:") {
		return true
	}
	for _, failure := range sshFailures {
		if strings.Contains(message, failure) {
			return true
		}
	}
	return false
}

// Interactive is the program and arguments that run name with args on the
// remote host's login shell in a terminal. It allows prompts, so a first
// connection can ask for a host key or password.
func (s SSH) Interactive(name string, args ...string) []string {
	argv := append([]string{"ssh", "-t"}, s.connectionArgs()...)
	return append(argv, s.Target, "--", loginShellLine(Line(name, args...)))
}

// Mosh is the program and arguments that run name with args on the remote
// host's login shell over mosh, which opens its session through this
// host's shared ssh connection.
func (s SSH) Mosh(name string, args ...string) []string {
	return []string{"mosh", "--ssh=" + Line("ssh", s.connectionArgs()...), s.Target, "--", "sh", "-c", loginShellLine(Line(name, args...))}
}

// loginShellLine runs line in the remote user's login shell. sshd runs commands
// in a non-login shell, whose PATH lacks tools installed only for login (mise).
func loginShellLine(line string) string {
	return `exec "$SHELL" -lc ` + Quote(line)
}

func lastLine(text string) string {
	text = strings.TrimSpace(text)
	if index := strings.LastIndex(text, "\n"); index >= 0 {
		return text[index+1:]
	}
	return text
}
