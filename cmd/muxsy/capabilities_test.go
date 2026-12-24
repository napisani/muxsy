package main

import (
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/config"
	"github.com/napisani/muxsy/internal/host"
)

func TestSharedConfigSelectsCapabilitiesByHost(t *testing.T) {
	path := filepath.Join(t.TempDir(), "init.lua")
	source := `
hosts = {
  laptop = "dev@laptop",
  buildbox = { ssh = "dev@buildbox", listen = "127.0.0.1:7323" },
}

local settings = {
  laptop = {
    automations = false,
    federation = { dial = true, accept = false },
    mcp = { multiplexer_tools = "read-only", install_mcp = false },
  },
  buildbox = {
    restore_snapshots = true,
    federation = { dial = false, accept = true },
    mcp = { multiplexer_tools = "off" },
  },
}
capabilities = settings[muxsy_host] or {
  automations = false,
  restore_snapshots = false,
  federation = { dial = false, accept = false },
  agents = { track = false },
}
`
	if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		host                                host.Name
		automations, snapshots, dial, track bool
		listen                              string
		mcp                                 api.MCPMode
	}{
		{
			host:      "laptop",
			snapshots: true,
			dial:      true,
			track:     true,
			mcp:       api.MCPReadOnly,
		},
		{
			host:        "buildbox",
			automations: true,
			snapshots:   true,
			track:       true,
			listen:      "127.0.0.1:7323",
			mcp:         api.MCPOff,
		},
		{host: "unlisted", mcp: api.MCPControl},
	} {
		t.Run(string(tc.host), func(t *testing.T) {
			engine, err := config.Load(path, config.Deps{Host: tc.host, Settings: configSettings()})
			if err != nil {
				t.Fatal(err)
			}
			effective := configuredCapabilities(engine)
			if effective.Automations != tc.automations || effective.RestoreSnapshots != tc.snapshots ||
				effective.FederationDial != tc.dial || effective.FederationAccept != (tc.listen != "") || effective.Web ||
				effective.AgentTrack != tc.track || effective.AgentLaunch != tc.track || effective.MCP != tc.mcp {
				t.Fatalf("policy on %q: %+v", tc.host, effective)
			}
			if got := capabilityListener(engine, tc.host, effective); got != tc.listen {
				t.Fatalf("listen=%q, want %q", got, tc.listen)
			}
		})
	}
}

func TestCapabilitiesRejectUnknownKeysAndIncompatibleActions(t *testing.T) {
	for _, setting := range []string{
		`web = "on"`,
		`federation = { listener = true }`,
		`agents = { track = false, launch = true }`,
		`mcp = { multiplexer_tools = "write-only" }`,
		`mcp = { multiplexer_tools = "off", install_mcp = true }`,
	} {
		t.Run(setting, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "init.lua")
			if err := os.WriteFile(path, []byte("capabilities = { "+setting+" }"), 0o600); err != nil {
				t.Fatal(err)
			}
			if _, err := config.Load(path, config.Deps{Settings: configSettings()}); err == nil {
				t.Fatal("accepted an invalid capability policy")
			}
		})
	}
}

func TestReloadKeepsTheHostAndRejectsAnInvalidCapability(t *testing.T) {
	path := filepath.Join(t.TempDir(), "init.lua")
	write := func(source string) {
		t.Helper()
		if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(`capabilities = { automations = muxsy_host ~= "laptop" }`)
	live := config.NewLive(path, config.Deps{Host: "laptop", Settings: configSettings(), Logger: slog.New(slog.DiscardHandler)})
	if configuredCapabilities(live).Automations {
		t.Fatal("laptop must use its own policy")
	}
	write(`capabilities = { automations = {}, restore_snapshots = false }`)
	live.Reload()
	if !strings.Contains(live.Problem(), "capabilities.automations") || configuredCapabilities(live).Automations {
		t.Fatalf("invalid edit replaced the last good policy: %s", live.Problem())
	}
	write(`capabilities = { automations = muxsy_host == "laptop", restore_snapshots = false }`)
	live.Reload()
	effective := configuredCapabilities(live)
	if live.Problem() != "" || !effective.Automations || effective.RestoreSnapshots {
		t.Fatalf("valid edit didn't use the same host: %+v: %s", effective, live.Problem())
	}
}
