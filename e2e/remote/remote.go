// Package remote runs another host for end-to-end tests: a container with
// sshd, tmux, git, mosh and a Linux build of muxsy, which a sandbox's
// daemon links to over real ssh.
package remote

import (
	"context"
	"fmt"
	"io"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/moby/moby/api/types/container"
	"github.com/moby/moby/api/types/network"
	"github.com/testcontainers/testcontainers-go"
	tcexec "github.com/testcontainers/testcontainers-go/exec"
	"github.com/testcontainers/testcontainers-go/wait"

	"github.com/napisani/muxsy/e2e/sandbox"
)

// image is the host image's name; Docker keeps it between runs.
const image = "muxsy-e2e-host:latest"

// built is the image and the Linux muxsy, made once per test process.
var built struct {
	once  sync.Once
	dir   string
	muxsy string
	err   error
}

// build makes the image and a Linux muxsy for the Docker host's
// architecture.
func build() (string, error) {
	built.once.Do(func() {
		arch, err := exec.Command("docker", "version", "--format", "{{.Server.Arch}}").Output()
		if err != nil {
			built.err = fmt.Errorf("docker: %w", err)
			return
		}
		root := sandbox.ModuleRoot()
		docker := exec.Command("docker", "build", "--quiet", "--tag", image, filepath.Join(root, "e2e", "remote"))
		if output, err := docker.CombinedOutput(); err != nil {
			built.err = fmt.Errorf("docker build: %w\n%s", err, output)
			return
		}
		built.dir, built.err = os.MkdirTemp("", "muxsy-e2e-linux")
		if built.err != nil {
			return
		}
		built.muxsy = filepath.Join(built.dir, "muxsy")
		compile := exec.Command("go", "build", "-o", built.muxsy, "./cmd/muxsy")
		compile.Dir = root
		compile.Env = append(os.Environ(), "GOOS=linux", "GOARCH="+strings.TrimSpace(string(arch)), "CGO_ENABLED=0")
		if output, err := compile.CombinedOutput(); err != nil {
			built.err = fmt.Errorf("build linux muxsy: %w\n%s", err, output)
		}
	})
	return built.muxsy, built.err
}

// Host is another host, running in a container.
type Host struct {
	t testing.TB
	// Name is its name in init.lua's hosts, and its ssh alias.
	Name      string
	container *testcontainers.DockerContainer
}

// Option changes how a host is started.
type Option func(*[]testcontainers.ContainerCustomizer)

// Hostname names the host's machine, which init.lua sees as muxsy_host.
func Hostname(name string) Option {
	return func(customizers *[]testcontainers.ContainerCustomizer) {
		*customizers = append(*customizers, testcontainers.WithConfigModifier(func(config *container.Config) { config.Hostname = name }))
	}
}

// moshPort is the UDP port mosh-server takes first on a host; mosh's client
// reaches it at the port the server names, so it is published as itself.
const moshPort = "60001"

// Mosh publishes the port mosh-server listens on, for a test attaching over
// mosh; one such host runs at a time.
func Mosh(customizers *[]testcontainers.ContainerCustomizer) {
	*customizers = append(*customizers,
		testcontainers.WithExposedPorts(moshPort+"/udp"),
		testcontainers.WithHostConfigModifier(func(config *container.HostConfig) {
			config.PortBindings = network.PortMap{network.MustParsePort(moshPort + "/udp"): {{HostIP: netip.MustParseAddr("127.0.0.1"), HostPort: moshPort}}}
		}))
}

// Start runs a host called name for the test, and has s reach it over ssh
// by that name: s's ssh goes through a shim adding a config that maps the
// name to the container, with a key made for it. A test with no Docker is
// skipped.
func Start(t *testing.T, s *sandbox.Sandbox, name string, options ...Option) *Host {
	t.Helper()
	testcontainers.SkipIfProviderIsNotHealthy(t)
	muxsy, err := build()
	if err != nil {
		t.Fatal(err)
	}
	key := filepath.Join(s.Root, "ssh", name)
	if err := os.MkdirAll(filepath.Dir(key), 0o700); err != nil {
		t.Fatal(err)
	}
	if output, err := exec.Command("ssh-keygen", "-q", "-t", "ed25519", "-N", "", "-C", "muxsy-e2e", "-f", key).CombinedOutput(); err != nil {
		t.Fatalf("ssh-keygen: %v\n%s", err, output)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	customizers := []testcontainers.ContainerCustomizer{
		testcontainers.WithExposedPorts("22/tcp"),
		testcontainers.WithFiles(
			testcontainers.ContainerFile{HostFilePath: muxsy, ContainerFilePath: "/usr/local/bin/muxsy", FileMode: 0o755},
			testcontainers.ContainerFile{HostFilePath: key + ".pub", ContainerFilePath: "/home/muxsy/.ssh/authorized_keys", FileMode: 0o644},
		),
		testcontainers.WithWaitStrategy(wait.ForListeningPort("22/tcp")),
	}
	for _, option := range options {
		option(&customizers)
	}
	container, err := testcontainers.Run(ctx, image, customizers...)
	testcontainers.CleanupContainer(t, container)
	if err != nil {
		t.Fatal(err)
	}
	host := &Host{t: t, Name: name, container: container}
	host.Run(`mkdir -p ~/.config/muxsy && printf '%s\n' 'capabilities = { federation = { accept = true } }' > ~/.config/muxsy/init.lua`)
	address, err := container.Host(ctx)
	if err != nil {
		t.Fatal(err)
	}
	port, err := container.MappedPort(ctx, "22/tcp")
	if err != nil {
		t.Fatal(err)
	}
	s.AddSSHHost(name, fmt.Sprintf("HostName %s\n  Port %s\n  User muxsy\n  IdentityFile %s\n  IdentitiesOnly yes\n  StrictHostKeyChecking no\n  UserKnownHostsFile /dev/null\n  LogLevel ERROR\n  SendEnv LANG", address, port.Port(), key))
	return host
}

// Run runs a shell command on the host as its user, in a login shell, and
// returns its output, failing the test when it fails.
func (h *Host) Run(command string) string {
	h.t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	code, output, err := h.container.Exec(ctx, []string{"su", "-l", "muxsy", "-c", command}, tcexec.Multiplexed())
	var text []byte
	if output != nil {
		text, _ = io.ReadAll(output)
	}
	if err != nil || code != 0 {
		h.t.Fatalf("on %s: %s: exit %d %v\n%s", h.Name, command, code, err, text)
	}
	return strings.TrimSpace(string(text))
}
