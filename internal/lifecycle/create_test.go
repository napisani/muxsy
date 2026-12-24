package lifecycle

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/napisani/muxsy/internal/command"
	"github.com/napisani/muxsy/internal/hook"
	"github.com/napisani/muxsy/internal/host"
	"github.com/napisani/muxsy/internal/mux"
)

func TestCreateRunsTheHooksAroundMakingTheSession(t *testing.T) {
	client := &fakeClient{}
	client.paths = []string{"/work/notes"}
	manager := fixture(client, nil)
	created, err := manager.Create(context.Background(), CreateRequest{Name: "notes"})
	if err != nil || created.ID != "$new" || created.Name != "notes" || len(created.Warnings) != 0 {
		t.Fatalf("created=%+v err=%v", created, err)
	}
	want := []string{"local creating notes", "create notes", "local created notes"}
	if !reflect.DeepEqual(client.operations, want) {
		t.Fatalf("operations = %#v, want %#v", client.operations, want)
	}
	events := hooksOf(manager).events
	if !reflect.DeepEqual(events[0], Subject{Host: host.Local, Name: "notes"}) || !reflect.DeepEqual(events[1], Subject{Host: host.Local, ID: "$new", Name: "notes", PanePaths: []string{"/work/notes"}}) {
		t.Fatalf("a Session that does not exist yet has no ID or paths; the created event carries both: %#v", events)
	}
}

func TestACancellingHookStopsCreationBeforeTheSessionExists(t *testing.T) {
	client := &fakeClient{}
	manager := fixture(client, nil)
	hooksOf(manager).script(SessionCreating, hook.Result{Veto: "names must start with a ticket id"})
	_, err := manager.Create(context.Background(), CreateRequest{Name: "notes"})
	var veto *hook.VetoError
	if !errors.As(err, &veto) || veto.Reason != "names must start with a ticket id" {
		t.Fatalf("err = %v", err)
	}
	if !reflect.DeepEqual(client.operations, []string{"local creating notes"}) {
		t.Fatalf("operations = %#v: nothing may be created after a cancel", client.operations)
	}
}

func TestCreationWarningsFromBothHooksReachTheCaller(t *testing.T) {
	manager := fixture(&fakeClient{}, nil)
	hooks := hooksOf(manager)
	hooks.script(SessionCreating, hook.Result{Warnings: []string{"before"}})
	hooks.script(SessionCreated, hook.Result{Warnings: []string{"after"}})
	created, err := manager.Create(context.Background(), CreateRequest{Name: "notes"})
	if err != nil || !reflect.DeepEqual(created.Warnings, []string{"before", "after"}) {
		t.Fatalf("created=%+v err=%v", created, err)
	}
}

func TestACreatedHookDoesNotRunWhenTheSessionWasNotMade(t *testing.T) {
	client := &fakeClient{}
	client.createErr = errors.New("boom")
	manager := fixture(client, nil)
	if _, err := manager.Create(context.Background(), CreateRequest{Name: "notes"}); err == nil {
		t.Fatal("Create() error = nil")
	}
	if !reflect.DeepEqual(client.operations, []string{"local creating notes", "create notes"}) {
		t.Fatalf("operations = %#v", client.operations)
	}
}

func TestCreateReportsTmuxsReasonNotTheFailedCommand(t *testing.T) {
	failure := &command.ExitError{Command: "tmux new-session -d -s main", Code: 1, Stderr: "duplicate session: main", Err: errors.New("exit status 1")}
	manager := fixture(&fakeClient{createErr: failure}, nil)
	_, err := manager.Create(context.Background(), CreateRequest{Name: "main"})
	if err == nil || err.Error() != `cannot create "main" on local: duplicate session: main` {
		t.Fatalf("err = %v", err)
	}
}

func TestCreateShowsTheNameTmuxReportsWithoutControlCharacters(t *testing.T) {
	manager := fixture(&fakeClient{shown: "no\x1b[2Jtes"}, nil)
	created, err := manager.Create(context.Background(), CreateRequest{Name: "notes"})
	if err != nil || created.Name != "no[2Jtes" {
		t.Fatalf("created=%+v err=%v", created, err)
	}
}

func TestCreateWithoutHooksJustMakesTheSession(t *testing.T) {
	client := &fakeClient{}
	manager := fixture(client, nil)
	manager.hooks = nil
	if _, err := manager.Create(context.Background(), CreateRequest{Name: "notes"}); err != nil || !reflect.DeepEqual(client.operations, []string{"create notes"}) {
		t.Fatalf("err=%v operations=%#v", err, client.operations)
	}
}

func TestEveryLifecycleEventIsDeclaredAndOnlyTheBeforeEventsCanVeto(t *testing.T) {
	want := map[string]hook.Answer{"session.creating": hook.Veto, "session.created": hook.None, "session.removing": hook.Veto, "session.removed": hook.None}
	if len(Events) != len(want) {
		t.Fatalf("Events = %+v", Events)
	}
	for _, event := range Events {
		if answer, ok := want[event.Name]; !ok || event.Answer != answer || event.Timeout <= 0 {
			t.Errorf("%+v, want answer %v", event, answer)
		}
	}
}

func TestAFailedPanePathReadIsAWarningAndTheCreatedHookStillRuns(t *testing.T) {
	client := &fakeClient{}
	client.pathsErr = errors.New("tmux busy")
	manager := fixture(client, nil)
	created, err := manager.Create(context.Background(), CreateRequest{Name: "notes"})
	if err != nil || created.ID != "$new" {
		t.Fatalf("created=%+v err=%v: a path read failure must not fail the creation", created, err)
	}
	if len(created.Warnings) != 1 || !strings.Contains(created.Warnings[0], "tmux busy") {
		t.Fatalf("warnings = %v", created.Warnings)
	}
	if got := hooksOf(manager).events[1]; got.ID != "$new" || len(got.PanePaths) != 0 {
		t.Fatalf("created event = %#v", got)
	}
}

func TestCreateReadsNoPanePathsWithoutHooks(t *testing.T) {
	manager := fixture(&fakeClient{pathsErr: errors.New("would be an error")}, nil)
	manager.hooks = nil
	created, err := manager.Create(context.Background(), CreateRequest{Name: "notes"})
	if err != nil || len(created.Warnings) != 0 {
		t.Fatalf("created=%+v err=%v: with no hooks nothing should read the paths", created, err)
	}
}

// The free name is chosen against every Session the multiplexer has, hidden
// ones too, as tmux stores names, and the hooks see the name used.
func TestAUniqueCreateTakesTheFirstFreeName(t *testing.T) {
	client := &fakeClient{sessions: []mux.Session{{Name: "monorepo"}, {Name: "monorepo-2"}}}
	manager := fixture(client, nil)
	for name, want := range map[string]string{"monorepo": "monorepo-3", "fresh": "fresh"} {
		created, err := manager.Create(context.Background(), CreateRequest{Name: name, Unique: true})
		if err != nil || created.Name != want {
			t.Errorf("%s: created=%+v err=%v", name, created, err)
		}
	}
	if !slices.Contains(client.operations, "local creating monorepo-3") || !slices.Contains(client.operations, "create fresh") {
		t.Fatalf("operations=%v", client.operations)
	}
	if created, err := manager.Create(context.Background(), CreateRequest{Name: "monorepo"}); err != nil || created.Name != "monorepo" {
		t.Fatalf("a create that is not unique was renamed: %+v %v", created, err)
	}
}

// A claimed name is held until its Session exists: a second creator waits,
// then sees it taken.
func TestAClaimedNameWaitsForItsSession(t *testing.T) {
	client := &fakeClient{sessions: []mux.Session{{Name: "app"}}}
	names := NewNames(client)
	first, release, err := names.Claim(context.Background(), "app")
	if err != nil || first != "app-2" {
		t.Fatalf("first=%q err=%v", first, err)
	}
	second := make(chan string)
	go func() {
		name, release, _ := names.Claim(context.Background(), "app")
		release()
		second <- name
	}()
	select {
	case name := <-second:
		t.Fatalf("a second claim got %q while the first was held", name)
	case <-time.After(50 * time.Millisecond):
	}
	client.sessions = append(client.sessions, mux.Session{Name: first})
	release()
	release()
	if name := <-second; name != "app-3" {
		t.Fatalf("second=%q", name)
	}
}

// The session.created hooks run once the name is taken, without holding it.
func TestTheCreatedHooksRunWithoutHoldingTheName(t *testing.T) {
	manager := fixture(&fakeClient{}, nil)
	free := false
	hooksOf(manager).during = map[string]func(){SessionCreated.Name: func() {
		_, release, _ := manager.names.Claim(context.Background(), "other")
		release()
		free = true
	}}
	if _, err := manager.Create(context.Background(), CreateRequest{Name: "notes", Unique: true}); err != nil || !free {
		t.Fatalf("err=%v created hook ran=%v", err, free)
	}
}

// renaming keeps a session's name as a multiplexer that rewrites it would.
type renaming struct{ *fakeClient }

func (renaming) StoredName(name string) string { return strings.ReplaceAll(name, ".", "_") }

// A claim is the name as the multiplexer would keep it, free in that form.
func TestAClaimIsTheNameAsTheMultiplexerKeepsIt(t *testing.T) {
	names := NewNames(renaming{&fakeClient{sessions: []mux.Session{{Name: "my_app"}}}})
	name, release, err := names.Claim(context.Background(), "my.app")
	release()
	if err != nil || name != "my_app-2" {
		t.Fatalf("name=%q err=%v", name, err)
	}
}

// A claim waiting on another gives up when its context ends.
func TestAWaitingClaimGivesUpWithItsContext(t *testing.T) {
	names := NewNames(&fakeClient{})
	_, release, err := names.Claim(context.Background(), "app")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, _, err := names.Claim(ctx, "app"); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err=%v", err)
	}
}

// A create waiting for its name gives up with its caller, making nothing.
func TestACreateWaitingForItsNameGivesUpWithItsCaller(t *testing.T) {
	client := &fakeClient{}
	manager := fixture(client, nil)
	_, release, err := manager.names.Claim(context.Background(), "app")
	if err != nil {
		t.Fatal(err)
	}
	defer release()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	if _, err := manager.Create(ctx, CreateRequest{Name: "app", Unique: true}); !errors.Is(err, context.DeadlineExceeded) || len(client.operations) != 0 {
		t.Fatalf("err=%v operations=%v", err, client.operations)
	}
}
