package picker

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
	"github.com/napisani/muxsy/internal/config"
	"github.com/napisani/muxsy/internal/daemon"
	"github.com/napisani/muxsy/internal/daemon/daemontest"
	"github.com/napisani/muxsy/internal/hook"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/mux/muxtest"
	"github.com/napisani/muxsy/internal/ui/picker/core"
)

// serve runs a daemon over backend until the test ends.
func serve(t *testing.T, backend *muxtest.Backend) apiclient.Paths {
	t.Helper()
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, daemontest.Deps(t, backend, nil))
	return paths
}

func dial(t *testing.T, paths apiclient.Paths) *apiclient.Client {
	t.Helper()
	client, err := apiclient.Dial(context.Background(), paths.Socket())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	return client
}

func TestThePickerSwitchesTheClientShowingItsPaneAndKeepsItsSettings(t *testing.T) {
	backend := muxtest.New(muxtest.Session("$1", "alpha"), muxtest.Session("$2", "beta"))
	backend.Client = "/dev/ttys004"
	client := dial(t, serve(t, backend))
	picked := daemonAPI{client: client, caller: api.Caller{Pane: "%1"}}
	ctx := context.Background()
	if err := picked.SwitchTo(ctx, api.Session{Host: api.LocalHost, ID: "$2", Name: "beta"}, ""); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(backend.Operations, []string{"switch $2 /dev/ttys004"}) {
		t.Fatalf("operations=%q", backend.Operations)
	}
	if err := picked.Remember(ctx, core.SettingSort, "branch"); err != nil {
		t.Fatalf("remember err=%v", err)
	}
	if settings, err := client.UIGet(ctx, UI); err != nil || settings[core.SettingSort] != "branch" {
		t.Fatalf("settings=%v err=%v", settings, err)
	}
}

func TestRemovalsThroughTheDaemonReportInOneBatch(t *testing.T) {
	backend := muxtest.New(muxtest.Session("$1", "alpha"), muxtest.Session("$2", "beta"))
	backend.Client = "/dev/ttys004"
	client := dial(t, serve(t, backend))
	picked := daemonAPI{client: client, caller: api.Caller{Pane: "%1"}}
	list, err := picked.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	c := core.New(core.Deps{Daemon: &picked}, list, nil)
	removeBeta := c.Remove(api.Session{Host: api.LocalHost, ID: "$2", Name: "beta"})
	removeGone := c.Remove(api.Session{Host: api.LocalHost, ID: "$1", Name: "renamed"})
	if outcome := removal(t, removeBeta()).Outcome; outcome.Pending != 1 || len(outcome.Failures) != 0 || !outcome.Refreshed {
		t.Fatalf("first outcome=%+v", outcome)
	}
	outcome := removal(t, removeGone()).Outcome
	if outcome.Pending != 0 || len(outcome.Failures) != 1 || !strings.Contains(outcome.Failures[0], "renamed: ") {
		t.Fatalf("batch outcome=%+v", outcome)
	}
	if visible := outcome.Current.Visible(); len(visible) != 1 || visible[0].Name != "alpha" {
		t.Fatalf("rows after removal=%v", visible)
	}
}

func TestTheFeedSaysWhenItLosesTheDaemonAndResumesWithANewOne(t *testing.T) {
	paths := daemontest.ShortPaths(t)
	serveSessions := func(sort, themeName string, sessions ...mux.Session) context.CancelFunc {
		path := filepath.Join(t.TempDir(), "init.lua")
		if err := os.WriteFile(path, []byte(`ui_config = { picker = { sort = "`+sort+`", preview = "yes", theme = "`+themeName+`" } }`), 0o600); err != nil {
			t.Fatal(err)
		}
		engine, err := config.Load(path, config.Deps{Settings: []hook.Decoder{daemon.UIConfigSetting}})
		if err != nil {
			t.Fatal(err)
		}
		deps := daemontest.Deps(t, muxtest.New(sessions...), nil)
		deps.UIConfig = engine
		ctx, cancel := context.WithCancel(context.Background())
		done := make(chan error, 1)
		go func() {
			done <- daemon.Run(ctx, paths, daemontest.Build(deps))
		}()
		for deadline := time.Now().Add(3 * time.Second); time.Now().Before(deadline); time.Sleep(5 * time.Millisecond) {
			if _, err := apiclient.FetchHello(context.Background(), paths.Socket()); err == nil {
				break
			}
		}
		return func() { cancel(); <-done }
	}
	stop := serveSessions("branch", "catppuccin-mocha", muxtest.Session("$1", "alpha"))
	connect := func(ctx context.Context) (*apiclient.Client, error) {
		return apiclient.Connect(ctx, paths, func() (<-chan error, error) { return nil, errors.New("no daemon for now") })
	}
	ctx := context.Background()
	client := dial(t, paths)
	if err := client.UISet(ctx, UI, core.SettingSort, "recency"); err != nil {
		t.Fatal(err)
	}
	if err := client.UISet(ctx, UI, core.SettingPreview, "off"); err != nil {
		t.Fatal(err)
	}
	feed := &feed{connect: connect}
	settings, err := feed.subscribe(ctx)
	if err != nil || settings[core.SettingSort] != "branch" || settings[core.SettingPreview] != "off" || settings[themePreference] != "catppuccin-mocha" {
		t.Fatalf("initial preferences=%v err=%v", settings, err)
	}
	stop()

	paused, ok := feed.next().(core.SnapshotChanged)
	if !ok || !strings.Contains(paused.Problem, "live updates paused") || len(paused.Current.Visible()) != 1 {
		t.Fatalf("paused=%+v", paused)
	}
	defer serveSessions("pr-number", "kanagawa-dragon", muxtest.Session("$1", "alpha"), muxtest.Session("$2", "beta"))()
	resumed, ok := feed.next().(core.SnapshotChanged)
	if !ok || resumed.Problem != "" || len(resumed.Current.Visible()) != 2 || resumed.Preferences[themePreference] != "kanagawa-dragon" {
		t.Fatalf("resumed=%+v", resumed)
	}
	c := core.New(core.Deps{}, paused.Current, settings)
	c.Apply(resumed)
	if got := c.SortOrder(); got != "pr-number" {
		t.Fatalf("the picker kept its old sort after reconnecting: %s", got)
	}
	// Notices sent while it was away are lost, so the automations are listed again.
	if relist, ok := feed.next().(core.AutomationsChanged); !ok {
		t.Fatalf("after resuming: %+v", relist)
	}
}

func TestTheFeedShowsChangesWhenTheFirstReconnectSucceeds(t *testing.T) {
	for _, test := range []struct {
		name    string
		restart bool
	}{
		{name: "replayed events"},
		{name: "new snapshot", restart: true},
	} {
		t.Run(test.name, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			backend := muxtest.New(muxtest.Session("$1", "alpha"))
			paths := serve(t, backend)
			first := dial(t, paths)
			feed := &feed{connect: func(context.Context) (*apiclient.Client, error) { return first, nil }}
			if _, err := feed.subscribe(ctx); err != nil {
				t.Fatal(err)
			}
			if err := first.Close(); err != nil {
				t.Fatal(err)
			}
			if test.restart {
				paths = serve(t, muxtest.New(muxtest.Session("$1", "beta")))
			} else {
				witness := dial(t, paths)
				_, changes, err := witness.Subscribe(ctx, api.SubscribeParams{})
				if err != nil {
					t.Fatal(err)
				}
				backend.SetSessions(muxtest.Session("$1", "beta"))
				if err := apiclient.Notify(ctx, paths.Socket()); err != nil {
					t.Fatal(err)
				}
				if event, err := changes.Next(ctx); err != nil || event.Session == nil || event.Session.Name != "beta" {
					t.Fatalf("daemon did not publish beta: %+v, %v", event, err)
				}
			}
			feed.connect = func(context.Context) (*apiclient.Client, error) { return dial(t, paths), nil }
			resumed, ok := feed.next().(core.SnapshotChanged)
			if !ok {
				t.Fatal("successful reconnect did not update the picker's list")
			}
			if rows := resumed.Current.Visible(); len(rows) != 1 || rows[0].Name != "beta" || resumed.Problem != "" {
				t.Fatalf("resumed=%+v, want beta and no problem", resumed)
			}
		})
	}
}

func TestAHostWhoseLinkComesBackIsNamed(t *testing.T) {
	down := api.SessionList{HostStates: []api.HostState{{Name: "box", Freshness: api.Stale}, {Name: "mini", Freshness: api.Live}}}
	up := api.SessionList{HostStates: []api.HostState{{Name: "box", Freshness: api.Live}, {Name: "mini", Freshness: api.Live}}}
	if host, back := cameBack(down, up); !back || host != "box" {
		t.Fatalf("host=%q back=%v", host, back)
	}
	if host, back := cameBack(up, up); back {
		t.Fatalf("a host live throughout came back: %q", host)
	}
	if host, back := cameBack(api.SessionList{}, up); !back || host != "box" {
		t.Fatalf("a host first linked: host=%q back=%v", host, back)
	}
}

// removal is the outcome a removal's task reports.
func removal(t *testing.T, event core.Event) core.RemovalFinished {
	t.Helper()
	finished, ok := event.(core.RemovalFinished)
	if !ok {
		t.Fatalf("the removal reported %T", event)
	}
	return finished
}

// The daemon's notice that its automations changed comes out of the feed for
// the screen to list them again.
func TestTheFeedPassesOnAnAutomationNotice(t *testing.T) {
	paths := serve(t, muxtest.New(muxtest.Session("$1", "alpha")))
	feed := &feed{connect: func(ctx context.Context) (*apiclient.Client, error) { return apiclient.Dial(ctx, paths.Socket()) }}
	if _, err := feed.subscribe(context.Background()); err != nil {
		t.Fatal(err)
	}
	spec := api.AutomationSpec{Name: "nudge", Schedule: &api.ScheduleSpec{Every: "2h"}, Run: `muxsy.skip("quiet")`}
	if _, err := dial(t, paths).AutomationAdd(context.Background(), api.AutomationAddParams{Automation: spec}); err != nil {
		t.Fatal(err)
	}
	for range 10 {
		if changed, ok := feed.next().(core.AutomationsChanged); ok {
			if changed.Host != "testhost" {
				t.Fatalf("changed=%+v", changed)
			}
			return
		}
	}
	t.Fatal("no notice from the feed")
}
