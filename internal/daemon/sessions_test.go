package daemon_test

import (
	"context"
	"errors"
	"maps"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
	"github.com/napisani/muxsy/internal/daemon"
	"github.com/napisani/muxsy/internal/daemon/daemontest"
	"github.com/napisani/muxsy/internal/host"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/mux/muxtest"
	"github.com/napisani/muxsy/internal/snapshot"
	"github.com/napisani/muxsy/internal/store/sqlite/sqlitetest"
)

func created(session mux.Session, at string) mux.Session {
	session.Created = at
	return session
}

func shortIDs(t *testing.T, client *apiclient.Client) map[string]string {
	t.Helper()
	list, err := client.ListSessions(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	ids := make(map[string]string)
	for _, session := range list.All {
		ids[session.Name] = session.ShortID
	}
	return ids
}

func TestShortIDsSurviveAndAReusedMuxIDGetsANewOne(t *testing.T) {
	backend := muxtest.New(created(muxtest.Session("$1", "alpha"), "100"), created(muxtest.Session("$2", "beta"), "200"))
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, daemontest.Deps(t, backend, nil))
	client := dial(t, paths)

	first := shortIDs(t, client)
	if first["alpha"] == "" || first["beta"] == "" || first["alpha"] == first["beta"] {
		t.Fatalf("ids=%v", first)
	}
	if again := shortIDs(t, client); again["alpha"] != first["alpha"] || again["beta"] != first["beta"] {
		t.Fatalf("ids changed: %v then %v", first, again)
	}
	backend.SetSessions(created(muxtest.Session("$1", "renamed"), "100"), created(muxtest.Session("$2", "alpha"), "200"))
	if ids := shortIDs(t, client); ids["renamed"] != first["alpha"] || ids["alpha"] != first["beta"] {
		t.Fatalf("IDs followed a name instead of its session: %v", ids)
	}
	// A restarted server numbers sessions again: $1 is now another session.
	backend.SetSessions(created(muxtest.Session("$1", "gamma"), "300"))
	after := shortIDs(t, client)
	if after["gamma"] == "" || after["gamma"] == first["alpha"] || after["gamma"] == first["beta"] || len(after) != 1 {
		t.Fatalf("after restart=%v, before=%v", after, first)
	}
}

func TestSetChangesWhatListsShowAndASwitchClearsTheAlert(t *testing.T) {
	backend := muxtest.New(muxtest.Session("$1", "alpha"), muxtest.Session("$2", "beta"))
	backend.Client = "/dev/ttys004"
	deps := daemontest.Deps(t, backend, nil)
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, deps)
	client := dial(t, paths)
	ctx := context.Background()
	ids := shortIDs(t, client)

	for _, set := range []api.SessionSetParams{
		{
			Session: ids["alpha"],
			Setting: "category",
			Value:   "PR",
		},
		{
			Session: "testhost/beta",
			Setting: "alert",
			Value:   "build failed",
		},
		{
			Session: "local/" + ids["beta"],
			Setting: "category",
			Value:   "Parked",
		},
	} {
		if err := client.SetSession(ctx, set); err != nil {
			t.Fatalf("%+v: %v", set, err)
		}
	}
	list, err := client.ListSessions(ctx)
	if err != nil {
		t.Fatal(err)
	}
	byName := make(map[string]api.Session)
	for _, session := range list.All {
		byName[session.Name] = session
	}
	if byName["alpha"].Category != "PR" || byName["beta"].Category != "Parked" || byName["beta"].Alert != "build failed" {
		t.Fatalf("sessions=%+v", byName)
	}

	if err := client.SwitchSession(ctx, api.SessionSwitchParams{Session: "$2", Caller: api.Caller{Pane: "%1"}}); err != nil {
		t.Fatal(err)
	}
	list, _ = client.ListSessions(ctx)
	for _, session := range list.All {
		if session.Alert != "" {
			t.Fatalf("alert left after switching: %+v", session)
		}
	}

	for _, bad := range []struct {
		params api.SessionSetParams
		code   int
	}{
		{api.SessionSetParams{Session: "nope", Setting: "alert", Value: "x"}, api.CodeNoSession},
		{api.SessionSetParams{Session: "supermicro/alpha", Setting: "alert", Value: "x"}, api.CodeNoSession},
		{api.SessionSetParams{Session: "alpha", Setting: "colour", Value: "x"}, api.CodeInvalidParams},
	} {
		var rpcErr *api.Error
		if err := client.SetSession(ctx, bad.params); !errors.As(err, &rpcErr) || rpcErr.Code != bad.code {
			t.Fatalf("%+v: err=%v", bad.params, err)
		}
	}
}

func TestALabelIsSetReplacedAndRemovedAndIsAFacet(t *testing.T) {
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, daemontest.Deps(t, muxtest.New(muxtest.Session("$1", "alpha")), nil))
	client := dial(t, paths)
	ctx := context.Background()
	set := func(label string) error {
		return client.SetSession(ctx, api.SessionSetParams{Session: "alpha", Setting: api.SettingLabel, Value: label})
	}
	for _, step := range []struct {
		label string
		want  map[string]string
	}{
		{"area=ui", map[string]string{"area": "ui"}},
		{"team=core=1", map[string]string{"area": "ui", "team": "core=1"}},
		{"area=api", map[string]string{"area": "api", "team": "core=1"}},
		{"team=", map[string]string{"area": "api"}},
	} {
		if err := set(step.label); err != nil {
			t.Fatalf("%s: %v", step.label, err)
		}
		list, err := client.ListSessions(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if got := list.All[0]; !maps.Equal(got.Labels, step.want) || !slices.Equal(got.Facets["area"], []string{step.want["area"]}) {
			t.Fatalf("after %s: labels=%v facets=%v", step.label, got.Labels, got.Facets)
		}
	}
	for _, bad := range []string{"area", "host=beta", "category=PR", "Area=ui", "area=" + strings.Repeat("x", 65)} {
		var rpcErr *api.Error
		if err := set(bad); !errors.As(err, &rpcErr) || rpcErr.Code != api.CodeInvalidParams {
			t.Errorf("%.20s: err=%v", bad, err)
		}
	}
}

func TestAnAddressMatchesAnIDBeforeANameAndRefusesAnAmbiguousName(t *testing.T) {
	sessions := daemon.NewSessions(nil, "tmux/default", func() []string { return nil })
	current := snapshot.Snapshot{All: []snapshot.Session{
		{Host: host.Local, ShortID: "s1", Name: "s2"},
		{Host: host.Local, ShortID: "s2", Name: "work"},
		{Host: host.Local, ShortID: "s3", Name: "dup", Instance: "tmux/default"},
		{Host: host.Local, ShortID: "s4", Name: "dup", Instance: "tmux/work"},
	}}
	if found, err := sessions.Resolve("s2", current, "laptop"); err != nil || found.ShortID != "s2" {
		t.Fatalf("id first: %+v err=%v", found, err)
	}
	if found, err := sessions.Resolve("laptop/work", current, "laptop"); err != nil || found.ShortID != "s2" {
		t.Fatalf("host/name: %+v err=%v", found, err)
	}
	if _, err := sessions.Resolve("dup", current, "laptop"); !errors.Is(err, api.ErrAmbiguous) {
		t.Fatalf("ambiguous err=%v", err)
	}
	current.All = append(current.All, snapshot.Session{Host: host.Local, ShortID: "s5", Name: "project/task"})
	if found, err := sessions.Resolve("project/task", current, "laptop"); err != nil || found.ShortID != "s5" {
		t.Fatalf("a name with a slash: %+v err=%v", found, err)
	}
}

func TestPeerIDsAndNamesCannotResolveAsLocalSessions(t *testing.T) {
	sessions := daemon.NewSessions(nil, "tmux/default", nil)
	local := snapshot.Session{Host: host.Local, ShortID: "s1", Name: "peer/name"}
	remote := snapshot.Session{Host: "peer", ShortID: "s1", Name: "remote-only"}
	for _, rows := range [][]snapshot.Session{{remote, local}, {local, remote}} {
		current := snapshot.Snapshot{All: rows}
		for _, address := range []string{"s1", "local/s1", "box/s1", "peer/name", "box/peer/name"} {
			got, err := sessions.Resolve(address, current, "box")
			if err != nil || got.Host != host.Local || got.ShortID != local.ShortID {
				t.Fatalf("%q resolved to %+v, %v", address, got, err)
			}
		}
		if _, err := sessions.Resolve("local/remote-only", current, "box"); !errors.Is(err, api.ErrNoSession) {
			t.Fatalf("peer-only name: %v", err)
		}
	}
}

func TestARemovalBlockInTheStoreRefusesRemoval(t *testing.T) {
	backend := muxtest.New(muxtest.Session("$1", "alpha"), muxtest.Session("$2", "beta"))
	backend.Client = "/dev/ttys004"
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, daemontest.Deps(t, backend, nil))
	client := dial(t, paths)
	ctx := context.Background()
	if err := client.SetSession(ctx, api.SessionSetParams{Session: "beta", Setting: "remove-blocked", Value: "agent still running"}); err != nil {
		t.Fatal(err)
	}
	removed, err := client.RemoveSession(ctx, api.SessionRemoveParams{Session: api.SessionRef{Host: api.LocalHost, ID: "$2"}, Name: "beta", Caller: api.Caller{Pane: "%1"}})
	if err != nil || !strings.Contains(removed.Failure, "agent still running") {
		t.Fatalf("removed=%+v err=%v", removed, err)
	}
}

// slowSource answers its first read with a session list taken before a new
// session appeared, and only after the second read has started.
type slowSource struct {
	calls  atomic.Int32
	second chan struct{}
}

func (s *slowSource) Topology() (mux.Topology, error) {
	switch s.calls.Add(1) {
	case 1:
		// Serialized reads never let the second start; the timeout ends the wait.
		select {
		case <-s.second:
		case <-time.After(200 * time.Millisecond):
		}
		return mux.Topology{Sessions: []mux.Session{created(muxtest.Session("$1", "alpha"), "100")}}, nil
	case 2:
		close(s.second)
	}
	return mux.Topology{Sessions: []mux.Session{created(muxtest.Session("$1", "alpha"), "100"), created(muxtest.Session("$2", "beta"), "200")}}, nil
}

func TestAnOlderReadChangesNoIdANewerOneGave(t *testing.T) {
	sessions := daemon.NewSessions(sqlitetest.Open(t).Sessions(), "muxtest/default", func() []string { return nil })
	source := &slowSource{second: make(chan struct{})}
	read := sessions.Source(source)
	done := make(chan struct{})
	go func() {
		_, _ = read.Read()
		close(done)
	}()
	for source.calls.Load() == 0 {
		time.Sleep(time.Millisecond)
	}
	newer, err := read.Read()
	if err != nil {
		t.Fatal(err)
	}
	<-done
	beta := newer.Settings["$2"].ShortID
	if after, _ := read.Read(); beta == "" || after.Settings["$2"].ShortID != beta {
		t.Fatalf("beta's id changed from %s to %s", beta, after.Settings["$2"].ShortID)
	}
}

// A multiplexer that cannot say when a session was created leaves it empty;
// a session that is gone must still be forgotten.
func TestAGoneSessionIsForgottenEvenWhenNoCreationTimeIsReported(t *testing.T) {
	db := sqlitetest.Open(t)
	backend := muxtest.New(muxtest.Session("$1", "alpha"))
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, daemontest.DepsFrom(backend, nil, db))
	client := dial(t, paths)
	if ids := shortIDs(t, client); ids["alpha"] == "" {
		t.Fatalf("ids=%v", ids)
	}
	backend.SetSessions(muxtest.Session("$2", "beta"))
	if ids := shortIDs(t, client); ids["beta"] == "" || len(ids) != 1 {
		t.Fatalf("ids=%v", ids)
	}
	// Listing forgets nothing; the refresh that a change asks for does.
	if err := client.SetSession(t.Context(), api.SessionSetParams{Session: "beta", Setting: "category", Value: "Review"}); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		listed, err := db.Sessions().List(context.Background())
		if err == nil && len(listed) == 1 {
			return
		}
		if time.Now().After(deadline) {
			kept := len(listed)
			t.Fatalf("the store keeps %d sessions' settings, want only beta's: %v", kept, err)
		}
		time.Sleep(10 * time.Millisecond)
	}
}
