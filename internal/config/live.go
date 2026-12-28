package config

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/fsnotify/fsnotify"
	lua "github.com/yuin/gopher-lua"

	"github.com/napisani/muxsy/internal/hook"
	"github.com/napisani/muxsy/internal/snapshot"
)

// Live is the init.lua a long-running daemon runs. It loads the file again
// when it changes, and keeps the last Engine that loaded when a change fails.
// Each call uses the Engine current when it starts, so a hook running during
// a reload finishes on the Engine it began on.
type Live struct {
	path   string
	deps   Deps
	engine atomic.Pointer[Engine]

	apply   sync.Mutex
	mu      sync.Mutex
	source  string
	present bool
	problem string
}

// NewLive loads path, recording any failure as the Problem.
func NewLive(path string, deps Deps) *Live {
	live := &Live{path: path, deps: deps}
	live.Reload()
	return live
}

// Reload loads the file again if it changed since the last load, and reports
// whether it did.
func (l *Live) Reload() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	data, err := os.ReadFile(l.path)
	present := !errors.Is(err, os.ErrNotExist)
	if !present {
		err = nil
	}
	source := string(data)
	if err == nil && l.problem == "" && l.present == present && l.source == source {
		return false
	}
	var engine *Engine
	if err == nil && present {
		engine, err = evaluate(l.path, source, l.deps)
	}
	if err != nil {
		problem := snapshot.Printable(fmt.Sprintf("init.lua: %v", err))
		if l.engine.Load() != nil {
			problem += "; the last config that loaded is still in use"
		}
		// A file retried every check would otherwise log the same failure each time.
		if problem == l.problem {
			return false
		}
		l.deps.Logger.Warn("config.reload", "path", l.path, "err", err.Error())
		l.problem = problem
		return true
	}
	l.source, l.present = source, present
	l.engine.Store(engine)
	l.problem = ""
	l.deps.Logger.Info("config.reload", "path", l.path, "configured", engine != nil)
	return true
}

// Apply serializes explicit reloads with the watcher's dependent updates.
// The callback may itself read settings and Problem.
func (l *Live) Apply(reloaded func()) error {
	l.apply.Lock()
	defer l.apply.Unlock()
	if l.Reload() {
		reloaded()
	}
	if problem := l.Problem(); problem != "" {
		return errors.New(problem)
	}
	return nil
}

// Validate checks the file on disk without publishing the candidate.
func (l *Live) Validate() error {
	_, err := Load(l.path, l.deps)
	return err
}

// Watch follows both the link and its target. Editors replace files by rename,
// so notifications must come from their parent directories.
func (l *Live) Watch(ctx context.Context, interval time.Duration, reloaded func()) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	var events <-chan fsnotify.Event
	var failures <-chan error
	watcher, err := fsnotify.NewWatcher()
	if err != nil {
		l.deps.Logger.Warn("config.watch", "err", err)
	} else {
		defer watcher.Close()
		events, failures = watcher.Events, watcher.Errors
	}
	path := filepath.Clean(l.path)
	target := path
	watch := func() {
		if watcher == nil || l.path == "" {
			return
		}
		if resolved, err := filepath.EvalSymlinks(path); err == nil {
			target = resolved
		}
		for _, dir := range watcher.WatchList() {
			if dir != filepath.Dir(path) && dir != filepath.Dir(target) {
				_ = watcher.Remove(dir)
			}
		}
		for _, dir := range []string{filepath.Dir(path), filepath.Dir(target)} {
			if !slices.Contains(watcher.WatchList(), dir) {
				if err := watcher.Add(dir); err != nil && !errors.Is(err, os.ErrNotExist) {
					l.deps.Logger.Warn("config.watch", "err", err)
				}
			}
		}
	}
	var settled <-chan time.Time
	for {
		watch()
		// Apply reports failures through Problem and the refresh callback.
		_ = l.Apply(reloaded)
	wait:
		for {
			select {
			case <-ctx.Done():
				return
			case event, ok := <-events:
				if !ok {
					events = nil
				} else if event.Name == path || event.Name == target {
					settled = time.After(75 * time.Millisecond)
				}
			case err, ok := <-failures:
				if !ok {
					failures = nil
				} else {
					l.deps.Logger.Warn("config.watch", "err", err)
					break wait
				}
			case <-ticker.C:
				if settled == nil {
					break wait
				}
			case <-settled:
				settled = nil
				break wait
			}
		}
	}
}

// Close waits up to grace for the current Engine's async hooks, and reports
// whether any were left running.
func (l *Live) Close(grace time.Duration) (abandoned bool) {
	if engine := l.engine.Load(); engine != nil {
		return engine.Close(grace)
	}
	return false
}

// Current pins all reads in a status report to one successful evaluation.
func (l *Live) Current() (*Engine, string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if engine := l.engine.Load(); engine != nil {
		return engine, l.problem
	}
	return &Engine{}, l.problem
}

// Problem is why the file last failed to load, or empty.
func (l *Live) Problem() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.problem
}

// Fire runs an Event's hooks on the current Engine; with no config it runs
// none.
func (l *Live) Fire(spec hook.Spec, payloads []hook.Table) []hook.Result {
	if engine := l.engine.Load(); engine != nil {
		return engine.Fire(spec, payloads)
	}
	return make([]hook.Result, len(payloads))
}

// Setting is the current Engine's value of the Setting name, and whether
// init.lua assigned it.
func (l *Live) Setting(name string) (hook.Value, bool) {
	if engine := l.engine.Load(); engine != nil {
		return engine.Setting(name)
	}
	return nil, false
}

// Call answers a Callback from the current Engine; with no config it is
// unset.
func (l *Live) Call(callback hook.Callback, ev hook.Table) (hook.Value, bool, error) {
	if engine := l.engine.Load(); engine != nil {
		return engine.Call(callback, ev)
	}
	return nil, false, nil
}

// CallFunction calls a function of the current Engine's init.lua; with no
// config there is none.
func (l *Live) CallFunction(ctx context.Context, path []string, args func(*lua.LState) []lua.LValue) error {
	if engine := l.engine.Load(); engine != nil {
		return engine.CallFunction(ctx, path, args)
	}
	return fmt.Errorf("%s: %w", strings.Join(path, "."), ErrNoFunction)
}

var (
	_ hook.Runner   = (*Live)(nil)
	_ hook.Settings = (*Live)(nil)
	_ hook.Caller   = (*Live)(nil)
)
