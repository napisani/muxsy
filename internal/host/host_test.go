package host

import (
	"context"
	"errors"
	"os/exec"
	"reflect"
	"slices"
	"testing"

	"github.com/napisani/muxsy/internal/vcs"

	"github.com/napisani/muxsy/internal/command"
	"github.com/napisani/muxsy/internal/hook"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/mux/muxtest"
	"github.com/napisani/muxsy/internal/vcs/git"
)

func TestPeersDropsSelfAndRejectsInvalidEntries(t *testing.T) {
	configs, err := Peers([]Config{{Name: "supermicro", Target: "nick@10.0.0.2"}, {Name: "maclab", Target: "maclab.local"}, {Name: "nicks-mbp", Target: "nick@mbp"}}, "nicks-mbp")
	want := []Config{{Name: "supermicro", Target: "nick@10.0.0.2"}, {Name: "maclab", Target: "maclab.local"}}
	if err != nil || !reflect.DeepEqual(configs, want) {
		t.Fatalf("configs=%#v err=%v", configs, err)
	}
	configs, err = Peers([]Config{{Name: "work-mbp", Target: "nick@Work-MacBook.local"}, {Name: "maclab", Target: "maclab.local"}}, "work-macbook")
	if want := []Config{{Name: "maclab", Target: "maclab.local"}}; err != nil || !reflect.DeepEqual(configs, want) {
		t.Fatalf("self by target: configs=%#v err=%v", configs, err)
	}
	for _, configs := range [][]Config{
		{{Name: "a", Target: "x"}, {Name: "a", Target: "y"}}, {{Name: "local", Target: "x"}}, {{Name: "Upper", Target: "x"}},
		{{Name: "a"}}, {{Name: "a", Target: "-oProxyCommand=x"}}, {{Name: "a/b", Target: "x"}}, {{Name: "a", Target: "x", Muxsy: "-x"}},
	} {
		if _, err := Peers(configs, "self"); err == nil {
			t.Errorf("Peers(%+v) accepted", configs)
		}
	}
}

func TestRefNamesItsHost(t *testing.T) {
	ref := Ref{Host: "supermicro", ID: "$3"}
	if ref.String() != "supermicro/$3" || !ref.Remote() || (Ref{Host: Local, ID: "$3"}).Remote() {
		t.Fatalf("ref=%v", ref)
	}
}

// newHost is a Host whose multiplexer is backend and whose other commands
// go to runner.
func newHost(name Name, runner command.Runner, backend *muxtest.Backend) *CommandHost {
	return NewCommandHost(name, runner, func(command.Runner) mux.Backend { return backend }, git.New(runner))
}

// noCommands fails every command, so a test notices one it did not expect.
type noCommands struct{}

func (noCommands) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	return nil, &command.ExitError{Command: command.Line(name, args...), Code: 1, Err: errors.New("exit status 1")}
}

func TestPanePathsAreTheMultiplexers(t *testing.T) {
	backend := muxtest.New(muxtest.Session("$2", "review"))
	backend.Paths = map[mux.SessionID][]string{"$2": {"/repo/review", "/repo/review/sub"}}
	h := newHost("m", noCommands{}, backend)
	if paths, err := h.PanePaths("$2"); err != nil || !reflect.DeepEqual(paths, []string{"/repo/review", "/repo/review/sub"}) {
		t.Fatalf("paths=%#v err=%v", paths, err)
	}
}

func TestPanePathsReportAMultiplexerWithoutThem(t *testing.T) {
	backend := muxtest.New()
	backend.Supports = mux.Caps{}
	h := newHost("m", noCommands{}, backend)
	var unsupported mux.ErrUnsupported
	if _, err := h.PanePaths("$2"); !errors.As(err, &unsupported) {
		t.Fatalf("paths err=%v", err)
	}
}

func TestRunExecutesOnTheHostsRunner(t *testing.T) {
	runner := &echoRunner{}
	output, err := newHost("m", runner, muxtest.New()).Run(context.Background(), "echo", "hi")
	if err != nil || string(output) != "echo hi" {
		t.Fatalf("output=%q err=%v", output, err)
	}
}

type echoRunner struct{}

func (*echoRunner) Run(_ context.Context, name string, args ...string) ([]byte, error) {
	return []byte(command.Line(name, args...)), nil
}

func TestCheckoutStateReadsOrdinaryGitTracking(t *testing.T) {
	for _, test := range []struct {
		name, remote, ref string
		want              vcs.State
	}{
		{name: "untracked", want: vcs.State{RemoteURL: "https://github.com/owner/project.git", Line: "local-name"}},
		{
			name:   "tracked",
			remote: "fork",
			ref:    "refs/heads/reused",
			want:   vcs.State{RemoteURL: "https://github.com/owner/project.git", Line: "local-name", UpstreamRemote: "git@github.com:contributor/project.git", UpstreamRef: "refs/heads/reused", UpstreamLine: "reused"},
		},
		{
			name:   "same repository",
			remote: ".",
			ref:    "refs/heads/main",
			want:   vcs.State{RemoteURL: "https://github.com/owner/project.git", Line: "local-name", UpstreamRef: "refs/heads/main", UpstreamLine: "main"},
		},
		{
			name:   "pull ref",
			remote: "origin",
			ref:    "refs/pull/42/head",
			want:   vcs.State{RemoteURL: "https://github.com/owner/project.git", Line: "local-name", UpstreamRemote: "https://github.com/owner/project.git", UpstreamRef: "refs/pull/42/head"},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			git := func(args ...string) {
				t.Helper()
				if output, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
					t.Fatalf("git %v: %v %s", args, err, output)
				}
			}
			git("init", "-b", "local-name")
			git("remote", "add", "origin", "https://github.com/owner/project.git")
			git("remote", "add", "fork", "git@github.com:contributor/project.git")
			if test.ref != "" {
				git("config", "branch.local-name.remote", test.remote)
				git("config", "branch.local-name.merge", test.ref)
			}
			facts, ok, err := newHost(Local, command.Local{}, paneAt(dir)).CheckoutState("$1")
			if err != nil || !ok || facts != test.want {
				t.Fatalf("facts=%#v ok=%v err=%v", facts, ok, err)
			}
		})
	}
	if _, ok, err := newHost(Local, command.Local{}, paneAt(t.TempDir())).CheckoutState("$1"); ok || err != nil {
		t.Fatalf("non-git directory ok=%v err=%v", ok, err)
	}
}

// paneAt is a multiplexer whose session $1 has one pane in dir.
func paneAt(dir string) *muxtest.Backend {
	backend := muxtest.New(muxtest.Session("$1", "one"))
	backend.Paths = map[mux.SessionID][]string{"$1": {dir}}
	return backend
}

func TestUnreachableHostIsReportedInsteadOfLookingLikeNoCheckout(t *testing.T) {
	backend := muxtest.New()
	backend.Errs = map[string]error{"paths": command.ErrUnreachable}
	if _, ok, err := newHost("m", noCommands{}, backend).CheckoutState("$2"); ok || !errors.Is(err, command.ErrUnreachable) {
		t.Fatalf("CheckoutState ok=%v err=%v", ok, err)
	}
}

func TestTheHostsSettingReadsDestinationsAndTables(t *testing.T) {
	configs, err := Setting.Decode(map[string]hook.Value{
		"supermicro": "nick@supermicro",
		"omarchylab": map[string]hook.Value{"ssh": "nick@omarchylab.local", "muxsy": "/bin/muxsy", "attach": "mosh", "listen": "0.0.0.0:7323"},
	})
	want := []Config{{Name: "omarchylab", Target: "nick@omarchylab.local", Muxsy: "/bin/muxsy", Attach: AttachMosh, Listen: "0.0.0.0:7323"}, {Name: "supermicro", Target: "nick@supermicro"}}
	if err != nil || !reflect.DeepEqual(configs, want) {
		t.Fatalf("configs=%+v err=%v", configs, err)
	}
	if configs, err := Setting.Decode([]hook.Value{}); err != nil || len(configs) != 0 {
		t.Fatalf("an empty table: %+v %v", configs, err)
	}
	for _, bad := range []hook.Value{
		"nick@supermicro", []hook.Value{"a"}, map[string]hook.Value{"a": 3}, map[string]hook.Value{"a": map[string]hook.Value{"muxsy": "x"}},
		map[string]hook.Value{"a": map[string]hook.Value{"ssh": "x", "attach": "telnet"}}, map[string]hook.Value{"Bad": "x"},
		// A listener's address is an IP: a name would make the bind wait on resolution.
		map[string]hook.Value{"a": map[string]hook.Value{"ssh": "x", "listen": "supermicro:7323"}},
	} {
		if _, err := Setting.Decode(bad); err == nil {
			t.Errorf("%#v was accepted", bad)
		}
	}
}

func TestSSHListsPreserveOrderAndCanNameSelfByAFallback(t *testing.T) {
	configs, err := Setting.Decode(map[string]hook.Value{
		"laptop": map[string]hook.Value{"ssh": []hook.Value{"nick@lan.local", "mac.tailnet.ts.net"}, "attach": "mosh"},
	})
	if err != nil || len(configs) != 1 {
		t.Fatalf("configs=%+v err=%v", configs, err)
	}
	if got := configs[0].Destinations(); !slices.Equal(got, []string{"nick@lan.local", "mac.tailnet.ts.net"}) {
		t.Fatalf("destinations=%v", got)
	}
	if own, ok := Own(configs, "mac"); !ok || own.Name != "laptop" {
		t.Fatalf("own=%+v found=%v", own, ok)
	}
	for _, invalid := range []hook.Value{
		[]hook.Value{}, []hook.Value{"good", ""}, []hook.Value{"good", "good"}, []hook.Value{"good", "-oProxyCommand=x"},
	} {
		if _, err := Setting.Decode(map[string]hook.Value{"laptop": map[string]hook.Value{"ssh": invalid}}); err == nil {
			t.Errorf("accepted ssh=%#v", invalid)
		}
	}
}

func TestTheHostsSettingRefusesAMisspelledKey(t *testing.T) {
	_, err := Setting.Decode(map[string]hook.Value{"omarchylab": map[string]hook.Value{"ssh": "nick@omarchylab.local", "atach": "mosh"}})
	if err == nil || err.Error() != `omarchylab: unknown key "atach"; known: attach, listen, muxsy, ssh` {
		t.Fatalf("err=%v", err)
	}
}

// The attach transports the code knows and those init.lua may name are
// written twice, in the constants and in the tag; they must agree.
func TestTheAttachEnumNamesEveryTransport(t *testing.T) {
	for _, field := range hook.FieldsOf[hostEntry]() {
		if field.Name == "attach" {
			if !slices.Equal(field.Enum, []string{AttachSSH, AttachMosh}) {
				t.Fatalf("enum=%v", field.Enum)
			}
			return
		}
	}
	t.Fatal("hostEntry has no attach field")
}

// A daemon finds its own entry, the one Peers drops, by its name or by its ssh
// target's host, so one list names each host's listener.
func TestOwnIsTheEntryPeersDrops(t *testing.T) {
	configs := []Config{
		{Name: "mbp", Target: "nick@nicks-macbook-pro.local", Listen: "0.0.0.0:7323"},
		{Name: "supermicro", Target: "nick@supermicro"},
	}
	for self, want := range map[Name]Name{"mbp": "mbp", "nicks-macbook-pro": "mbp", "supermicro": "supermicro"} {
		own, ok := Own(configs, self)
		if !ok || own.Name != want {
			t.Errorf("%s: own=%+v ok=%v", self, own, ok)
		}
		peers, _ := Peers(configs, self)
		if slices.ContainsFunc(peers, func(peer Config) bool { return peer.Name == want }) {
			t.Errorf("%s: its own entry %s is also a peer", self, want)
		}
	}
	if _, ok := Own(configs, "omarchylab"); ok {
		t.Error("a host with no entry has one")
	}
}
