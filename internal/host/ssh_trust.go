package host

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"

	"github.com/napisani/muxsy/internal/command"
)

// HostTrust is a verified host key that has not been written to known_hosts.
type HostTrust struct {
	Name, Fingerprint string
	destination, path string
	record            string
}

// VerifyHostTrust proves the key for destination using a pinned fingerprint or
// an ordinary host key already recorded under reference in ~/.ssh/known_hosts.
func VerifyHostTrust(ctx context.Context, destination, reference, fingerprint string) (HostTrust, error) {
	if reference == "" {
		pin, err := base64.RawStdEncoding.DecodeString(strings.TrimPrefix(fingerprint, "SHA256:"))
		if err != nil || len(pin) != 32 || !strings.HasPrefix(fingerprint, "SHA256:") {
			return HostTrust{}, errors.New("--host-key must be an OpenSSH SHA256: fingerprint")
		}
	} else if !knownHostName(reference) {
		return HostTrust{}, errors.New("--trust-from must be a known_hosts name or IP (use [host]:port for a nondefault port)")
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return HostTrust{}, err
	}
	path := filepath.Join(home, ".ssh", "known_hosts")
	hash, err := trustSettings(ctx, destination, path)
	if err != nil {
		return HostTrust{}, err
	}
	if err := requireUnknownHost(ctx, destination); err != nil {
		return HostTrust{}, err
	}
	return discoverHostTrust(ctx, destination, reference, fingerprint, path, hash)
}

func trustSettings(ctx context.Context, destination, path string) (bool, error) {
	out, err := (command.Local{}).RunBounded(ctx, 64*1024, "ssh", "-G", "--", destination)
	if err != nil {
		return false, fmt.Errorf("read OpenSSH settings: %w", err)
	}
	var files, hash string
	for line := range strings.SplitSeq(string(out), "\n") {
		key, value, _ := strings.Cut(line, " ")
		switch key {
		case "userknownhostsfile":
			files = value
		case "hashknownhosts":
			hash = value
		case "proxyjump", "proxycommand":
			if value != "none" {
				return false, errors.New("host-key enrollment requires a direct SSH destination; verify proxied destinations with OpenSSH directly")
			}
		}
	}
	if files != path && files != path+" "+path+"2" {
		return false, errors.New("this destination uses a custom UserKnownHostsFile; verify it with OpenSSH directly")
	}
	return hash == "yes", nil
}

func hostKeyHandshake(ctx context.Context, destination string, overrides ...string) error {
	// Discovery must not offer a credential to a server we haven't verified.
	args := []string{"-o", "PreferredAuthentications=none", "-o", "IdentityAgent=none", "-o", "VerifyHostKeyDNS=no"}
	args = append(args, overrides...)
	args = append(args, setupSSH(destination, "true", true)...)
	_, err := (command.Local{}).RunBounded(ctx, 4096, "ssh", args...)
	return err
}

func requireUnknownHost(ctx context.Context, destination string) error {
	err := hostKeyHandshake(ctx, destination)
	var exit *command.ExitError
	status := sshStatus(err)
	if status == SSHUntrusted && errors.As(err, &exit) && strings.Contains(exit.Stderr, "host key is known for") && strings.Contains(exit.Stderr, "you have requested strict checking") {
		return nil
	}
	if status == SSHReady || status == SSHNeedsLogin {
		return errors.New("OpenSSH already trusts this destination; omit --trust-from or --host-key to exchange login keys")
	}
	return fmt.Errorf("refusing to add a host key: OpenSSH did not report an unknown key (%s); existing trust is never replaced", status)
}

func discoverHostTrust(ctx context.Context, destination, reference, fingerprint, path string, hash bool) (HostTrust, error) {
	dir, err := os.MkdirTemp("", "muxsy-host-key-")
	if err != nil {
		return HostTrust{}, err
	}
	defer os.RemoveAll(dir)
	capture := filepath.Join(dir, "known_hosts")
	// Only the disposable file may learn an unverified key; it is never used to log in.
	err = hostKeyHandshake(ctx, destination,
		"-o", "StrictHostKeyChecking=accept-new", "-o", "CheckHostIP=no", "-o", "HashKnownHosts=no",
		"-o", "GlobalKnownHostsFile=none", "-o", "KnownHostsCommand=none",
		"-o", `UserKnownHostsFile="`+capture+`"`)
	status := sshStatus(err)
	if status != SSHReady && status != SSHNeedsLogin {
		return HostTrust{}, fmt.Errorf("could not collect the host key (%s)", status)
	}
	body, err := os.ReadFile(capture)
	if err != nil {
		return HostTrust{}, errors.New("OpenSSH did not record a server key")
	}
	record := strings.Fields(string(body))
	if len(record) != 3 || !knownHostName(record[0]) {
		return HostTrust{}, errors.New("expected one OpenSSH host key record")
	}
	key, err := parsePublicKey(ctx, []byte(strings.Join(record[1:], " ")))
	if err != nil {
		return HostTrust{}, err
	}
	if reference != "" {
		if err := matchKnownHost(ctx, path, reference, key); err != nil {
			return HostTrust{}, err
		}
		err := hostKeyHandshake(ctx, destination, "-o", "HostKeyAlias="+reference, "-o", "CheckHostIP=no")
		if status := sshStatus(err); status != SSHReady && status != SSHNeedsLogin {
			return HostTrust{}, fmt.Errorf("OpenSSH did not verify this destination under the existing host identity (%s)", status)
		}
	} else if fingerprint != key.Fingerprint {
		return HostTrust{}, fmt.Errorf("host key mismatch: server presented %s; nothing was saved", key.Fingerprint)
	}
	if hash {
		if _, err := (command.Local{}).Run(ctx, "ssh-keygen", "-H", "-f", capture); err != nil {
			return HostTrust{}, fmt.Errorf("hash the host name: %w", err)
		}
		body, err = os.ReadFile(capture)
		if err != nil {
			return HostTrust{}, err
		}
	}
	return HostTrust{Name: record[0], Fingerprint: key.Fingerprint, destination: destination, path: path, record: strings.TrimSpace(string(body))}, nil
}

func knownHostName(name string) bool {
	return name != "" && strings.IndexFunc(name, func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune(".-_:[]", r))
	}) == -1
}

func knownHostRecords(ctx context.Context, path, name string) (string, error) {
	out, err := (command.Local{}).RunBounded(ctx, 64*1024, "ssh-keygen", "-F", name, "-f", path)
	var exit *command.ExitError
	if errors.As(err, &exit) && exit.Code == 1 && exit.Stderr == "" {
		return "", nil
	}
	return string(out), err
}

func matchKnownHost(ctx context.Context, path, name string, key PublicKey) error {
	records, err := knownHostRecords(ctx, path, name)
	if err != nil {
		return fmt.Errorf("look up the trusted address: %w", err)
	}
	matched := false
	for line := range strings.SplitSeq(records, "\n") {
		fields := strings.Fields(line)
		if len(fields) >= 4 && fields[0] == "@revoked" && fields[2] == key.kind && fields[3] == key.data {
			return errors.New("the matching key for the trusted address is revoked")
		}
		if len(fields) >= 3 && !strings.HasPrefix(fields[0], "#") && !strings.HasPrefix(fields[0], "@") && fields[1] == key.kind && fields[2] == key.data {
			matched = true
		}
	}
	if !matched {
		return fmt.Errorf("the server key %s does not match a key recorded for %s", key.Fingerprint, name)
	}
	return nil
}

// Add appends the verified record without removing or replacing existing trust.
func (trust HostTrust) Add(ctx context.Context) error {
	if err := requireUnknownHost(ctx, trust.destination); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(trust.path), 0o700); err != nil {
		return err
	}
	file, err := os.OpenFile(trust.path, os.O_WRONLY|os.O_CREATE|os.O_APPEND|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0o600)
	if err != nil {
		return err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || !info.Mode().IsRegular() {
		return errors.New("known_hosts must be a regular file")
	}
	if err := syscall.Flock(int(file.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		return fmt.Errorf("lock known_hosts: %w", err)
	}
	records, err := knownHostRecords(ctx, trust.path, trust.Name)
	if err != nil {
		return err
	}
	if records != "" {
		return errors.New("known_hosts already has a record for this name; nothing was changed")
	}
	if _, err := file.WriteString("\n" + trust.record + "\n"); err != nil {
		return err
	}
	return file.Sync()
}
