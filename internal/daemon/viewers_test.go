package daemon

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/host"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/mux/muxtest"
	"github.com/napisani/muxsy/internal/store"
	"github.com/napisani/muxsy/internal/store/sqlite/sqlitetest"
)

func newViewers(t *testing.T, backend *muxtest.Backend) *Viewers {
	t.Helper()
	return NewViewers(backend, sqlitetest.Open(t).Viewers(), slog.New(slog.DiscardHandler))
}

func notAttached(err error) bool {
	var rpcErr *api.Error
	return errors.As(err, &rpcErr) && rpcErr.Code == api.CodeNotAttached
}

func TestAViewerAttachesToLandingThenWhereMuxsyPutsIt(t *testing.T) {
	backend := muxtest.New(muxtest.Session("$1", "web"), muxtest.Session("$2", "db"))
	viewers := newViewers(t, backend)
	ctx := context.Background()
	if err := viewers.Switch(ctx, "mbp.ttys004", "$1"); !notAttached(err) {
		t.Fatalf("switching an unregistered viewer: %v", err)
	}
	registered, err := viewers.Register(ctx, api.ClientRegisterParams{ID: "mbp.ttys004", PID: 4242})
	if err != nil || string(registered.Session) != "$100" || backend.Created[0].Name != LandingName {
		t.Fatalf("registered=%+v err=%v created=%+v", registered, err, backend.Created)
	}
	if err := viewers.Switch(ctx, "mbp.ttys004", "$1"); !notAttached(err) {
		t.Fatalf("switching before the client attached: %v", err)
	}
	backend.SetClients(mux.Client{ID: "/dev/ttys900", PID: 4242, Session: mux.SessionID(registered.Session)})
	if err := viewers.Switch(ctx, "mbp.ttys004", "$1"); err != nil {
		t.Fatal(err)
	}
	if log := backend.Log(); !slices.Contains(log, "keep-attached $1") || log[len(log)-1] != "switch $1 /dev/ttys900" {
		t.Fatalf("operations=%q", log)
	}
	again, err := viewers.Register(ctx, api.ClientRegisterParams{ID: "mbp.ttys004", PID: 5151})
	if err != nil || again.Session != "$1" {
		t.Fatalf("a reconnecting viewer went to %q: %v", again.Session, err)
	}
	if _, err := viewers.Register(ctx, api.ClientRegisterParams{ID: "../x", PID: 1}); err == nil {
		t.Fatal("an invalid viewer id was accepted")
	}
}

func TestParkingASessionMovesOnlyItsViewersToTheLandingSession(t *testing.T) {
	backend := muxtest.New(muxtest.Session("$1", "web"), muxtest.Session("$2", "db"))
	viewers := newViewers(t, backend)
	ctx := context.Background()
	for id, pid := range map[string]int{"mbp.a": 1, "mbp.b": 2} {
		if _, err := viewers.Register(ctx, api.ClientRegisterParams{ID: id, PID: pid}); err != nil {
			t.Fatal(err)
		}
	}
	backend.SetClients(mux.Client{ID: "/dev/a", PID: 1, Session: "$1"}, mux.Client{ID: "/dev/b", PID: 2, Session: "$2"})
	if err := viewers.Park(ctx, "$1"); err != nil {
		t.Fatal(err)
	}
	if log := backend.Log(); !slices.Contains(log, "switch $100 /dev/a") || slices.Contains(log, "switch $100 /dev/b") {
		t.Fatalf("operations=%q", log)
	}
	if storedViewers(t, viewers)["mbp.a"].Session != "$100" {
		t.Fatalf("viewers=%+v", storedViewers(t, viewers))
	}
}

func TestSwitchingAwayDuringParkingKeepsTheNewDestination(t *testing.T) {
	backend := muxtest.New(muxtest.Session("$1", "old"), muxtest.Session("$2", "new"))
	viewers := newViewers(t, backend)
	ctx := t.Context()
	if _, err := viewers.Register(ctx, api.ClientRegisterParams{ID: "viewer", PID: 71}); err != nil {
		t.Fatal(err)
	}
	backend.SetClients(mux.Client{ID: "/dev/a", PID: 71, Session: "$1"})
	done := make(chan error, 2)
	go func() { done <- viewers.Switch(ctx, "viewer", "$2") }()
	go func() { done <- viewers.Park(ctx, "$1") }()
	for range 2 {
		if err := <-done; err != nil {
			t.Fatal(err)
		}
	}
	clients, err := backend.Clients(ctx)
	if err != nil || len(clients) != 1 || clients[0].Session != "$2" || storedViewers(t, viewers)["viewer"].Session != "$2" {
		t.Fatalf("viewer did not reach and remember its destination: %+v, %v", clients, err)
	}
}

func TestReconcileParksViewersOfASessionKilledOutsideMuxsy(t *testing.T) {
	backend := muxtest.New(muxtest.Session("$1", "web"), muxtest.Session("$2", "db"), muxtest.Session("$3", "notes"))
	viewers := newViewers(t, backend)
	ctx := context.Background()
	for id, pid := range map[string]int{"mbp.a": 1, "mbp.b": 2, "mbp.c": 3} {
		if _, err := viewers.Register(ctx, api.ClientRegisterParams{ID: id, PID: pid}); err != nil {
			t.Fatal(err)
		}
	}
	backend.SetClients(mux.Client{ID: "/dev/a", PID: 1, Session: "$100"}, mux.Client{ID: "/dev/b", PID: 2, Session: "$100"}, mux.Client{ID: "/dev/c", PID: 3, Session: "$100"})
	for id, target := range map[string]mux.SessionID{"mbp.a": "$1", "mbp.b": "$2", "mbp.c": "$3"} {
		if err := viewers.Switch(ctx, id, target); err != nil {
			t.Fatal(err)
		}
	}
	// tmux moves a's client to a surviving session; c's user moved on their own.
	backend.SetSessions(muxtest.Session("$2", "db"), muxtest.Session("$3", "notes"), muxtest.Session("$100", LandingName))
	backend.SetClients(mux.Client{ID: "/dev/a", PID: 1, Session: "$2"}, mux.Client{ID: "/dev/b", PID: 2, Session: "$2"}, mux.Client{ID: "/dev/c", PID: 3, Session: "$2"})
	viewers.Reconcile(ctx)
	state := storedViewers(t, viewers)
	if state["mbp.a"].Session != "$100" || state["mbp.b"].Session != "$2" || state["mbp.c"].Session != "$2" {
		t.Fatalf("viewers=%+v", state)
	}
	if log := backend.Log(); log[len(log)-1] != "switch $100 /dev/a" {
		t.Fatalf("operations=%q", log)
	}
	// A viewer attached long ago is kept while its attach reconnects, for
	// viewerGrace from when its client went.
	later := time.Now().Add(time.Hour)
	viewers.now = func() time.Time { return later }
	backend.SetClients(mux.Client{ID: "/dev/a", PID: 1, Session: "$100"})
	viewers.Reconcile(ctx)
	if left := storedViewers(t, viewers); len(left) != 3 || left["mbp.b"].Missing.IsZero() || !left["mbp.a"].Missing.IsZero() {
		t.Fatalf("viewers after their clients went=%+v", left)
	}
	backend.SetClients(mux.Client{ID: "/dev/a", PID: 1, Session: "$100"}, mux.Client{ID: "/dev/b", PID: 2, Session: "$2"})
	viewers.Reconcile(ctx)
	if !storedViewers(t, viewers)["mbp.b"].Missing.IsZero() {
		t.Fatal("a viewer whose client came back is still missing")
	}
	backend.SetClients()
	viewers.Reconcile(ctx)
	viewers.now = func() time.Time { return later.Add(viewerGrace + time.Minute) }
	viewers.Reconcile(ctx)
	if left := storedViewers(t, viewers); len(left) != 0 {
		t.Fatalf("viewers without clients kept=%+v", left)
	}
}

func TestAWindowIsOpenedOncePerHostAndClientAndClosedWhenEitherGoes(t *testing.T) {
	backend := muxtest.New(muxtest.Session("$1", "web"))
	var attached []string
	windows := NewWindows(backend, "mbp", func(peer host.Name, _, id string) ([]string, error) {
		attached = append(attached, string(peer)+" "+id)
		return []string{"attach", id}, nil
	})
	ctx := context.Background()
	window, id, err := windows.Open(ctx, "supermicro", "supermicro.local", "/dev/ttys004")
	if err != nil || id != "mbp.ttys004" || backend.Created[0].Name != "_muxsy_to_supermicro_ttys004" {
		t.Fatalf("window=%q id=%q err=%v created=%+v", window, id, err, backend.Created)
	}
	if len(backend.Windows) != 1 || !slices.Equal(backend.Windows[0].Command, []string{"attach", id}) {
		t.Fatalf("windows=%+v", backend.Windows)
	}
	if again, _, err := windows.Open(ctx, "supermicro", "supermicro.local", "/dev/ttys004"); err != nil || again != window || len(attached) != 1 {
		t.Fatalf("reopened=%q err=%v attached=%v", again, err, attached)
	}
	if _, _, err := windows.Open(ctx, "omarchylab", "omarchylab.local", "/dev/ttys004"); err != nil {
		t.Fatal(err)
	}
	backend.SetClients(mux.Client{ID: "/dev/ttys004", PID: 1, Session: window})
	if err := windows.Prune(ctx, func(peer host.Name) bool { return peer == "supermicro" }); err != nil {
		t.Fatal(err)
	}
	if log := backend.Log(); log[len(log)-1] != "kill $101" || slices.Contains(log, "kill "+string(window)) {
		t.Fatalf("operations=%q", log)
	}
	backend.SetClients()
	if err := windows.Prune(ctx, func(host.Name) bool { return true }); err != nil {
		t.Fatal(err)
	}
	if log := backend.Log(); log[len(log)-1] != "kill "+string(window) {
		t.Fatalf("operations=%q", log)
	}
}

func TestHostWindowRouteSurvivesAWindowsRestart(t *testing.T) {
	backend := muxtest.New(muxtest.Session("$1", "web"))
	attach := func(_ host.Name, destination, id string) ([]string, error) {
		return []string{"attach", destination, id}, nil
	}
	ctx := t.Context()
	windows := NewWindows(backend, "mbp", attach)
	older, id, err := windows.Open(ctx, "remote", "lan", "/dev/ttys004")
	if err != nil {
		t.Fatal(err)
	}
	windows = NewWindows(backend, "mbp", attach)
	kept, keptID, err := windows.Open(ctx, "remote", "lan", "/dev/ttys004")
	if err != nil || kept != older || keptID != id || len(backend.Windows) != 1 {
		t.Fatalf("restart replaced a window on an unchanged route: window=%q viewer=%q err=%v", kept, keptID, err)
	}
	current, sameID, err := windows.Open(ctx, "remote", "tailnet", "/dev/ttys004")
	if err != nil || current == older || id != sameID {
		t.Fatalf("window %q → %q, viewer %q → %q: %v", older, current, id, sameID, err)
	}
	if got := backend.Windows[1].Command; !slices.Equal(got, []string{"attach", "tailnet", id}) {
		t.Fatalf("the replacement did not use the new route: %v", got)
	}
}

func storedViewers(t *testing.T, viewers *Viewers) map[string]store.Viewer {
	t.Helper()
	all, err := viewers.store.All(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return all
}
