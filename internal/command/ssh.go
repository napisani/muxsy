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

// SSH runs commands on Target without prompting. A nonempty ControlDir
// allows commands to share a connection.
type SSH struct {
	Target     string
	ControlDir string
	local      Runner
}

// NewSSH returns an SSH runner. An empty controlDir forces fresh connections.
func NewSSH(target, controlDir string) SSH {
	return SSH{Target: target, ControlDir: controlDir, local: Local{}}
}

func (s SSH) connectionArgs() []string {
	args := []string{"-o", "ConnectTimeout=3"}
	if s.ControlDir == "" {
		return append(args, "-o", "ControlMaster=no", "-o", "ControlPath=none",
			"-o", "ServerAliveInterval=5", "-o", "ServerAliveCountMax=3")
	}
	// %C keeps the connection socket path under the Unix socket limit.
	return append(args, "-o", "ControlMaster=auto", "-o", "ControlPath="+filepath.Join(s.ControlDir, "ssh-%C"), "-o", "ControlPersist=10m")
}

// BatchArgs are the ssh options for non-interactive commands.
func (s SSH) BatchArgs() []string {
	return append([]string{"-o", "BatchMode=yes"}, s.connectionArgs()...)
}

// Run executes name with args on the remote host's login shell. Network
// failures match ErrUnreachable; SSH authentication failures are distinct.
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
	if reason := SSHAuthenticationFailure(err); reason != nil {
		return output, fmt.Errorf("%w for %s; check with muxsy mesh status", reason, s.Target)
	}
	var exit *ExitError
	if errors.As(err, &exit) && exit.Code == sshTransportFailure && fromSSH(lastLine(exit.Stderr)) {
		return output, fmt.Errorf("cannot reach %s: %s: %w", s.Target, lastLine(exit.Stderr), ErrUnreachable)
	}
	return output, err
}

var (
	ErrSSHHostKeyUnverified = errors.New("SSH host key not verified")
	ErrSSHHostKeyChanged    = errors.New("SSH host key changed or revoked")
	ErrSSHLoginDenied       = errors.New("SSH public-key login denied")
)

// SSHAuthenticationFailure distinguishes a responding server's trust or login
// failure from a route that could not connect. OpenSSH uses 255 for both.
func SSHAuthenticationFailure(err error) error {
	var exit *ExitError
	if !errors.As(err, &exit) || exit.Code != sshTransportFailure {
		return nil
	}
	if strings.Contains(exit.Stderr, "REMOTE HOST IDENTIFICATION HAS CHANGED") || strings.Contains(exit.Stderr, "REVOKED HOST KEY") {
		return ErrSSHHostKeyChanged
	}
	if strings.Contains(lastLine(exit.Stderr), "Host key verification failed") {
		return ErrSSHHostKeyUnverified
	}
	if strings.Contains(lastLine(exit.Stderr), "Permission denied (") {
		return ErrSSHLoginDenied
	}
	return nil
}

// sshFailures are messages ssh prints without its "ssh:" prefix.
var sshFailures = []string{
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
