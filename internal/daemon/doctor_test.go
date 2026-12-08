package daemon

import (
	"context"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/kinds"
	"github.com/napisani/muxsy/internal/mux/muxtest"
	"github.com/napisani/muxsy/internal/spawn"
)

func checkHosts(t *testing.T, here *Server) api.HostCheck {
	t.Helper()
	answer, err := call(here, api.MethodHostCheck, api.HostCheckParams{})
	check, ok := answer.(api.HostCheck)
	if err != nil || !ok {
		t.Fatalf("check=%+v err=%v", answer, err)
	}
	return check
}

func withStatus(checks []api.Check, area api.Area, status api.Health) []api.Check {
	var found []api.Check
	for _, check := range checks {
		if check.Area == area && check.Status == status {
			found = append(found, check)
		}
	}
	return found
}

func TestEveryHostReportsWhatItFindsAndAnUnreachableOneSaysWhy(t *testing.T) {
	here, peer, _, sent := linked(api.Current)
	here.deps.Version, peer.deps.Version = "b1", "b2"
	peer.deps.OnDemand = true
	peer.deps.Problem = func() string { return "init.lua: syntax error" }
	hosts := checkHosts(t, here).Hosts
	names := []string{}
	for _, report := range hosts {
		names = append(names, report.Host)
	}
	if !slices.Equal(names, []string{"mbp", "down", "supermicro"}) {
		t.Fatalf("hosts=%v", names)
	}
	if hosts[0].Version != "b1" || hosts[0].Protocol != api.Current.String() || len(withStatus(hosts[0].Checks, api.AreaDaemon, api.HealthOK)) != 1 {
		t.Fatalf("this host: %+v", hosts[0])
	}
	if down := withStatus(hosts[1].Checks, api.AreaHost, api.HealthFail); hosts[1].Version != "" || len(hosts[1].Checks) != 1 || len(down) != 1 || down[0].Fix == "" {
		t.Fatalf("the unreachable host: %+v", hosts[1])
	}
	theirs := hosts[2]
	if theirs.Version != "b2" || len(withStatus(theirs.Checks, api.AreaDaemon, api.HealthWarn)) != 1 || len(withStatus(theirs.Checks, api.AreaConfig, api.HealthFail)) != 1 {
		t.Fatalf("the peer's own findings: %+v", theirs)
	}
	if !slices.Equal(*sent, []string{api.MethodHostCheck + ` {"local":true}`}) {
		t.Fatalf("sent=%v", *sent)
	}
}

func TestAPeerTooOldToCheckIsToldToUpgrade(t *testing.T) {
	here, _, _, sent := linked(api.Protocol{Major: 3, Minor: 5})
	report := checkHosts(t, here).Hosts[2]
	old := withStatus(report.Checks, api.AreaHost, api.HealthFail)
	if report.Host != "supermicro" || report.Protocol != "3.5" || len(old) != 1 || !strings.Contains(old[0].Fix, "supermicro") || len(*sent) != 0 {
		t.Fatalf("report=%+v sent=%v", report, *sent)
	}
}

// failingPeer answers every call with an error, as a peer whose tunnel
// dropped after it was linked.
type failingPeer struct{}

func (failingPeer) Call(context.Context, string, any, any) error {
	return errors.New("tunnel closed")
}

func TestAPeerWhoseCheckFailsSaysToCheckThere(t *testing.T) {
	here := &Server{deps: Deps{Self: "mbp"}, peers: fakePeers{"supermicro": {Protocol: api.Current, Caps: api.Methods, Client: failingPeer{}}}}
	failed := withStatus(checkHosts(t, here).Hosts[1].Checks, api.AreaHost, api.HealthFail)
	if len(failed) != 1 || !strings.Contains(failed[0].Summary, "tunnel closed") || !strings.Contains(failed[0].Fix, "muxsy doctor` on supermicro") {
		t.Fatalf("failed=%+v", failed)
	}
}

func TestHostsThatAreNotLinkedFailTheCheck(t *testing.T) {
	here := &Server{deps: Deps{Self: "mbp", RelayProblem: func() string { return "no private directory for ssh sockets" }}}
	failed := withStatus(checkHosts(t, here).Hosts[0].Checks, api.AreaDaemon, api.HealthFail)
	if len(failed) != 1 || !strings.Contains(failed[0].Summary, "ssh sockets") {
		t.Fatalf("failed=%+v", failed)
	}
}

func TestOnlyInstalledAgentsHaveTheirSetupChecked(t *testing.T) {
	here, _, _, _ := linked(api.Current)
	here.peers = nil
	here.deps.AgentSetup = agents.SetupEnv{Home: t.TempDir(), Getenv: func(string) string { return "" }}
	here.deps.Spawner = &spawn.Spawner{
		Programs: kinds.All(), Agents: agents.NewTracker(kinds.All(), nil, 0, time.Now), Settings: settingValues{},
		Find: func(name string) (string, error) {
			if name == "pi" {
				return "/bin/pi", nil
			}
			return "", os.ErrNotExist
		},
	}
	failed := withStatus(checkHosts(t, here).Hosts[0].Checks, api.AreaAgent, api.HealthFail)
	if len(failed) != 1 || failed[0].Subject != "pi" || !strings.Contains(failed[0].Fix, "muxsy agent adapter pi") {
		t.Fatalf("failed=%+v", failed)
	}
}

// A host warns of each linked host whose sessions cannot open from it: one of
// the other multiplexer, and one its clients do not reach.
func TestAHostWarnsOfLinkedHostsWhoseSessionsCannotOpenFromIt(t *testing.T) {
	backend := muxtest.New()
	backend.Multiplexer, backend.PeerHostNames = "rex", []string{"Studio"}
	backend.Supports.PeerSessions = true
	here := &Server{deps: Deps{Self: "mbp", Backend: backend, Multiplexer: func() string { return "rex" }}, peers: fakePeers{
		"studio":     {Protocol: api.Current, Multiplexer: "rex"},
		"laptop":     {Protocol: api.Current, Multiplexer: "rex"},
		"supermicro": {Protocol: api.Current, Multiplexer: "tmux"},
	}}
	checks := checkHosts(t, here).Hosts[0].Checks
	if ok := withStatus(checks, api.AreaMultiplexer, api.HealthOK); len(ok) != 1 || ok[0].Subject != "rex" {
		t.Fatalf("ok=%+v", ok)
	}
	var warned []string
	for _, check := range withStatus(checks, api.AreaMultiplexer, api.HealthWarn) {
		warned = append(warned, check.Subject)
	}
	slices.Sort(warned)
	if !slices.Equal(warned, []string{"laptop", "supermicro"}) {
		t.Fatalf("warned=%q in %+v", warned, checks)
	}
}

// A daemon warns that the multiplexer init.lua names now is not the one it
// watches until it restarts.
func TestAHostWarnsThatAChangedMultiplexerWaitsForARestart(t *testing.T) {
	backend := muxtest.New()
	backend.Multiplexer = "tmux"
	here := &Server{deps: Deps{Self: "mbp", Backend: backend, Multiplexer: func() string { return "rex" }}}
	warned := withStatus(checkHosts(t, here).Hosts[0].Checks, api.AreaMultiplexer, api.HealthWarn)
	if len(warned) != 1 || warned[0].Subject != "rex" || warned[0].Fix == "" {
		t.Fatalf("warned=%+v", warned)
	}
}
