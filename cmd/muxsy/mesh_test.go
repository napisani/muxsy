package main

import (
	"bufio"
	"bytes"
	"encoding/json"
	"flag"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/ui/cli"
)

func TestMeshStatusChecksAliasesWithoutChangingKeys(t *testing.T) {
	world := meshWorld(t)
	var checks []api.MeshPeer
	code, stdout := world.run(t, "", "status", "--json")
	if err := json.Unmarshal([]byte(stdout), &checks); err != nil || code != 0 || len(checks) != 1 || len(checks[0].Routes) != 3 {
		t.Fatalf("status=%d output=%s err=%v", code, stdout, err)
	}
	routes := checks[0].Routes
	if routes[0].Status != "host key not verified" || routes[1].Status != "unavailable" || routes[2].Status != "public-key login works" {
		t.Fatalf("unexpected routes: %+v", routes)
	}
	world.expectAuth(t, world.local, "")
	world.expectAuth(t, world.peer, "")
}

func TestMeshExchangeAsksSeparatelyAndOnlyWritesViaTheVerifiedAlias(t *testing.T) {
	world := meshWorld(t)
	if code, output := world.run(t, "no\n", "exchange-ssh", "box"); code != 0 || !strings.Contains(output, " via tailnet?") {
		t.Fatalf("decline: %d %s", code, output)
	}
	world.expectAuth(t, world.local, "")
	world.expectAuth(t, world.peer, "")

	if code, output := world.run(t, "yes\nno\n", "exchange-ssh", "box"); code != 1 ||
		strings.Count(output, "SHA256:") != 2 || !strings.Contains(output, "outbound login works; reverse key not installed (declined)") {
		t.Fatalf("outbound only: %d %s", code, output)
	}
	world.expectAuth(t, world.local, "")
	world.expectAuth(t, world.peer, world.local.key)

	restricted := `from="192.0.2.2",restrict ` + world.peer.key
	if err := os.WriteFile(world.local.auth, []byte(restricted+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if code, output := world.run(t, "yes\nyes\n", "exchange-ssh", "--all"); code != 0 || !strings.Contains(output, "reverse network reachability and login were not tested") {
		t.Fatalf("mutual: %d %s", code, output)
	}
	world.expectAuth(t, world.local, restricted)
	world.expectAuth(t, world.peer, world.local.key)
}

func TestMeshExchangeBootstrapsAReachablePeerAndInstallsTheApprovedReverseKey(t *testing.T) {
	world := meshWorld(t)
	t.Setenv("MESH_TEST_BOOTSTRAP", "1")
	if code, output := world.run(t, "", "status", "box"); code != 1 || !strings.Contains(output, "public-key login denied") {
		t.Fatalf("status before installing a key: %d %s", code, output)
	}
	if code, output := world.run(t, "y\ny\n", "exchange-ssh", "box"); code != 0 {
		t.Fatalf("exchange: %d %s", code, output)
	}
	world.expectAuth(t, world.local, world.peer.key)
	world.expectAuth(t, world.peer, world.local.key)
}

func TestMeshExchangeEnrollsHostTrustSeparatelyFromLoginKeys(t *testing.T) {
	for _, proof := range []string{"--trust-from", "--host-key"} {
		t.Run(proof, func(t *testing.T) {
			world := meshWorld(t)
			path := filepath.Join(world.local.path, ".ssh", "known_hosts")
			var initial string
			if proof == "--trust-from" {
				initial = "192.0.2.5 " + world.peer.key + "\n"
				if err := os.WriteFile(path, []byte(initial), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			arg := "192.0.2.5"
			if proof == "--host-key" {
				keygen := exec.Command("ssh-keygen", "-l", "-E", "sha256", "-f", "-")
				keygen.Stdin = strings.NewReader(world.peer.key + "\n")
				out, err := keygen.Output()
				if err != nil {
					t.Fatal(err)
				}
				arg = strings.Fields(string(out))[1]
			}
			args := []string{"exchange-ssh", "--destination", "untrusted", proof, arg, "box"}
			if code, output := world.run(t, "no\n", args...); code != 1 || !strings.Contains(output, "host key not saved (declined)") {
				t.Fatalf("decline trust: %d %s", code, output)
			}
			expectMeshKnownHosts(t, path, initial)
			if code, output := world.run(t, "yes\nno\n", args...); code != 0 || !strings.Contains(output, "Host key saved") || !strings.Contains(output, " via untrusted?") {
				t.Fatalf("trust only: %d %s", code, output)
			}
			expectMeshKnownHosts(t, path, initial+"\nuntrusted "+world.peer.key+"\n")
			world.expectAuth(t, world.local, "")
			world.expectAuth(t, world.peer, "")
			if code, output := world.run(t, "yes\nyes\n", "exchange-ssh", "--destination", "untrusted", "box"); code != 0 || !strings.Contains(output, "reverse network reachability and login were not tested") {
				t.Fatalf("exchange: %d %s", code, output)
			}
			world.expectAuth(t, world.local, world.peer.key)
			world.expectAuth(t, world.peer, world.local.key)
		})
	}
}

func TestMeshExchangeNeverEnrolsAMismatchedChangedOrRevokedHostKey(t *testing.T) {
	world := meshWorld(t)
	path := filepath.Join(world.local.path, ".ssh", "known_hosts")
	wrongPin := "SHA256:" + strings.Repeat("A", 43)
	if code, output := world.run(t, "yes\n", "exchange-ssh", "--destination", "untrusted", "--host-key", wrongPin, "box"); code != 1 || !strings.Contains(output, "host key mismatch") {
		t.Fatalf("fingerprint mismatch: %d %s", code, output)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("fingerprint mismatch wrote known_hosts: %v", err)
	}
	for _, tt := range []struct{ name, initial, want string }{
		{"wrong reference", "192.0.2.5 " + world.local.key + "\n", "does not match"},
		{"changed destination", "192.0.2.5 " + world.peer.key + "\nuntrusted " + world.local.key + "\n", "host key changed or revoked"},
		{"revoked reference", "192.0.2.5 " + world.peer.key + "\n@revoked 192.0.2.5 " + world.peer.key + "\n", "the matching key for the trusted address is revoked"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			if err := os.WriteFile(path, []byte(tt.initial), 0o600); err != nil {
				t.Fatal(err)
			}
			code, output := world.run(t, "yes\nyes\nyes\n", "exchange-ssh", "--destination", "untrusted", "--trust-from", "192.0.2.5", "box")
			if code != 1 || !strings.Contains(output, tt.want) || strings.Contains(output, "[y/N]") {
				t.Fatalf("refusal: %d %s", code, output)
			}
			expectMeshKnownHosts(t, path, tt.initial)
			world.expectAuth(t, world.local, "")
			world.expectAuth(t, world.peer, "")
		})
	}
}

func expectMeshKnownHosts(t *testing.T, path, want string) {
	t.Helper()
	body, err := os.ReadFile(path)
	if want == "" && os.IsNotExist(err) {
		return
	}
	if err != nil || string(body) != want {
		t.Fatalf("known_hosts: got %q, want %q, err=%v", body, want, err)
	}
}

type meshTestHome struct{ path, key, auth string }

type meshTestWorld struct{ local, peer meshTestHome }

func meshWorld(t *testing.T) meshTestWorld {
	t.Helper()
	sshKeygen, err := exec.LookPath("ssh-keygen")
	if err != nil {
		t.Skip("ssh-keygen is not installed")
	}
	makeHome := func() meshTestHome {
		home := t.TempDir()
		dir := filepath.Join(home, ".ssh")
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, "id_ed25519")
		if out, err := exec.Command(sshKeygen, "-q", "-t", "ed25519", "-N", "", "-C", "mesh-test", "-f", path).CombinedOutput(); err != nil {
			t.Fatalf("keygen: %v: %s", err, out)
		}
		body, err := os.ReadFile(path + ".pub")
		if err != nil {
			t.Fatal(err)
		}
		return meshTestHome{path: home, key: strings.TrimSuffix(strings.TrimSpace(string(body)), " mesh-test"), auth: filepath.Join(dir, "authorized_keys")}
	}
	world := meshTestWorld{local: makeHome(), peer: makeHome()}
	bin := t.TempDir()
	const ssh = `#!/bin/sh
set -eu
if [ "$1" = -G ]; then
  printf 'userknownhostsfile %s/.ssh/known_hosts %s/.ssh/known_hosts2\n' "$HOME" "$HOME"
  exit 0
fi
strict=no
fresh=no
forwards=no
batch=no
noauth=no
alias=
capture=
while [ "$1" != -- ]; do
  case "$1" in
    -o) case "$2" in
          BatchMode=yes) batch=yes;;
          StrictHostKeyChecking=yes) [ "$strict" != no ] || strict=yes;;
          StrictHostKeyChecking=accept-new) strict=scratch;;
          PreferredAuthentications=none) noauth=yes;;
          HostKeyAlias=*) alias=${2#HostKeyAlias=};;
          UserKnownHostsFile=*) capture=$(printf '%s' "$2" | cut -d '"' -f 2);;
          ControlPath=none) fresh=yes;;
          ClearAllForwardings=yes) forwards=yes;;
        esac
        shift 2;;
    -T) shift;;
    *) exit 1;;
  esac
done
[ "$fresh$forwards" = yesyes ]
if [ "$strict" = scratch ]; then
  [ "$noauth" = yes ] && [ "$2" = untrusted ] && [ -n "$capture" ]
  [ "$capture" != "$HOME/.ssh/known_hosts" ]
  printf 'untrusted %s\n' "$MESH_TEST_SERVER_KEY" > "$capture"
  echo 'Permission denied (publickey,password).' >&2
  exit 255
fi
[ "$strict" = yes ]
if [ -n "$alias" ]; then
  [ "$noauth" = yes ] && [ "$2" = untrusted ]
  grep -Fxq "$alias $MESH_TEST_SERVER_KEY" "$HOME/.ssh/known_hosts"
  echo 'Permission denied (publickey,password).' >&2
  exit 255
fi
case "$2" in
  untrusted)
    if ! grep -Fxq "untrusted $MESH_TEST_SERVER_KEY" "$HOME/.ssh/known_hosts" 2>/dev/null; then
      if grep -q '^untrusted ' "$HOME/.ssh/known_hosts" 2>/dev/null; then
        echo 'WARNING: REMOTE HOST IDENTIFICATION HAS CHANGED!' >&2
      else
        echo 'No ED25519 host key is known for untrusted and you have requested strict checking.' >&2
        echo 'Host key verification failed.' >&2
      fi
      exit 255
    fi
    export HOME="$MESH_TEST_PEER_HOME"
    exec /bin/sh -c "$3";;
  lan) echo 'ssh: Could not resolve hostname lan' >&2; exit 255;;
  tailnet)
    export HOME="$MESH_TEST_PEER_HOME"
    if [ "${MESH_TEST_BOOTSTRAP:-0}$batch" = 1yes ] && [ ! -s "$HOME/.ssh/authorized_keys" ]; then
      echo 'Permission denied (publickey,password).' >&2
      exit 255
    fi
    exec /bin/sh -c "$3";;
  *) exit 1;;
esac
`
	if err := os.WriteFile(filepath.Join(bin, "ssh"), []byte(ssh), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", world.local.path)
	t.Setenv("MESH_TEST_PEER_HOME", world.peer.path)
	t.Setenv("MESH_TEST_SERVER_KEY", world.peer.key)
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	return world
}

func (w meshTestWorld) run(t *testing.T, input string, args ...string) (int, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	env := withConfig(t, environment{stdout: &stdout, stderr: &stderr, self: "local"}, `hosts = { box = { ssh = { "untrusted", "lan", "tailnet" } } }`)
	var code int
	if args[0] == "status" {
		code = runMesh(env, args)
	} else {
		set := flag.NewFlagSet("exchange-ssh", flag.ContinueOnError)
		opts := cli.MeshExchangeFlags(set)
		if err := set.Parse(args[1:]); err != nil || !meshExchangeTargets(*opts, set.Args()) {
			t.Fatalf("unexpected exchange usage: %v", err)
		}
		code = exchangeMeshKeys(env, bufio.NewReader(strings.NewReader(input)), set.Arg(0), *opts)
	}
	return code, stdout.String() + stderr.String()
}

func (w meshTestWorld) expectAuth(t *testing.T, home meshTestHome, want string) {
	t.Helper()
	body, err := os.ReadFile(home.auth)
	if want == "" && os.IsNotExist(err) {
		return
	}
	if err != nil || strings.TrimSpace(string(body)) != want {
		t.Fatalf("authorized_keys: got %q, want %q, err=%v", body, want, err)
	}
}
