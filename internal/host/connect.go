package host

import "github.com/napisani/muxsy/internal/command"

// Connector reaches another host's terminal: how this host runs a program
// there with its own terminal attached.
type Connector interface {
	// Command is the program and arguments, run here, that run argv there.
	Command(argv ...string) []string
}

// FallbackSeparator comes before the command to run when the first cannot
// start, as `muxsy internal host-window` reads it. ssh's own arguments
// already use "--".
const FallbackSeparator = "--or"

// SSHConnector connects over ssh.
type SSHConnector struct{ SSH command.SSH }

func (c SSHConnector) Command(argv ...string) []string {
	return c.SSH.Interactive(argv[0], argv[1:]...)
}

// MoshConnector connects over mosh, which survives a changing network,
// through ssh's control connection, and over ssh when mosh cannot start
// there, as on a host with no mosh-server.
type MoshConnector struct{ SSH command.SSH }

func (c MoshConnector) Command(argv ...string) []string {
	mosh := append(c.SSH.Mosh(argv[0], argv[1:]...), FallbackSeparator)
	return append(mosh, SSHConnector(c).Command(argv...)...)
}
