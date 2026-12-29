package daemon_test

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
	"github.com/napisani/muxsy/e2e/sandbox"
)

// named is the session called name in list, or the zero Session.
func named(list api.SessionList, name string) api.Session {
	for _, session := range list.All {
		if session.Name == name {
			return session
		}
	}
	return api.Session{}
}

func names(list api.SessionList) []string {
	var all []string
	for _, session := range list.All {
		all = append(all, session.Name)
	}
	slices.Sort(all)
	return all
}

func TestTheDaemonDescribesItself(t *testing.T) {
	t.Parallel()
	s := sandbox.New(t)
	s.Client()
	hello, err := apiclient.FetchHello(context.Background(), s.Paths().Socket())
	if err != nil {
		t.Fatal(err)
	}
	if hello.Protocol != api.Current || !slices.Equal(hello.Caps, api.Methods) || hello.PID == 0 {
		t.Fatalf("hello=%+v", hello)
	}
}

func TestTheListFollowsTmux(t *testing.T) {
	t.Parallel()
	s := sandbox.New(t)
	s.NewSession("alpha")
	s.NewSession("beta")
	client := s.Client()
	ctx := context.Background()
	list, err := client.ListSessions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if got := names(list); !slices.Equal(got, []string{"alpha", "beta"}) {
		t.Fatalf("sessions=%v", got)
	}
	if alpha := named(list, "alpha"); alpha.ShortID == "" || alpha.Host != api.LocalHost || len(alpha.Windows) != 1 {
		t.Fatalf("alpha=%+v", alpha)
	}
	_, subscription, err := client.Subscribe(ctx, api.SubscribeParams{})
	if err != nil {
		t.Fatal(err)
	}
	// tmux's own hooks tell the daemon, faster than its five-second poll.
	s.NewSession("gamma")
	s.Tmux("kill-session", "-t", "beta")
	added, removed := expectEvents(t, subscription, 3*time.Second)
	if !slices.Contains(added, "gamma") || len(removed) != 1 {
		t.Fatalf("added=%v removed=%v", added, removed)
	}
}

// expectEvents gathers the names of sessions added, and the short ids of
// those removed, until both have arrived or timeout passes.
func expectEvents(t *testing.T, subscription *apiclient.Subscription, timeout time.Duration) (added, removed []string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	for len(added) == 0 || len(removed) == 0 {
		event, err := subscription.Next(ctx)
		if err != nil {
			t.Fatalf("after added=%v removed=%v: %v", added, removed, err)
		}
		switch event.Type {
		case api.EventSessionAdded:
			added = append(added, event.Session.Name)
		case api.EventSessionRemoved:
			removed = append(removed, event.Session.ShortID)
		}
	}
	return added, removed
}

func TestSessionSettingsAndIDsOutliveTheDaemon(t *testing.T) {
	t.Parallel()
	s := sandbox.New(t)
	s.NewSession("alpha")
	client := s.Client()
	ctx := context.Background()
	before, err := client.ListSessions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for setting, value := range map[string]string{api.SettingCategory: "Review", api.SettingAlert: "tests failed"} {
		if err := client.SetSession(ctx, api.SessionSetParams{Session: "alpha", Setting: setting, Value: value}); err != nil {
			t.Fatal(err)
		}
	}
	if err := client.SetSession(ctx, api.SessionSetParams{Session: "alpha", Setting: "colour", Value: "red"}); err == nil {
		t.Fatal("an unknown setting was accepted")
	}
	s.StopDaemon()
	after, err := s.Client().ListSessions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	alpha := named(after, "alpha")
	if alpha.ShortID != named(before, "alpha").ShortID || alpha.Category != "Review" || alpha.Alert != "tests failed" {
		t.Fatalf("after a restart alpha=%+v", alpha)
	}
}

func TestInitLuaDecidesWhatIsListedAndWhatMayBeRemoved(t *testing.T) {
	t.Parallel()
	s := sandbox.New(t)
	s.WriteConfig(`
categories = { "Doing", "Waiting" }
on("session.listing", function(ev) return ev.session.name:sub(1, 7) ~= "_popup_" end)
on("session.removing", function(ev)
  if ev.session.name == "keep" then return false, "kept by init.lua" end
end, { mode = "blocking" })
`)
	for _, name := range []string{"main", "_popup_x", "keep", "scratch"} {
		s.NewSession(name)
	}
	client := s.Client()
	ctx := context.Background()
	list, err := client.ListSessions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(list.Categories, []string{"Doing", "Waiting"}) || len(list.Warnings) != 0 {
		t.Fatalf("categories=%v warnings=%v", list.Categories, list.Warnings)
	}
	if !named(list, "_popup_x").Hidden || len(list.Visible()) != 3 {
		t.Fatalf("visible=%v", list.Visible())
	}
	keep := named(list, "keep")
	refused, err := client.RemoveSession(ctx, api.SessionRemoveParams{Session: keep.Ref(), Name: keep.Name})
	if err != nil || !strings.Contains(refused.Failure, "kept by init.lua") {
		t.Fatalf("refused=%+v err=%v", refused, err)
	}
	scratch := named(list, "scratch")
	removed, err := client.RemoveSession(ctx, api.SessionRemoveParams{Session: scratch.Ref(), Name: scratch.Name})
	if err != nil || removed.Failure != "" || !removed.Refreshed || named(removed.Current, "scratch").Name != "" {
		t.Fatalf("removed=%+v err=%v", removed, err)
	}
	if err := s.Command("tmux", "has-session", "-t", "=scratch").Run(); err == nil {
		t.Fatal("scratch is still in tmux")
	}
	if err := s.Command("tmux", "has-session", "-t", "=keep").Run(); err != nil {
		t.Fatal("keep was removed")
	}
}

func TestInvalidInitLuaPreventsStartup(t *testing.T) {
	t.Parallel()
	s := sandbox.New(t)
	s.WriteConfig("categories = {")
	if result := s.Muxsy("daemon", "ensure"); result.Code == 0 {
		t.Fatal("daemon started with invalid init.lua")
	}
	if log := s.DaemonLog(); !strings.Contains(log, "cannot start with invalid configuration: init.lua") {
		t.Fatalf("daemon did not explain the startup failure:\n%s", log)
	}
}

func TestABrokenInitLuaReloadKeepsTheLastGoodConfig(t *testing.T) {
	t.Parallel()
	s := sandbox.New(t)
	s.NewSession("main")
	s.WriteConfig(`categories = { "Before" }`)
	client := s.Client()
	ctx := context.Background()
	s.WriteConfig("categories = {")
	s.Eventually(15*time.Second, func() (bool, string) {
		list, err := client.ListSessions(ctx)
		return err == nil && slices.Equal(list.Categories, []string{"Before"}) &&
				len(list.Warnings) == 1 && strings.Contains(list.Warnings[0], "init.lua"),
			fmt.Sprintf("categories=%v warnings=%v err=%v", list.Categories, list.Warnings, err)
	})
	s.WriteConfig(`categories = { "One", "Two" }`)
	s.Eventually(15*time.Second, func() (bool, string) {
		list, err := client.ListSessions(ctx)
		return err == nil && len(list.Warnings) == 0 && slices.Equal(list.Categories, []string{"One", "Two"}),
			fmt.Sprintf("categories=%v warnings=%v err=%v", list.Categories, list.Warnings, err)
	})
}

func TestEachClientKeepsItsOwnSettingsAcrossRestarts(t *testing.T) {
	t.Parallel()
	s := sandbox.New(t)
	client := s.Client()
	ctx := context.Background()
	if err := client.UISet(ctx, "picker", "sort", "branch"); err != nil {
		t.Fatal(err)
	}
	if err := client.UISet(ctx, "web", "sort", "name"); err != nil {
		t.Fatal(err)
	}
	var rpcErr *api.Error
	if err := client.UISet(ctx, "picker", "sort", strings.Repeat("x", 64<<10+1)); !errors.As(err, &rpcErr) || rpcErr.Code != api.CodeInvalidParams {
		t.Fatalf("an oversized setting: %v", err)
	}
	s.StopDaemon()
	settings, err := s.Client().UIGet(ctx, "picker")
	if err != nil || len(settings) != 1 || settings["sort"] != "branch" {
		t.Fatalf("picker=%v err=%v", settings, err)
	}
}

func TestTheListCarriesEachWindowsLayoutAndEachPanesDirectoryAndProgram(t *testing.T) {
	t.Parallel()
	s := sandbox.New(t)
	dir, err := filepath.EvalSymlinks(s.Home)
	if err != nil {
		t.Fatal(err)
	}
	s.Tmux("new-session", "-d", "-s", "work", "-x", "120", "-y", "40", "-c", dir)
	s.Tmux("split-window", "-h", "-t", "work", "-l", "30%", "-c", dir)
	list, err := s.Client().ListSessions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	work := named(list, "work")
	if len(work.Windows) != 1 || len(work.Windows[0].Panes) != 2 {
		t.Fatalf("work=%+v", work)
	}
	window := work.Windows[0]
	if window.Size == nil || window.Size.Width != 120 || window.Size.Height != 40 {
		t.Fatalf("size=%+v", window.Size)
	}
	if window.Layout == nil || !window.Layout.Horizontal || window.Layout.First == nil || window.Layout.Second == nil {
		t.Fatalf("layout=%+v", window.Layout)
	}
	if window.Layout.Percent < 25 || window.Layout.Percent > 35 {
		t.Fatalf("the split is %d%%, want about 30", window.Layout.Percent)
	}
	for _, pane := range window.Panes {
		if pane.Dir != dir || pane.Program == "" || pane.Rect == nil || pane.Rect.Height != 40 {
			t.Fatalf("pane=%+v", pane)
		}
	}
}
