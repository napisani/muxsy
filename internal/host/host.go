// Package host owns the machines the picker reaches and the host-side jobs
// features ask of them.
package host

import (
	"fmt"
	"net/netip"
	"os"
	"regexp"
	"slices"
	"strings"

	"github.com/napisani/muxsy/internal/hook"
)

// Name identifies a Host: Local, or a configured remote name.
type Name string

const Local Name = "local"

// Config is one entry of init.lua's hosts list.
type Config struct {
	Name      Name
	Target    string
	Fallbacks []string
	// Muxsy is the command that runs muxsy on the host; empty is "muxsy" on
	// its login shell's PATH.
	Muxsy string
	// Attach is how a window attaches to the host's multiplexer: AttachSSH, the
	// default, or AttachMosh.
	Attach string
	// Listen is the network listener's address on this host, an IP and
	// port, or empty to take init.lua's listen.
	Listen string
}

const (
	AttachSSH  = "ssh"
	AttachMosh = "mosh"
)

var validName = regexp.MustCompile(`^[a-z0-9][a-z0-9-]*$`)

// Peers checks a hosts list and drops the entry for self, by name or by its
// ssh target's host, so one list serves every machine.
func Peers(configs []Config, self Name) ([]Config, error) {
	var peers []Config
	seen := make(map[Name]bool)
	for _, config := range configs {
		name := config.Name
		if !validName.MatchString(string(name)) || name == Local {
			return nil, fmt.Errorf("invalid host name %q: use lowercase letters, digits and dashes, not %q", name, Local)
		}
		if err := sshDestinations(config.Destinations()).Validate(); err != nil {
			return nil, fmt.Errorf("host %s: %w", name, err)
		}
		if strings.HasPrefix(config.Muxsy, "-") {
			return nil, fmt.Errorf("invalid muxsy command for host %s", name)
		}
		if seen[name] {
			return nil, fmt.Errorf("duplicate host %q", name)
		}
		seen[name] = true
		if config.Reaches(self) {
			continue
		}
		peers = append(peers, config)
	}
	return peers, nil
}

func (c Config) Destinations() []string {
	return append([]string{c.Target}, c.Fallbacks...)
}

func (c Config) Equal(other Config) bool {
	return c.Name == other.Name && c.Target == other.Target && c.Muxsy == other.Muxsy &&
		c.Attach == other.Attach && c.Listen == other.Listen && slices.Equal(c.Fallbacks, other.Fallbacks)
}

// Reaches reports whether the entry is self's own by its name or a destination.
func (c Config) Reaches(self Name) bool {
	if self == "" {
		return false
	}
	return c.Name == self || slices.ContainsFunc(c.Destinations(), func(target string) bool {
		_, targetHost, found := strings.Cut(target, "@")
		if !found {
			targetHost = target
		}
		return shortName(targetHost) == self
	})
}

// Own is self's entry in a hosts list, the one Peers drops.
func Own(configs []Config, self Name) (Config, bool) {
	for _, config := range configs {
		if config.Reaches(self) {
			return config, true
		}
	}
	return Config{}, false
}

// SelfName is this machine's host name, lowercased and without its domain.
func SelfName() Name {
	hostname, err := os.Hostname()
	if err != nil {
		return ""
	}
	return shortName(hostname)
}

func shortName(hostname string) Name {
	name, _, _ := strings.Cut(strings.ToLower(hostname), ".")
	return Name(name)
}

// Ref identifies a Session across Hosts; session IDs are unique only
// within one server.
type Ref struct {
	Host Name   `json:"host"`
	ID   string `json:"id"`
}

func (r Ref) String() string { return string(r.Host) + "/" + r.ID }

func (r Ref) Remote() bool { return r.Host != Local }

// Setting is init.lua's hosts list: each name's ssh destination, or a table
// with ssh, the muxsy command to run there, attach, and listen, the address
// that host's own daemon listens on. One list serves every machine; a daemon
// skips its own entry as a peer and takes its listen.
var Setting = hook.NewSetting("hosts", hostConfigs)

// hostEntry is one entry of the hosts list.
type hostEntry struct {
	SSH    sshDestinations `lua:"ssh"`
	Muxsy  string          `lua:"muxsy,optional"`
	Attach string          `lua:"attach,optional,enum=ssh|mosh"`
	Listen string          `lua:"listen,optional"`
}

type sshDestinations []string

func (d *sshDestinations) FromString(target string) { *d = []string{target} }

func (d sshDestinations) Validate() error {
	if len(d) == 0 {
		return fmt.Errorf("at least one SSH destination is required")
	}
	seen := make(map[string]bool, len(d))
	for _, target := range d {
		if target == "" || strings.HasPrefix(target, "-") || strings.ContainsAny(target, " \t\r\n\x00") {
			return fmt.Errorf("invalid SSH destination %q", target)
		}
		if seen[target] {
			return fmt.Errorf("duplicate SSH destination %q", target)
		}
		seen[target] = true
	}
	return nil
}

// FromString reads an entry written as just its ssh destination.
func (e *hostEntry) FromString(target string) { e.SSH.FromString(target) }

func hostConfigs(entries map[string]hostEntry) ([]Config, error) {
	configs := make([]Config, 0, len(entries))
	for name, entry := range entries {
		// An IP, not a name: what the daemon binds must not hang on resolution.
		if _, err := netip.ParseAddrPort(entry.Listen); entry.Listen != "" && err != nil {
			return nil, fmt.Errorf("hosts.%s.listen: %w", name, err)
		}
		configs = append(configs, Config{
			Name: Name(name), Target: entry.SSH[0], Fallbacks: append([]string(nil), entry.SSH[1:]...),
			Muxsy: entry.Muxsy, Attach: entry.Attach, Listen: entry.Listen,
		})
	}
	slices.SortFunc(configs, func(a, b Config) int { return strings.Compare(string(a.Name), string(b.Name)) })
	if _, err := Peers(configs, ""); err != nil {
		return nil, err
	}
	return configs, nil
}
