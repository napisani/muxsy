package config

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"sync"
	"sync/atomic"
	"time"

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

	mu     sync.Mutex
	loaded bool
	stamp  stamp
	// retry is set when the file could not be read, which a chmod fixes
	// without changing its stamp.
	retry   bool
	problem string
}

// stamp identifies one version of the file; a missing file has the zero stamp.
type stamp struct {
	modified time.Time
	size     int64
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
	current, err := statFile(l.path)
	if l.loaded && !l.retry && current == l.stamp {
		return false
	}
	l.loaded, l.stamp = true, current
	engine, loadErr := Load(l.path, l.deps)
	if err == nil {
		err = loadErr
	}
	var pathErr *fs.PathError
	l.retry = errors.As(err, &pathErr)
	if err != nil {
		problem := snapshot.Printable(fmt.Sprintf("init.lua: %v", err))
		if l.engine.Load() != nil {
			problem += "; the last config that loaded is still in use"
		}
		// A file retried every check would otherwise log the same failure each time.
		if problem != l.problem {
			l.deps.Logger.Warn("config.reload", "path", l.path, "err", err.Error())
		}
		l.problem = problem
		return true
	}
	l.engine.Store(engine)
	l.problem = ""
	l.deps.Logger.Info("config.reload", "path", l.path, "configured", engine != nil)
	return true
}

func statFile(path string) (stamp, error) {
	info, err := os.Stat(path)
	if errors.Is(err, os.ErrNotExist) {
		return stamp{}, nil
	}
	if err != nil {
		return stamp{}, err
	}
	return stamp{modified: info.ModTime(), size: info.Size()}, nil
}

// Watch reloads the file whenever it changes, checking every interval, and
// calls reloaded after each reload, until ctx ends.
func (l *Live) Watch(ctx context.Context, interval time.Duration, reloaded func()) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if l.Reload() {
				reloaded()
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
