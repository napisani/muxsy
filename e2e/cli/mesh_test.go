package cli_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/napisani/muxsy/e2e/sandbox"
	"github.com/napisani/muxsy/e2e/tui"
)

func TestMeshExchangePromptsForLoginAndBothKeyApprovals(t *testing.T) {
	if _, err := exec.LookPath("ssh-keygen"); err != nil {
		t.Skip("ssh-keygen is not installed")
	}
	s := sandbox.New(t)
	peer := filepath.Join(s.Home, "peer")
	localKey := makeMeshKey(t, s, s.Home)
	peerKey := makeMeshKey(t, s, peer)
	s.WriteConfig(`hosts = { buildbox = { ssh = { "build-lan", "build-vpn" } } }`)
	const ssh = `#!/bin/sh
set -eu
batch=no
while [ "$1" != -- ]; do
    if [ "$1" = BatchMode=yes ]; then batch=yes; fi
    shift
done
[ "$2" = build-vpn ] || exit 255
HOME="$HOME/peer"
export HOME
if [ ! -s "$HOME/.ssh/authorized_keys" ]; then
    if [ "$batch" = yes ]; then
        printf '%s\n' 'Permission denied (publickey,password).' >&2
        exit 255
    fi
    printf 'Sandbox SSH password: ' >/dev/tty
    IFS= read -r password </dev/tty
    [ "$password" = sandbox-pass ] || exit 1
fi
exec /bin/sh -c "$3"
`
	if err := os.WriteFile(filepath.Join(s.Bin, "ssh"), []byte(ssh), 0o700); err != nil {
		t.Fatal(err)
	}
	s.Tmux("new-session", "-d", "-s", "mesh", "muxsy mesh exchange-ssh buildbox; result=$?; printf '\\nMesh exit: %s\\n' \"$result\"; exec /bin/sh")
	term := tui.Attach(t, s, "mesh")
	term.Expect("via build-vpn? [y/N]")
	term.Type("y")
	term.Press("Enter")
	term.Expect("Sandbox SSH password:")
	term.Type("sandbox-pass")
	term.Press("Enter")
	term.Expect("to log in here? [y/N]")
	term.Type("y")
	term.Press("Enter")
	term.Expect("Mesh exit: 0")
	assertMeshKey(t, peer, localKey)
	assertMeshKey(t, s.Home, peerKey)
}

func makeMeshKey(t *testing.T, s *sandbox.Sandbox, home string) string {
	t.Helper()
	ssh := filepath.Join(home, ".ssh")
	if err := os.MkdirAll(ssh, 0o700); err != nil {
		t.Fatal(err)
	}
	key := filepath.Join(ssh, "id_ed25519")
	if out, err := s.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", "mesh-test", "-f", key).CombinedOutput(); err != nil {
		t.Fatalf("ssh-keygen: %s (%v)", out, err)
	}
	body, err := os.ReadFile(key + ".pub")
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSuffix(strings.TrimSpace(string(body)), " mesh-test")
}

func assertMeshKey(t *testing.T, home, want string) {
	t.Helper()
	keys, err := os.ReadFile(filepath.Join(home, ".ssh", "authorized_keys"))
	if err != nil || strings.TrimSpace(string(keys)) != want {
		t.Fatalf("expected only the approved key in %s/.ssh/authorized_keys: %v", home, err)
	}
}
