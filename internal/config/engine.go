// Package config evaluates the user's init.lua. The file registers hooks with
// on() for the Events the rest of muxsy declares, and assigns Settings; the
// Engine runs the hooks and decodes the Settings, knowing none by name, and
// the rest of muxsy never sees Lua.
//
// gopher-lua is a VM, not a sandbox, so the Engine opens only the base, string,
// table and math libraries, removes the base functions that load code, and
// bounds every run with a context deadline the VM checks on every instruction.
// A VM is not safe for concurrent use, and Removals run concurrently, so the
// Engine keeps a pool of VMs that each evaluated the same file.
package config

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"os"
	"slices"
	"strings"
	"sync"
	"time"

	lua "github.com/yuin/gopher-lua"

	"github.com/napisani/muxsy/internal/command"
	"github.com/napisani/muxsy/internal/hook"
	"github.com/napisani/muxsy/internal/host"
	"github.com/napisani/muxsy/internal/luavm"
	"github.com/napisani/muxsy/internal/snapshot"
)

const (
	// chunkName is short on purpose: errors quote it, and a full path would
	// bury the line number in the footer.
	chunkName = "init.lua"
)

// hookSpec is one on() registration.
type hookSpec struct {
	event         string
	blocking      bool
	timeout       time.Duration
	cancelOnError bool
}

// Deps is what the Lua API reaches outside the VM with, and the Events and
// Settings init.lua may use.
type Deps struct {
	Host host.Name
	// Runner finds the command runner of a Host by name.
	Runner   func(host.Name) (command.Runner, error)
	Logger   *slog.Logger
	Events   []hook.Spec
	Settings []hook.Decoder
}

// Engine runs one init.lua. A nil *Engine is not usable; Load returns nil
// only together with the reason.
type Engine struct {
	path   string
	source string
	deps   Deps
	specs  []hookSpec
	// settings are the decoded values of the Settings init.lua assigned.
	settings map[string]hook.Value

	mu    sync.Mutex
	idle  []*vm
	async sync.WaitGroup
}

// Load evaluates the file at path. A missing file is no configuration and
// returns nil, nil; any other failure returns an error.
func Load(path string, deps Deps) (*Engine, error) {
	source, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return evaluate(path, string(source), deps)
}

func evaluate(path, source string, deps Deps) (*Engine, error) {
	engine := &Engine{path: path, source: source, deps: deps}
	first, err := newVM(engine)
	if err != nil {
		return nil, err
	}
	engine.specs = first.specs
	if engine.settings, err = first.settings(deps.Settings); err != nil {
		first.l.Close()
		return nil, err
	}
	engine.idle = []*vm{first}
	return engine, nil
}

func (e *Engine) acquire() (*vm, error) {
	e.mu.Lock()
	if n := len(e.idle); n > 0 {
		v := e.idle[n-1]
		e.idle = e.idle[:n-1]
		e.mu.Unlock()
		return v, nil
	}
	e.mu.Unlock()
	v, err := newVM(e)
	if err != nil {
		return nil, err
	}
	if len(v.specs) != len(e.specs) {
		return nil, fmt.Errorf("%s registered %d hooks now and %d at startup; init.lua must register the same hooks every time", e.path, len(v.specs), len(e.specs))
	}
	return v, nil
}

// release returns a VM to the pool. A VM whose run was cut short may hold
// half-finished state, so it is dropped.
func (e *Engine) release(v *vm, healthy bool) {
	if !healthy {
		v.l.Close()
		return
	}
	e.mu.Lock()
	e.idle = append(e.idle, v)
	e.mu.Unlock()
}

// Setting is the decoded value of the Setting name, and whether init.lua
// assigned it.
func (e *Engine) Setting(name string) (hook.Value, bool) {
	value, ok := e.settings[name]
	return value, ok
}

// Fire runs the hooks registered for spec once per payload: the blocking ones
// in registration order on one VM, stopping at the first veto, then the async
// ones in the background. spec.Budget bounds the blocking hooks across every
// payload; payloads it leaves unanswered are not vetoed.
func (e *Engine) Fire(spec hook.Spec, payloads []hook.Table) []hook.Result {
	results := make([]hook.Result, len(payloads))
	var blocking, async []int
	for index, registered := range e.specs {
		switch {
		case registered.event != spec.Name:
		case registered.blocking:
			blocking = append(blocking, index)
		default:
			async = append(async, index)
		}
	}
	if len(blocking) > 0 && len(payloads) > 0 {
		v, err := e.acquire()
		if err != nil {
			for index := range results {
				results[index] = e.acquireFailed(spec, blocking, err)
			}
			return results
		}
		budget, stop := context.Background(), func() {}
		if spec.Budget > 0 {
			budget, stop = context.WithTimeout(budget, spec.Budget)
		}
		healthy := true
		for at, payload := range payloads {
			if budget.Err() != nil {
				results[at].Warnings = append(results[at].Warnings, fmt.Sprintf("%s hooks ran out of time; %d left unanswered", spec.Name, len(payloads)-at))
				break
			}
			for _, index := range blocking {
				veto, supplied, warning, ok := e.runHook(budget, v, index, spec, payload)
				if warning != "" {
					results[at].Warnings = append(results[at].Warnings, warning)
				}
				healthy = healthy && ok
				if veto != "" || supplied != "" {
					results[at].Veto, results[at].Supplied = veto, supplied
					break
				}
			}
			// A run cut short may leave the VM half-finished, so the hooks of
			// later payloads do not run on it.
			if left := len(payloads) - at - 1; !healthy {
				if left > 0 {
					results[at].Warnings = append(results[at].Warnings, fmt.Sprintf("%s hooks stopped; %d left unanswered", spec.Name, left))
				}
				break
			}
		}
		stop()
		e.release(v, healthy)
	}
	for at, payload := range payloads {
		if results[at].Veto != "" {
			continue
		}
		for _, index := range async {
			e.async.Add(1)
			go func() {
				defer e.async.Done()
				v, err := e.acquire()
				if err != nil {
					e.deps.Logger.Warn("config.hook", "event", spec.Name, "err", err.Error())
					return
				}
				_, _, warning, ok := e.runHook(context.Background(), v, index, spec, payload)
				e.release(v, ok)
				if warning != "" {
					e.deps.Logger.Warn("config.hook", "event", spec.Name, "err", warning)
				}
			}()
		}
	}
	return results
}

// acquireFailed is the result when no VM could run the blocking hooks. A hook
// that asked to veto on error must not be skipped silently, so the moment it
// guards is vetoed instead of going on unchecked.
func (e *Engine) acquireFailed(spec hook.Spec, blocking []int, err error) hook.Result {
	warning := snapshot.Printable(fmt.Sprintf("%s hooks did not run: %v", spec.Name, err))
	result := hook.Result{Warnings: []string{warning}}
	for _, index := range blocking {
		if e.specs[index].cancelOnError {
			result.Veto = warning
			break
		}
	}
	return result
}

// runHook returns the hook's veto, what it supplied, a warning for a hook
// that failed, and whether the VM is still fit for reuse.
func (e *Engine) runHook(parent context.Context, v *vm, index int, spec hook.Spec, payload hook.Table) (veto, supplied, warning string, healthy bool) {
	registered := v.specs[index]
	ctx, stop := context.WithTimeout(parent, registered.timeout)
	defer stop()
	vetoed, reason, returned, err := v.runHook(ctx, index, spec.Name, payload)
	// Hook text can quote another Host's output, so it must not carry terminal
	// escape sequences to the footer or the invoking terminal.
	reason = snapshot.Printable(reason)
	// An empty veto means "go on", so a reason that was only control
	// characters must not leave a veto with no text.
	if vetoed && reason == "" {
		reason = "a hook cancelled it"
	}
	if err != nil {
		warning = snapshot.Printable(fmt.Sprintf("%s hook: %v", spec.Name, err))
		if registered.cancelOnError {
			veto = warning
		}
		return veto, "", warning, false
	}
	if vetoed {
		if spec.Answer == hook.Veto || spec.Answer == hook.Supply {
			return reason, "", "", true
		}
		return "", "", fmt.Sprintf("%s hook returned false, but %s reports a moment that has already happened", spec.Name, spec.Name), true
	}
	if returned != "" && spec.Answer == hook.Supply {
		return "", returned, "", true
	}
	return "", "", "", true
}

// Close waits up to grace for async hooks still running, so a short-lived
// picker does not abandon them. It reports whether any were left running.
func (e *Engine) Close(grace time.Duration) (abandoned bool) {
	done := make(chan struct{})
	go func() {
		e.async.Wait()
		close(done)
	}()
	select {
	case <-done:
		return false
	case <-time.After(grace):
		return true
	}
}

// vm is one gopher-lua state that evaluated init.lua.
type vm struct {
	engine *Engine
	l      *lua.LState
	specs  []hookSpec
	// fns[i] is the Lua function of specs[i].
	fns []*lua.LFunction
	// ctx bounds the call running now, including the commands it starts.
	ctx context.Context
	// loading is true while init.lua runs, when commands are not allowed: a
	// config that ran them would run them again in every pooled VM.
	loading bool
}

func newVM(engine *Engine) (*vm, error) {
	l := luavm.Open()
	v := &vm{engine: engine, l: l}
	l.SetGlobal("muxsy_host", lua.LString(engine.deps.Host))
	l.SetGlobal("empty_array", l.NewFunction(emptyArray))
	l.SetGlobal("on", l.NewFunction(v.on))
	l.SetGlobal("run_command", l.NewFunction(v.runCommand))
	l.SetGlobal("print", l.NewFunction(v.print))

	chunk, err := l.Load(strings.NewReader(engine.source), chunkName)
	if err != nil {
		l.Close()
		return nil, luavm.Error(context.Background(), err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), luavm.LoadTimeout)
	defer cancel()
	v.loading = true
	_, err = v.call(ctx, chunk, 0)
	v.loading = false
	if err != nil {
		l.Close()
		return nil, err
	}
	return v, nil
}

func emptyArray(l *lua.LState) int {
	if l.GetTop() != 0 {
		l.ArgError(1, "empty_array() takes no arguments")
	}
	data := l.NewUserData()
	data.Value = hook.EmptyJSONArray{}
	l.Push(data)
	return 1
}

// settings decodes every declared Setting init.lua assigned.
func (v *vm) settings(declared []hook.Decoder) (map[string]hook.Value, error) {
	values := make(map[string]hook.Value)
	for _, setting := range declared {
		name := setting.SettingName()
		value := v.l.GetGlobal(name)
		if value == lua.LNil {
			continue
		}
		plain, err := luavm.Value(value)
		if err == nil {
			values[name], err = setting.DecodeValue(plain)
		}
		if err != nil {
			return nil, hook.Under(name, err)
		}
	}
	return values, nil
}

// call runs fn with args and returns its nret results, giving up at ctx's
// deadline.
func (v *vm) call(ctx context.Context, fn *lua.LFunction, nret int, args ...lua.LValue) ([]lua.LValue, error) {
	previous := v.ctx
	v.ctx = ctx
	defer func() { v.ctx = previous }()
	return luavm.Call(ctx, v.l, fn, nret, args...)
}

// runHook calls a hook: an explicit false vetoes, with an optional reason,
// and a string is returned, for a Supply event to use. A hook that falls off
// its end or returns true lets the moment go on.
func (v *vm) runHook(ctx context.Context, index int, name string, payload hook.Table) (vetoed bool, reason, returned string, err error) {
	ev := v.table(payload)
	ev.RawSetString("event", lua.LString(name))
	results, err := v.call(ctx, v.fns[index], 2, ev)
	if err != nil {
		return false, "", "", err
	}
	if text, ok := results[0].(lua.LString); ok {
		return false, "", string(text), nil
	}
	if results[0] != lua.LFalse {
		return false, "", "", nil
	}
	if text, ok := results[1].(lua.LString); ok && text != "" {
		return true, string(text), "", nil
	}
	return true, "a hook cancelled it", "", nil
}

// table is payload as a Lua table.
func (v *vm) table(payload hook.Table) *lua.LTable {
	return luavm.Table(v.l, payload)
}

// Call answers callback: init.lua's global of that name is the answer, or a
// function of ev that returns it.
func (e *Engine) Call(callback hook.Callback, ev hook.Table) (hook.Value, bool, error) {
	v, err := e.acquire()
	if err != nil {
		return nil, false, err
	}
	answer, ok, err := luavm.Answer(v.l, v.l.GetGlobal(callback.Name), callback.Name, ev)
	e.release(v, err == nil)
	return answer, ok, err
}

// ErrNoFunction is a path among init.lua's globals that holds no function.
var ErrNoFunction = errors.New("init.lua has no function there")

// CallFunction calls the function at path among init.lua's globals, such as
// automations["fix-ci"].run, in one of its states, with the arguments args
// makes in that state. ctx bounds the call and the commands it runs.
func (e *Engine) CallFunction(ctx context.Context, path []string, args func(*lua.LState) []lua.LValue) error {
	v, err := e.acquire()
	if err != nil {
		return err
	}
	value := v.l.GetGlobal(path[0])
	for _, key := range path[1:] {
		table, ok := value.(*lua.LTable)
		if !ok {
			e.release(v, true)
			return fmt.Errorf("%s: %w", strings.Join(path, "."), ErrNoFunction)
		}
		value = table.RawGetString(key)
	}
	fn, ok := value.(*lua.LFunction)
	if !ok {
		e.release(v, true)
		return fmt.Errorf("%s: %w", strings.Join(path, "."), ErrNoFunction)
	}
	_, err = v.call(ctx, fn, 0, args(v.l)...)
	// A call cut short may leave the state half-changed.
	e.release(v, err == nil)
	return err
}

// on is the Lua function on(event, fn, options). Hooks of an event that reads
// answers always block, since one in the background could not answer in time.
func (v *vm) on(l *lua.LState) int {
	name := l.CheckString(1)
	fn := l.CheckFunction(2)
	options := make(map[string]lua.LValue)
	if table := l.OptTable(3, nil); table != nil {
		table.ForEach(func(key, value lua.LValue) { options[key.String()] = value })
	}
	spec, err := v.engine.hookSpec(name, options)
	if err != nil {
		l.RaiseError("%s", err)
	}
	v.specs = append(v.specs, spec)
	v.fns = append(v.fns, fn)
	return 0
}

// What on() refuses for an event init.lua names, after its name.
var (
	ErrAnswersBlock    = errors.New("reads its hooks' answers, so its hooks cannot be async")
	ErrAlreadyHappened = errors.New("reports a moment that has already happened, so on_error does not apply")
)

// UnknownEventError is on() naming an event muxsy has not, with the ones
// it has.
type UnknownEventError struct {
	Name  string
	Known []string
}

func (e *UnknownEventError) Error() string {
	return fmt.Sprintf("unknown event %q; known events: %s", e.Name, strings.Join(e.Known, ", "))
}

// hookSpec is the hook on(name, fn, options) registers.
func (e *Engine) hookSpec(name string, options map[string]lua.LValue) (hookSpec, error) {
	index := slices.IndexFunc(e.deps.Events, func(event hook.Spec) bool { return event.Name == name })
	if index < 0 {
		known := make([]string, 0, len(e.deps.Events))
		for _, event := range e.deps.Events {
			known = append(known, event.Name)
		}
		slices.Sort(known)
		return hookSpec{}, &UnknownEventError{Name: name, Known: known}
	}
	event := e.deps.Events[index]
	answers := event.Answer != hook.None
	spec := hookSpec{event: name, timeout: event.Timeout, blocking: answers}
	// Sorted, so the first error is the same every load.
	for _, key := range slices.Sorted(maps.Keys(options)) {
		value := options[key]
		text, _ := value.(lua.LString)
		switch key {
		case "mode":
			switch {
			case text == "blocking":
				spec.blocking = true
			case text == "async" && answers:
				return hookSpec{}, fmt.Errorf("on: %s %w", name, ErrAnswersBlock)
			case text == "async":
			default:
				return hookSpec{}, fmt.Errorf("on: mode must be \"async\" or \"blocking\", got %s", value)
			}
		case "timeout":
			seconds, ok := value.(lua.LNumber)
			if !ok || seconds <= 0 {
				return hookSpec{}, errors.New("on: timeout must be a positive number of seconds")
			}
			spec.timeout = time.Duration(float64(seconds) * float64(time.Second))
		case "on_error":
			if !answers {
				return hookSpec{}, fmt.Errorf("on: %s %w", name, ErrAlreadyHappened)
			}
			switch text {
			case "proceed":
			case "cancel":
				spec.cancelOnError = true
			default:
				return hookSpec{}, fmt.Errorf("on: on_error must be \"proceed\" or \"cancel\", got %s", value)
			}
		default:
			return hookSpec{}, fmt.Errorf("on: unknown option %q", key)
		}
	}
	return spec, nil
}

// runCommand is run_command(host, argv, options) for hooks and callbacks.
func (v *vm) runCommand(l *lua.LState) int {
	if v.loading {
		l.RaiseError("run_command cannot run while init.lua loads; call it from a hook")
	}
	return luavm.RunCommand(v.ctx, l, "run_command", v.engine.deps.Runner)
}

// print goes to the log: stdout belongs to the terminal UI.
func (v *vm) print(l *lua.LState) int {
	words := make([]string, 0, l.GetTop())
	for index := 1; index <= l.GetTop(); index++ {
		words = append(words, l.ToStringMeta(l.Get(index)).String())
	}
	v.engine.deps.Logger.Info("config.print", "text", strings.Join(words, "\t"))
	return 0
}

var (
	_ hook.Runner   = (*Engine)(nil)
	_ hook.Settings = (*Engine)(nil)
	_ hook.Caller   = (*Engine)(nil)
)
