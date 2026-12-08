package config

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/napisani/muxsy/internal/category"
	"github.com/napisani/muxsy/internal/command"
	"github.com/napisani/muxsy/internal/hook"
	"github.com/napisani/muxsy/internal/host"
	"github.com/napisani/muxsy/internal/lifecycle"
	"github.com/napisani/muxsy/internal/luavm"
	"github.com/napisani/muxsy/internal/metadata"
	"github.com/napisani/muxsy/internal/snapshot"
	"github.com/napisani/muxsy/internal/spawn"
	"github.com/napisani/muxsy/internal/worktrees"
	lua "github.com/yuin/gopher-lua"
)

// scriptRunner answers commands by their rendered command line and records
// every call. A reply with block set waits for it, to hold a hook open.
type scriptRunner struct {
	mu      sync.Mutex
	replies map[string]reply
	calls   []string
}

type reply struct {
	out   string
	err   error
	block chan struct{}
}

func (r *scriptRunner) Run(ctx context.Context, name string, args ...string) ([]byte, error) {
	line := command.Line(name, args...)
	r.mu.Lock()
	r.calls = append(r.calls, line)
	answer, ok := r.replies[line]
	r.mu.Unlock()
	if !ok {
		return nil, &command.ExitError{Command: line, Code: 1, Err: errors.New("exit status 1")}
	}
	if answer.block != nil {
		select {
		case <-answer.block:
		case <-ctx.Done():
			return nil, &command.ExitError{Command: line, Code: -1, Err: ctx.Err()}
		}
	}
	return []byte(answer.out), answer.err
}

func (r *scriptRunner) called() []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]string(nil), r.calls...)
}

type logBuffer struct {
	mu     sync.Mutex
	buffer bytes.Buffer
}

func (b *logBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buffer.Write(p)
}

func (b *logBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buffer.String()
}

type fixture struct {
	runner *scriptRunner
	logs   *logBuffer
}

func newFixture() *fixture {
	return &fixture{runner: &scriptRunner{replies: map[string]reply{}}, logs: &logBuffer{}}
}

func (f *fixture) load(t *testing.T, lua string) (*Engine, error) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "init.lua")
	if err := os.WriteFile(path, []byte(lua), 0o644); err != nil {
		t.Fatal(err)
	}
	return Load(path, Deps{
		Runner: func(name host.Name) (command.Runner, error) {
			if name == "nowhere" {
				return nil, errors.New("unknown host \"nowhere\"")
			}
			return f.runner, nil
		},
		Logger:   slog.New(slog.NewTextHandler(f.logs, nil)),
		Events:   testEvents,
		Settings: testSettings,
	})
}

// testEvents and testSettings are what the daemon declares.
var (
	testEvents   = slices.Concat(lifecycle.Events, spawn.Events, worktrees.Events, []hook.Spec{snapshot.Listing.Spec})
	testSettings = []hook.Decoder{category.Setting, host.Setting}
)

// fire runs a lifecycle Event's hooks for one payload.
func fire(runner hook.Runner, event hook.Event[lifecycle.Subject, lifecycle.Fields], payload lifecycle.Subject) hook.Result {
	return event.Fire(runner, payload)[0]
}

// listed runs the session.listing hooks over sessions: whether each is
// listed, and the warnings of the pass.
func listed(engine *Engine, sessions ...snapshot.Session) ([]bool, []string) {
	shown := make([]bool, len(sessions))
	var warnings []string
	for index, result := range snapshot.Listing.Fire(engine, sessions...) {
		shown[index] = result.Veto == ""
		warnings = append(warnings, result.Warnings...)
	}
	return shown, warnings
}

func (f *fixture) mustLoad(t *testing.T, lua string) *Engine {
	t.Helper()
	engine, err := f.load(t, lua)
	if err != nil || engine == nil {
		t.Fatalf("Load() = %v, %v", engine, err)
	}
	return engine
}

func subject() lifecycle.Subject {
	return lifecycle.Subject{Host: host.Local, ID: "$2", Name: "feature", PanePaths: []string{"/work/tree", "/work/tree/sub"}}
}

func TestAMissingFileIsNoConfiguration(t *testing.T) {
	engine, err := Load(filepath.Join(t.TempDir(), "absent.lua"), Deps{})
	if engine != nil || err != nil {
		t.Fatalf("Load() = %v, %v", engine, err)
	}
}

func TestLoadErrorsNameTheFileAndLine(t *testing.T) {
	for name, source := range map[string]string{
		"syntax":        "local a = 1\nx = = 2",
		"runtime":       "local a = 1\n\nerror('boom')",
		"unknown event": "on('session.exploded', function() end)",
		"bad mode":      "on('session.removed', function() end, {mode = 'sometimes'})",
		"bad option":    "on('session.removed', function() end, {mod = 'async'})",
		"bad timeout":   "on('session.removed', function() end, {timeout = -1})",
		"bad on_error":  "on('session.removed', function() end, {on_error = 'ignore'})",
		"load commands": "run_command('local', {'true'})",
		"bytecode":      "x = load(string.dump(function() end))",
	} {
		t.Run(name, func(t *testing.T) {
			engine, err := newFixture().load(t, source)
			if err == nil || engine != nil {
				t.Fatalf("Load() = %v, %v, want an error", engine, err)
			}
			var failure *luavm.ScriptError
			if !errors.As(err, &failure) || failure.Line == 0 {
				t.Fatalf("error %q does not name the line", err)
			}
		})
	}
}

func TestARunawayInitFileIsCutOff(t *testing.T) {
	started := time.Now()
	engine, err := newFixture().load(t, "while true do end")
	if !errors.Is(err, luavm.ErrTimedOut) || engine != nil || time.Since(started) > 5*time.Second {
		t.Fatalf("Load() = %v, %v after %s", engine, err, time.Since(started))
	}
}

func TestOnlyTheDocumentedLibrariesAreOpen(t *testing.T) {
	f := newFixture()
	engine := f.mustLoad(t, `
		local missing = {}
		for _, name in ipairs({"os", "io", "package", "debug", "require", "module", "dofile", "loadfile", "load", "loadstring", "collectgarbage"}) do
			if _G[name] ~= nil then missing[#missing + 1] = name end
		end
		if #missing > 0 then error("reachable: " .. table.concat(missing, ",")) end
		assert(string.sub("abc", 2) == "bc" and table.concat({1, 2}) == "12" and math.max(1, 2) == 2)
	`)
	if engine == nil {
		t.Fatal("engine is nil")
	}
}

func TestWithoutListingHooksEverySessionIsListed(t *testing.T) {
	engine := newFixture().mustLoad(t, "-- hooks only")
	if shown, _ := listed(engine, snapshot.Session{Name: "_popup_x"}); !shown[0] {
		t.Fatal("a config without session.listing hooks hid a session")
	}
}

func TestListingHooksDecidePerSessionAndAnyFalseHides(t *testing.T) {
	engine := newFixture().mustLoad(t, `
		on("session.listing", function(ev)
			return ev.event == "session.listing" and ev.session.name:sub(1, 7) ~= "_popup_" and ev.host == "local"
		end)
		on("session.listing", function(ev) return ev.session.project ~= "secret" end)`)
	cases := []struct {
		session snapshot.Session
		want    bool
	}{
		{snapshot.Session{Host: host.Local, Name: "main"}, true},
		{snapshot.Session{Host: host.Local, Name: "_popup_x"}, false},
		{snapshot.Session{Host: "box", Name: "main"}, false},
		{snapshot.Session{Host: host.Local, Name: "main", Metadata: metadata.Result{Project: "secret"}}, false},
	}
	for _, c := range cases {
		if shown, _ := listed(engine, c.session); shown[0] != c.want {
			t.Errorf("listed(%s/%s) = %v, want %v", c.session.Host, c.session.Name, shown[0], c.want)
		}
	}
}

func TestAFailingListingHookListsTheSessionAndWarns(t *testing.T) {
	for name, source := range map[string]string{
		"error":        "error('hook broke')",
		"runaway":      "while true do end",
		"swallowed by": "while true do pcall(function() while true do end end) end",
	} {
		t.Run(name, func(t *testing.T) {
			engine := newFixture().mustLoad(t, `on("session.listing", function() `+source+` end)`)
			started := time.Now()
			shown, warnings := listed(engine, snapshot.Session{Name: "main"})
			if !shown[0] {
				t.Fatal("a failing hook hid the session")
			}
			if elapsed := time.Since(started); elapsed > 3*time.Second {
				t.Fatalf("hook ran for %s", elapsed)
			}
			if len(warnings) == 0 || !strings.Contains(warnings[0], "session.listing hook") {
				t.Fatalf("warnings=%q", warnings)
			}
		})
	}
	// A hook that asked to veto on error hides the session it failed on.
	engine := newFixture().mustLoad(t, `on("session.listing", function() error("broke") end, {on_error = "cancel"})`)
	if shown, _ := listed(engine, snapshot.Session{Name: "main"}); shown[0] {
		t.Fatal("on_error = cancel listed the session")
	}
}

func TestListingHooksCannotBeAsyncAndCreatedHooksCannotVeto(t *testing.T) {
	engine := &Engine{deps: Deps{Events: testEvents}}
	for _, refused := range []struct {
		event   string
		options map[string]lua.LValue
		want    error
	}{
		{"session.listing", map[string]lua.LValue{"mode": lua.LString("async")}, ErrAnswersBlock},
		{"session.removed", map[string]lua.LValue{"on_error": lua.LString("cancel")}, ErrAlreadyHappened},
	} {
		if _, err := engine.hookSpec(refused.event, refused.options); !errors.Is(err, refused.want) {
			t.Fatalf("%s %v: err=%v", refused.event, refused.options, err)
		}
	}
}

func TestRemovingHookReceivesTheSessionAndPanePaths(t *testing.T) {
	engine := newFixture().mustLoad(t, `
		on("session.removing", function(ev)
			if ev.event ~= "session.removing" or ev.host ~= "local" then return false, "bad event " .. ev.event end
			if ev.session.id ~= "$2" or ev.session.name ~= "feature" then return false, "bad session" end
			if #ev.paths ~= 2 or ev.paths[1] ~= "/work/tree" or ev.paths[2] ~= "/work/tree/sub" then return false, "bad paths" end
		end, {mode = "blocking"})`)
	if result := fire(engine, lifecycle.SessionRemoving, subject()); result.Veto != "" || len(result.Warnings) != 0 {
		t.Fatalf("result = %+v", result)
	}
}

func TestABlockingHookCancelsWithItsReasonAndLaterHooksDoNotRun(t *testing.T) {
	f := newFixture()
	engine := f.mustLoad(t, `
		on("session.removing", function() return false, "worktree has changes" end, {mode = "blocking"})
		on("session.removing", function() run_command("local", {"never"}) end, {mode = "blocking"})
		on("session.removing", function() run_command("local", {"never-async"}) end)`)
	result := fire(engine, lifecycle.SessionRemoving, subject())
	if result.Veto != "worktree has changes" {
		t.Fatalf("result = %+v", result)
	}
	engine.Close(time.Second)
	if calls := f.runner.called(); len(calls) != 0 {
		t.Fatalf("hooks after the cancel ran: %v", calls)
	}
}

func TestAHookThatReturnsNothingOrTrueLetsTheRemovalProceed(t *testing.T) {
	engine := newFixture().mustLoad(t, `
		on("session.removing", function() end, {mode = "blocking"})
		on("session.removing", function() return true end, {mode = "blocking"})`)
	if result := fire(engine, lifecycle.SessionRemoving, subject()); result.Veto != "" {
		t.Fatalf("result = %+v", result)
	}
}

func TestAFailingHookWarnsAndProceedsUnlessItCancelsOnError(t *testing.T) {
	proceeds := newFixture().mustLoad(t, `on("session.removing", function() error("boom") end, {mode = "blocking"})`)
	result := fire(proceeds, lifecycle.SessionRemoving, subject())
	if result.Veto != "" || len(result.Warnings) != 1 || !strings.Contains(result.Warnings[0], "init.lua:1") || !strings.Contains(result.Warnings[0], "boom") {
		t.Fatalf("result = %+v", result)
	}
	cancels := newFixture().mustLoad(t, `on("session.removing", function() error("boom") end, {mode = "blocking", on_error = "cancel"})`)
	result = fire(cancels, lifecycle.SessionRemoving, subject())
	if !strings.Contains(result.Veto, "boom") || len(result.Warnings) != 1 {
		t.Fatalf("result = %+v", result)
	}
}

func TestARunawayHookIsCutOffAtItsTimeout(t *testing.T) {
	for name, body := range map[string]string{
		"loop":                "while true do end",
		"loop inside a pcall": "while true do pcall(function() while true do end end) end",
	} {
		t.Run(name, func(t *testing.T) {
			engine := newFixture().mustLoad(t, `on("session.removing", function() `+body+` end, {mode = "blocking", timeout = 0.1, on_error = "cancel"})`)
			started := time.Now()
			result := fire(engine, lifecycle.SessionRemoving, subject())
			if elapsed := time.Since(started); elapsed > 3*time.Second {
				t.Fatalf("hook ran for %s", elapsed)
			}
			if !strings.Contains(result.Veto, "timed out") {
				t.Fatalf("result = %+v", result)
			}
			// The next run starts from a clean VM.
			engine = newFixture().mustLoad(t, `on("session.removing", function() end, {mode = "blocking"})`)
			if result := fire(engine, lifecycle.SessionRemoving, subject()); result.Veto != "" {
				t.Fatalf("after timeout: %+v", result)
			}
		})
	}
}

func TestAHookWaitingOnACommandIsCutOffAtItsTimeout(t *testing.T) {
	f := newFixture()
	f.runner.replies["sleep 60"] = reply{block: make(chan struct{})}
	engine := f.mustLoad(t, `
		on("session.removing", function()
			run_command("local", {"sleep", "60"}, {timeout = 30})
		end, {mode = "blocking", timeout = 0.1, on_error = "cancel"})`)
	started := time.Now()
	result := fire(engine, lifecycle.SessionRemoving, subject())
	if elapsed := time.Since(started); elapsed > 3*time.Second {
		t.Fatalf("hook ran for %s", elapsed)
	}
	if !strings.Contains(result.Veto, "timed out") {
		t.Fatalf("result = %+v", result)
	}
}

func TestACommandTimeoutShorterThanTheHookIsReportedToTheHook(t *testing.T) {
	f := newFixture()
	f.runner.replies["sleep 60"] = reply{block: make(chan struct{})}
	engine := f.mustLoad(t, `
		on("session.removing", function()
			local result, message, kind = run_command("local", {"sleep", "60"}, {timeout = 0.1})
			if not result then return false, kind .. ": " .. message end
		end, {mode = "blocking", timeout = 30})`)
	result := fire(engine, lifecycle.SessionRemoving, subject())
	if !strings.HasPrefix(result.Veto, "timeout: timed out after") {
		t.Fatalf("result = %+v", result)
	}
}

func TestRunCommandReturnsTheResultOfACommandThatRan(t *testing.T) {
	f := newFixture()
	f.runner.replies["echo hi"] = reply{out: "hi\n"}
	f.runner.replies["false"] = reply{err: &command.ExitError{Code: 3, Stderr: "no good", Err: errors.New("exit status 3")}}
	engine := f.mustLoad(t, `
		on("session.removing", function()
			local ok = run_command("local", {"echo", "hi"})
			if ok.code ~= 0 or ok.stdout ~= "hi\n" then return false, "ok result" end
			local failed = run_command("local", {"false"})
			if failed.code ~= 3 or failed.stderr ~= "no good" then return false, "failed result " .. failed.code end
		end, {mode = "blocking"})`)
	if result := fire(engine, lifecycle.SessionRemoving, subject()); result.Veto != "" || len(result.Warnings) != 0 {
		t.Fatalf("result = %+v", result)
	}
}

func TestRunCommandReportsACommandThatDidNotRunWithAKind(t *testing.T) {
	f := newFixture()
	f.runner.replies["gone"] = reply{err: command.ErrUnreachable}
	engine := f.mustLoad(t, `
		on("session.removing", function()
			local _, _, kind = run_command("local", {"gone"})
			if kind ~= "unreachable" then return false, "kind " .. tostring(kind) end
			local _, message, other = run_command("nowhere", {"true"})
			if other ~= "error" or not message:find("nowhere", 1, true) then return false, "unknown host: " .. tostring(message) end
		end, {mode = "blocking"})`)
	if result := fire(engine, lifecycle.SessionRemoving, subject()); result.Veto != "" {
		t.Fatalf("result = %+v", result)
	}
}

func TestRunCommandRejectsABadArgumentList(t *testing.T) {
	for name, call := range map[string]string{
		"a shell string": `run_command("local", "ls -la")`,
		"no words":       `run_command("local", {})`,
		"a non-string":   `run_command("local", {"ls", 7})`,
		"a bad timeout":  `run_command("local", {"ls"}, {timeout = "soon"})`,
	} {
		t.Run(name, func(t *testing.T) {
			engine := newFixture().mustLoad(t, `on("session.removing", function() `+call+` end, {mode = "blocking"})`)
			result := fire(engine, lifecycle.SessionRemoving, subject())
			if len(result.Warnings) != 1 || !strings.Contains(result.Warnings[0], "init.lua:1") {
				t.Fatalf("result = %+v", result)
			}
		})
	}
}

func TestAsyncHooksRunInTheBackgroundAndCloseWaitsForThem(t *testing.T) {
	f := newFixture()
	release := make(chan struct{})
	f.runner.replies["notify feature"] = reply{block: release}
	engine := f.mustLoad(t, `on("session.removed", function(ev) run_command(ev.host, {"notify", ev.session.name}) end)`)
	started := time.Now()
	if result := fire(engine, lifecycle.SessionRemoved, subject()); result.Veto != "" || len(result.Warnings) != 0 {
		t.Fatalf("result = %+v", result)
	}
	if time.Since(started) > time.Second {
		t.Fatal("Removed waited for an async hook")
	}
	if !engine.Close(50 * time.Millisecond) {
		t.Fatal("Close() reported nothing left while the hook was blocked")
	}
	close(release)
	if engine.Close(5 * time.Second) {
		t.Fatal("Close() gave up on a finished hook")
	}
	if calls := f.runner.called(); len(calls) != 1 || calls[0] != "notify feature" {
		t.Fatalf("calls = %v", calls)
	}
}

func TestAFalseFromANonCancellableEventWarns(t *testing.T) {
	engine := newFixture().mustLoad(t, `on("session.removed", function() return false, "too late" end, {mode = "blocking"})`)
	result := fire(engine, lifecycle.SessionRemoved, subject())
	if result.Veto != "" || len(result.Warnings) != 1 || !strings.Contains(result.Warnings[0], "already happened") {
		t.Fatalf("result = %+v", result)
	}
}

func TestConcurrentHooksEachGetTheirOwnVM(t *testing.T) {
	f := newFixture()
	f.runner.replies["wait"] = reply{block: make(chan struct{})}
	started := make(chan struct{}, 2)
	engine := f.mustLoad(t, `
		on("session.removing", function(ev)
			run_command("local", {"mark", ev.session.name})
			run_command("local", {"wait"}, {timeout = 0.3})
		end, {mode = "blocking"})`)
	f.runner.replies["mark a"] = reply{}
	f.runner.replies["mark b"] = reply{}
	var wg sync.WaitGroup
	began := time.Now()
	for _, name := range []string{"a", "b"} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			started <- struct{}{}
			e := subject()
			e.Name = name
			fire(engine, lifecycle.SessionRemoving, e)
		}()
	}
	wg.Wait()
	// Serialized, the two 0.3s waits would take at least 0.6s.
	if elapsed := time.Since(began); elapsed >= 550*time.Millisecond {
		t.Fatalf("hooks ran one after the other: %s", elapsed)
	}
}

func TestPrintWritesToTheLog(t *testing.T) {
	f := newFixture()
	f.mustLoad(t, `print("loaded", 1)`)
	if !strings.Contains(f.logs.String(), "config.print") || !strings.Contains(f.logs.String(), "loaded") {
		t.Fatalf("log = %q", f.logs.String())
	}
}

func TestListingAnswersForEverySessionInOrderWithOneVM(t *testing.T) {
	engine := newFixture().mustLoad(t, `on("session.listing", function(ev) return ev.session.name:sub(1, 1) ~= "_" end)`)
	got, _ := listed(engine, snapshot.Session{Name: "a"}, snapshot.Session{Name: "_b"}, snapshot.Session{Name: "c"}, snapshot.Session{Name: "_d"})
	if want := []bool{true, false, true, false}; !reflect.DeepEqual(got, want) {
		t.Fatalf("listed() = %v, want %v", got, want)
	}
	if len(engine.idle) != 1 {
		t.Fatalf("pool holds %d VMs after one pass, want 1", len(engine.idle))
	}
}

func TestASlowListingHookIsBoundedAcrossTheWholePass(t *testing.T) {
	engine := newFixture().mustLoad(t, `on("session.listing", function() while true do end end)`)
	sessions := make([]snapshot.Session, 40)
	for index := range sessions {
		sessions[index] = snapshot.Session{Name: fmt.Sprintf("s%d", index)}
	}
	started := time.Now()
	shown, warnings := listed(engine, sessions...)
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("pass took %s; 40 sessions at the per-call limit would take 10s", elapsed)
	}
	for index, show := range shown {
		if !show {
			t.Fatalf("session %d was hidden by a failing hook", index)
		}
	}
	if len(warnings) == 0 {
		t.Fatal("the cut-short pass gave no warning")
	}
}

func TestAHookThatCannotBeLoadedCancelsWhenItAskedToCancelOnError(t *testing.T) {
	engine := newFixture().mustLoad(t, `
		on("session.removing", function() end, {mode = "blocking", on_error = "cancel"})`)
	// The first VM loaded; make every later load fail, as a busy pool might.
	engine.idle = nil
	engine.source = "error('load failed')"
	result := fire(engine, lifecycle.SessionRemoving, subject())
	if !strings.Contains(result.Veto, "hooks did not run") || !strings.Contains(result.Veto, "load failed") {
		t.Fatalf("result = %+v", result)
	}

	lenient := newFixture().mustLoad(t, `on("session.removing", function() end, {mode = "blocking"})`)
	lenient.idle = nil
	lenient.source = "error('load failed')"
	result = fire(lenient, lifecycle.SessionRemoving, subject())
	if result.Veto != "" || len(result.Warnings) != 1 {
		t.Fatalf("a hook that did not ask to cancel should proceed with a warning: %+v", result)
	}
}

func TestHookTextCarriesNoTerminalControlSequences(t *testing.T) {
	engine := newFixture().mustLoad(t, `
		on("session.removing", function() return false, "bad \27[31mred\27[0m\n" end, {mode = "blocking"})`)
	result := fire(engine, lifecycle.SessionRemoving, subject())
	if result.Veto != "bad [31mred[0m" {
		t.Fatalf("cancel = %q", result.Veto)
	}
	failing := newFixture().mustLoad(t, `on("session.removing", function() error("\27[2Jwiped") end, {mode = "blocking"})`)
	result = fire(failing, lifecycle.SessionRemoving, subject())
	if len(result.Warnings) != 1 || strings.ContainsRune(result.Warnings[0], 0x1b) || !strings.Contains(result.Warnings[0], "wiped") {
		t.Fatalf("warnings = %q", result.Warnings)
	}
}

func TestCreationEventsAreKnownAndOnlyCreatingCancels(t *testing.T) {
	engine := newFixture().mustLoad(t, `
		on("session.creating", function(ev)
			if ev.event ~= "session.creating" or ev.session.name ~= "feature" or ev.session.id ~= "" or #ev.paths ~= 0 then return false, "bad event" end
			return false, "no new sessions today"
		end, {mode = "blocking"})
		on("session.created", function() return false, "too late" end, {mode = "blocking"})`)
	creating := lifecycle.Subject{Host: host.Local, Name: "feature"}
	if result := fire(engine, lifecycle.SessionCreating, creating); result.Veto != "no new sessions today" {
		t.Fatalf("creating = %+v", result)
	}
	created := lifecycle.Subject{Host: host.Local, ID: "$9", Name: "feature"}
	result := fire(engine, lifecycle.SessionCreated, created)
	if result.Veto != "" || len(result.Warnings) != 1 || !strings.Contains(result.Warnings[0], "already happened") {
		t.Fatalf("created = %+v", result)
	}
}

func TestAnUnknownEventNamesEveryLifecycleEvent(t *testing.T) {
	_, err := (&Engine{deps: Deps{Events: testEvents}}).hookSpec("session.exploded", nil)
	var unknown *UnknownEventError
	if !errors.As(err, &unknown) {
		t.Fatalf("err=%v", err)
	}
	for _, name := range []string{"session.creating", "session.created", "session.removing", "session.removed", "session.listing"} {
		if !slices.Contains(unknown.Known, name) {
			t.Fatalf("known events %v leave out %s", unknown.Known, name)
		}
	}
}

func TestADenialWhoseReasonIsOnlyControlCharactersStillDenies(t *testing.T) {
	// Printable removes control characters, so these reasons end up empty or
	// reduced; none may turn a denial into permission.
	for name, reason := range map[string]string{
		"newline":          `"\n"`,
		"escape only":      `"\27\27"`,
		"escape sequence":  `"\27[0m"`,
		"newline and text": `"\nno\n"`,
	} {
		t.Run(name, func(t *testing.T) {
			engine := newFixture().mustLoad(t, `
				on("session.removing", function() return false, `+reason+` end, {mode = "blocking"})
				on("session.created", function() return false, `+reason+` end, {mode = "blocking"})`)

			result := fire(engine, lifecycle.SessionRemoving, subject())
			if result.Veto == "" {
				t.Fatalf("the removal went ahead after a hook denied it: %+v", result)
			}
			if strings.ContainsRune(result.Veto, 0x1b) || strings.ContainsRune(result.Veto, '\n') {
				t.Fatalf("cancel = %q still carries control characters", result.Veto)
			}

			// An event that cannot be cancelled only warns, whatever the text.
			created := fire(engine, lifecycle.SessionCreated, subject())
			if created.Veto != "" || len(created.Warnings) != 1 || !strings.Contains(created.Warnings[0], "already happened") {
				t.Fatalf("created = %+v", created)
			}
		})
	}
}

func TestAControlOnlyDenialReasonFallsBackToTheDefaultText(t *testing.T) {
	engine := newFixture().mustLoad(t, `on("session.removing", function() return false, "\n" end, {mode = "blocking"})`)
	if result := fire(engine, lifecycle.SessionRemoving, subject()); result.Veto != "a hook cancelled it" {
		t.Fatalf("cancel = %q", result.Veto)
	}
}

func TestInitLuaSetsTheCategoriesList(t *testing.T) {
	engine := newFixture().mustLoad(t, `categories = { "Active", "PR", "Parked" }`)
	if names, ok := category.Setting.Get(engine); !ok || strings.Join(names, ",") != "Active,PR,Parked" {
		t.Fatalf("categories=%q", names)
	}
	if names, ok := category.Setting.Get(newFixture().mustLoad(t, `print("no list")`)); ok {
		t.Fatalf("categories=%q", names)
	}
	for _, bad := range []string{`categories = "Active"`, `categories = { "A,B" }`, `categories = { "A", "a" }`, `categories = { 3 }`} {
		if _, err := newFixture().load(t, bad); !settingFailed(err, ".categories") {
			t.Fatalf("%s: err=%v", bad, err)
		}
	}
}

func TestSettingsAreDecodedFromLuaTablesWhenInitLuaLoads(t *testing.T) {
	engine := newFixture().mustLoad(t, `
		hosts = { supermicro = "nick@supermicro", omarchylab = { ssh = "nick@omarchylab.local", attach = "mosh" } }`)
	configs, _ := host.Setting.Get(engine)
	if len(configs) != 2 || configs[0].Name != "omarchylab" || configs[0].Attach != host.AttachMosh {
		t.Fatalf("hosts=%+v", configs)
	}
	for bad, want := range map[string]string{
		`hosts = { [1] = "x", y = "z" }`:           ".hosts",
		`hosts = { a = print }`:                    ".hosts",
		`hosts = { a = { ssh = "x", [2] = "y" } }`: ".hosts",
	} {
		if _, err := newFixture().load(t, bad); !settingFailed(err, want) {
			t.Errorf("%s: err=%v, want a failure at %s", bad, err, want)
		}
	}
}

func TestASettingErrorNamesItsFullPath(t *testing.T) {
	_, err := newFixture().load(t, `hosts = { omarchylab = { ssh = "nick@omarchylab.local", attach = "telnet" } }`)
	if err == nil || err.Error() != `hosts.omarchylab.attach: must be "ssh" or "mosh"` {
		t.Fatalf("err=%v", err)
	}
	_, err = newFixture().load(t, `categories = { "A", 2 }`)
	if err == nil || err.Error() != "categories[2]: want a string, not a number" {
		t.Fatalf("err=%v", err)
	}
}

func TestASupplyHookCanHandOverItsOwnResultOrCancel(t *testing.T) {
	f := newFixture()
	engine := f.mustLoad(t, `
		on("worktree.creating", function(ev) if ev.line == "skip" then return nil end end)
		on("worktree.creating", function(ev)
			if ev.line == "no" then return false, "not this one" end
			if ev.line ~= "skip" then return ev.repo_root .. "__made/" .. ev.line end
		end)
		on("worktree.creating", function() run_command("local", {"never"}) end)`)
	made := worktrees.CreatingEvent.Fire(engine, worktrees.Subject{RepoRoot: "/r", Line: "feat"})[0]
	if made.Supplied != "/r__made/feat" || made.Veto != "" {
		t.Fatalf("made=%+v", made)
	}
	if no := worktrees.CreatingEvent.Fire(engine, worktrees.Subject{RepoRoot: "/r", Line: "no"})[0]; no.Veto != "not this one" || no.Supplied != "" {
		t.Fatalf("no=%+v", no)
	}
	if calls := f.runner.called(); len(calls) != 0 {
		t.Fatalf("a hook after the one that supplied ran: %v", calls)
	}
	// A string returned for a moment that reads no answer means nothing.
	listing := f.mustLoad(t, `on("session.removing", function() return "ignored" end, {mode = "blocking"})`)
	if result := fire(listing, lifecycle.SessionRemoving, subject()); result.Veto != "" || result.Supplied != "" {
		t.Fatalf("result=%+v", result)
	}
}

// settingFailed reports whether err is a Setting's value failing at path,
// or within it.
func settingFailed(err error, path string) bool {
	var decodeErr *hook.DecodeError
	if !errors.As(err, &decodeErr) {
		return false
	}
	at := decodeErr.Path
	return at == path || strings.HasPrefix(at, path+".") || strings.HasPrefix(at, path+"[")
}

func TestACallbackIsATableOrAFunctionOfItsEvent(t *testing.T) {
	callback := hook.NewCallback[struct{}, struct{}]("prepare_layout")
	engine := newFixture().mustLoad(t, `prepare_layout = function(ev) return { panes = { { command = ev.repo.name } }, wide = ev.agent.prompt } end`)
	answer, ok, err := engine.Call(callback, hook.Table{"repo": hook.Table{"name": "app"}, "agent": hook.Table{"prompt": true}})
	want := map[string]hook.Value{"panes": []hook.Value{map[string]hook.Value{"command": "app"}}, "wide": true}
	if err != nil || !ok || !reflect.DeepEqual(answer, want) {
		t.Fatalf("answer=%#v ok=%v err=%v", answer, ok, err)
	}
	if _, ok, err := newFixture().mustLoad(t, `prepare_layout = function() return nil end`).Call(callback, hook.Table{}); ok || err != nil {
		t.Fatalf("nil: ok=%v err=%v", ok, err)
	}
	if answer, ok, _ := newFixture().mustLoad(t, `prepare_layout = { panes = {} }`).Call(callback, hook.Table{}); !ok || answer == nil {
		t.Fatal("a table is its own answer")
	}
	if _, _, err := newFixture().mustLoad(t, `prepare_layout = 3`).Call(callback, hook.Table{}); err == nil {
		t.Fatal("a number answered")
	}
	if _, ok, err := newFixture().mustLoad(t, `x = 1`).Call(callback, hook.Table{}); ok || err != nil {
		t.Fatalf("unset: ok=%v err=%v", ok, err)
	}
}
