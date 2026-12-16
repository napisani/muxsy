package relay

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strconv"

	"github.com/napisani/muxsy/api/apiclient"
	"github.com/napisani/muxsy/internal/command"
	"github.com/napisani/muxsy/internal/host"
)

// SSH reaches a peer over ssh: commands through the shared connection, the
// tunnel through one of its own, so a stuck command cannot take the tunnel
// down with it.
type SSH struct {
	config host.Config
	ssh    command.SSH
	// tunnelDir is a private directory for the tunnel's local socket.
	tunnelDir string
}

func NewSSH(config host.Config, controlDir, tunnelDir string) *SSH {
	return &SSH{config: config, ssh: command.NewSSH(config.Target, controlDir), tunnelDir: tunnelDir}
}

func (t *SSH) muxsy() string {
	if t.config.Muxsy != "" {
		return t.config.Muxsy
	}
	return "muxsy"
}

func (t *SSH) Ensure(ctx context.Context) (apiclient.Reach, error) {
	output, err := t.ssh.Run(ctx, t.muxsy(), "daemon", "ensure", "--json")
	if err != nil {
		return apiclient.Reach{}, err
	}
	var reach apiclient.Reach
	if err := json.Unmarshal(output, &reach); err != nil || reach.Host == "" {
		return apiclient.Reach{}, fmt.Errorf("unexpected answer from muxsy daemon ensure: %q", output)
	}
	return reach, nil
}

func (t *SSH) Code(ctx context.Context, label string) (string, error) {
	output, err := t.ssh.Run(ctx, t.muxsy(), "host", "pair", label, "--json")
	if err != nil {
		return "", err
	}
	var code struct {
		Code string `json:"code"`
	}
	if err := json.Unmarshal(output, &code); err != nil || code.Code == "" {
		return "", fmt.Errorf("unexpected answer from muxsy host pair: %q", output)
	}
	return code.Code, nil
}

// Tunnel forwards a unix socket in the private tunnel directory to the
// peer's loopback port. A TCP port here could be taken by another local user
// between choosing and binding it, and handed this host's token.
func (t *SSH) Tunnel(ctx context.Context, port int) (apiclient.Remote, <-chan error, error) {
	// Each attempt needs its own socket so it cannot read a retiring tunnel.
	placeholder, err := os.CreateTemp(t.tunnelDir, "peer-*.sock")
	if err != nil {
		return apiclient.Remote{}, nil, err
	}
	socket := placeholder.Name()
	if err := placeholder.Close(); err != nil {
		_ = os.Remove(socket)
		return apiclient.Remote{}, nil, err
	}
	done, err := command.Background(ctx, "ssh", "-N",
		"-o", "BatchMode=yes", "-o", "ConnectTimeout=5",
		"-o", "ControlMaster=no", "-o", "ControlPath=none",
		// A tunnel that cannot bind, or a peer that stops answering, ends the
		// process, which the link then sees.
		"-o", "ExitOnForwardFailure=yes", "-o", "ServerAliveInterval=15", "-o", "ServerAliveCountMax=3",
		// OpenSSH replaces the reserved path when it creates the socket.
		"-o", "StreamLocalBindUnlink=yes",
		"-L", socket+":127.0.0.1:"+strconv.Itoa(port), "--", t.config.Target)
	if err != nil {
		_ = os.Remove(socket)
		return apiclient.Remote{}, nil, err
	}
	exited := make(chan error, 1)
	go func() {
		outcome := <-done
		_ = os.Remove(socket)
		exited <- outcome
	}()
	return apiclient.Remote{Socket: socket}, exited, nil
}
