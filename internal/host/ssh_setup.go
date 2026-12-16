package host

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/napisani/muxsy/internal/command"
)

const publicKeyLimit = 16 * 1024

// SSHStatus describes a fresh, noninteractive public-key login attempt.
type SSHStatus string

const (
	SSHReady       SSHStatus = "public-key login works"
	SSHNeedsLogin  SSHStatus = "public-key login denied"
	SSHUntrusted   SSHStatus = "host key not verified"
	SSHChanged     SSHStatus = "host key changed or revoked"
	SSHUnavailable SSHStatus = "unavailable"
)

func ProbeSSH(ctx context.Context, destination string) SSHStatus {
	_, err := (command.Local{}).RunBounded(ctx, 4096, "ssh", setupSSH(destination, "true", true)...)
	return sshStatus(err)
}

func sshStatus(err error) SSHStatus {
	if err == nil {
		return SSHReady
	}
	var exit *command.ExitError
	if !errors.As(err, &exit) || exit.Code != 255 {
		return SSHUnavailable
	}
	switch {
	case strings.Contains(exit.Stderr, "REMOTE HOST IDENTIFICATION HAS CHANGED"), strings.Contains(exit.Stderr, "REVOKED HOST KEY"):
		return SSHChanged
	case strings.Contains(exit.Stderr, "Host key verification failed"):
		return SSHUntrusted
	case strings.Contains(exit.Stderr, "Permission denied ("):
		return SSHNeedsLogin
	default:
		return SSHUnavailable
	}
}

func setupSSH(destination, remote string, batch bool) []string {
	args := []string{
		"-o", "BatchMode=no", "-o", "StrictHostKeyChecking=yes", "-o", "UpdateHostKeys=no",
		"-o", "ControlMaster=no", "-o", "ControlPath=none", "-o", "ForwardAgent=no", "-o", "ForwardX11=no",
		"-o", "ClearAllForwardings=yes", "-o", "PermitLocalCommand=no", "-o", "RemoteCommand=none", "-T",
		"-o", "ConnectTimeout=4", "-o", "ConnectionAttempts=1", "-o", "NumberOfPasswordPrompts=1",
	}
	if batch {
		args[1] = "BatchMode=yes"
		args = append(args, "-o", "PreferredAuthentications=publickey")
	}
	return append(args, "--", destination, remote)
}

// PublicKey is one validated SSH public key without a comment or options.
type PublicKey struct {
	Fingerprint string
	kind, data  string
}

func LocalPublicKey(ctx context.Context, path string) (PublicKey, error) {
	if filepath.Ext(path) != ".pub" {
		return PublicKey{}, errors.New("the local identity must name a .pub file")
	}
	file, err := os.Open(path)
	if err != nil {
		return PublicKey{}, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return PublicKey{}, errors.New("the public key is not a regular file")
	}
	body, err := io.ReadAll(io.LimitReader(file, publicKeyLimit+1))
	if err != nil {
		return PublicKey{}, err
	}
	return parsePublicKey(ctx, body)
}

func ValidatePeerKeyFile(file string) error {
	if filepath.Base(file) != file || filepath.Ext(file) != ".pub" || strings.ContainsAny(file, "\\\r\n\x00") {
		return errors.New("peer key must be a .pub filename under ~/.ssh")
	}
	return nil
}

func PeerPublicKey(ctx context.Context, destination, file string) (PublicKey, error) {
	if err := ValidatePeerKeyFile(file); err != nil {
		return PublicKey{}, err
	}
	remote := command.Line("sh", "-c", `exec cat "$HOME/.ssh/$1"`, "muxsy", file)
	body, err := (command.Local{}).RunBounded(ctx, publicKeyLimit, "ssh", setupSSH(destination, remote, true)...)
	if err != nil {
		return PublicKey{}, fmt.Errorf("could not read the peer's ~/.ssh/%s", file)
	}
	return parsePublicKey(ctx, body)
}

func parsePublicKey(ctx context.Context, body []byte) (PublicKey, error) {
	text := strings.TrimSpace(string(body))
	fields := strings.Fields(text)
	if len(body) > publicKeyLimit || len(fields) < 2 || strings.ContainsAny(text, "\r\n\x00") {
		return PublicKey{}, errors.New("expected one SSH public key")
	}
	kind, data := fields[0], fields[1]
	switch kind {
	case "ssh-ed25519", "ssh-rsa", "ecdsa-sha2-nistp256", "ecdsa-sha2-nistp384", "ecdsa-sha2-nistp521",
		"sk-ssh-ed25519@openssh.com", "sk-ecdsa-sha2-nistp256@openssh.com":
	default:
		return PublicKey{}, errors.New("expected an SSH public key without authorization options")
	}
	canonical := kind + " " + data + "\n"
	output, err := (command.Local{}).RunInput(ctx, []byte(canonical), "ssh-keygen", "-l", "-E", "sha256", "-f", "-")
	fingerprint := strings.Fields(string(output))
	if err != nil || len(fingerprint) < 2 || !strings.HasPrefix(fingerprint[1], "SHA256:") {
		return PublicKey{}, errors.New("could not validate the public key with ssh-keygen")
	}
	return PublicKey{Fingerprint: fingerprint[1], kind: kind, data: data}, nil
}

// Check the key even on lines with command= or from= restrictions, so an
// existing restricted key does not get an unrestricted second entry.
const addAuthorizedKey = `set -eu
umask 077
cd "$HOME"
test ! -L .ssh || exit 1
mkdir -p .ssh
cd .ssh
mkdir .muxsy-authorized-keys.lock || exit 1
trap 'rmdir .muxsy-authorized-keys.lock' EXIT
trap 'exit 1' HUP INT TERM
test ! -L authorized_keys || exit 1
if test -e authorized_keys; then
    test -f authorized_keys || exit 1
    found=$(awk -v kind="$1" -v key="$2" '
        /^[[:space:]]*#/ { next }
        { for (i=1; i<NF; i++) if ($i==kind && $(i+1)==key) { print "yes"; exit } }
    ' authorized_keys)
    if test "$found" = yes; then
        printf '%s\n' 'Key already present; existing restrictions unchanged.'
        exit 0
    fi
fi
printf '\n%s %s\n' "$1" "$2" >> authorized_keys
printf '%s\n' 'Public key added to ~/.ssh/authorized_keys.'
`

func (key PublicKey) AuthorizeOnPeer(destination string, stdout, stderr io.Writer) error {
	remote := command.Line("sh", "-c", addAuthorizedKey, "muxsy", key.kind, key.data)
	return command.Interact(append([]string{"ssh"}, setupSSH(destination, remote, false)...), nil, stdout, stderr)
}

func (key PublicKey) AuthorizeLocally(ctx context.Context) ([]byte, error) {
	output, err := (command.Local{}).Run(ctx, "sh", "-c", addAuthorizedKey, "muxsy", key.kind, key.data)
	if err != nil {
		return nil, errors.New("could not update the local ~/.ssh/authorized_keys")
	}
	return output, nil
}
