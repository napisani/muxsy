// Package luaplugin runs plugin backends written in Lua, in the states
// init.lua runs in: Lua's base, string, table and math libraries, and the
// plugin table the source is called with.
package luaplugin

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	lua "github.com/yuin/gopher-lua"

	"github.com/napisani/muxsy/internal/luavm"
	"github.com/napisani/muxsy/internal/plugins"
)

// maxStates is how many calls of one plugin run at once. A state runs one,
// and each evaluated the same source.
const maxStates = 4

// Runtime is the Lua implementation of plugins.Runtime.
type Runtime struct{}

var _ plugins.Runtime = Runtime{}

func (Runtime) Load(ctx context.Context, source string, host plugins.Host) (plugins.Backend, error) {
	b := &backend{source: source, host: host, idle: make(chan *state, maxStates), slots: make(chan struct{}, maxStates)}
	first, err := b.open(ctx)
	if errors.Is(err, luavm.ErrTimedOut) {
		return nil, fmt.Errorf("loading backend.lua: %w", context.DeadlineExceeded)
	}
	if err != nil {
		return nil, err
	}
	b.registered = first.registered
	b.idle <- first
	return b, nil
}

type backend struct {
	source     string
	host       plugins.Host
	registered plugins.Registrations
	idle       chan *state
	slots      chan struct{}
}

// state is one Lua state that evaluated the source.
type state struct {
	l          *lua.LState
	host       plugins.Host
	ctx        context.Context
	loading    bool
	needs      string
	registered plugins.Registrations
	handlers   map[string][]*lua.LFunction
}

func key(kind plugins.Kind, name string) string { return string(kind) + "/" + name }

func (b *backend) open(ctx context.Context) (*state, error) {
	s := &state{l: luavm.Open(), host: b.host, loading: true, handlers: make(map[string][]*lua.LFunction)}
	fail := func(err error) (*state, error) {
		s.l.Close()
		if s.needs != "" {
			return nil, &plugins.NeedsConfiguration{Message: s.needs, SettingsSchema: s.registered.SettingsSchema}
		}
		return nil, err
	}
	chunk, err := s.l.Load(strings.NewReader(b.source), "backend.lua")
	if err != nil {
		return fail(luavm.Error(context.Background(), err))
	}
	ctx, cancel := context.WithTimeout(ctx, luavm.LoadTimeout)
	defer cancel()
	s.ctx = ctx
	table, err := s.plugin()
	if err != nil {
		return fail(err)
	}
	if _, err := luavm.Call(ctx, s.l, chunk, 0, table); err != nil {
		return fail(err)
	}
	s.loading = false
	return s, nil
}

func (b *backend) Registered() plugins.Registrations { return b.registered }

func (b *backend) Call(ctx context.Context, kind plugins.Kind, name string, in json.RawMessage, caller plugins.Caller) (json.RawMessage, error) {
	select {
	case b.slots <- struct{}{}:
		defer func() { <-b.slots }()
	case <-ctx.Done():
		return nil, fmt.Errorf("busy with other calls: %w", ctx.Err())
	}
	var s *state
	select {
	case s = <-b.idle:
	default:
		var err error
		if s, err = b.open(ctx); err != nil {
			return nil, err
		}
	}
	answer, err := s.call(ctx, kind, name, in, caller)
	if ctx.Err() != nil {
		// A run cut short may leave its state half changed.
		s.l.Close()
		return nil, luavm.ErrTimedOut
	}
	b.idle <- s
	return answer, err
}

func (s *state) call(ctx context.Context, kind plugins.Kind, name string, in json.RawMessage, caller plugins.Caller) (json.RawMessage, error) {
	handlers := s.handlers[key(kind, name)]
	if len(handlers) == 0 {
		return nil, plugins.ErrNoHandler
	}
	who, err := json.Marshal(caller)
	if err != nil {
		return nil, err
	}
	s.ctx = ctx
	answer := json.RawMessage("null")
	var problems []error
	for _, handler := range handlers {
		input, err := luavm.DecodeJSON(s.l, in)
		if err != nil {
			return nil, err
		}
		from, err := luavm.DecodeJSON(s.l, who)
		if err != nil {
			return nil, err
		}
		results, err := luavm.Call(ctx, s.l, handler, 1, input, from)
		if err != nil {
			problems = append(problems, err)
			continue
		}
		if answer, err = luavm.EncodeJSON(s.l, results[0]); err != nil {
			problems = append(problems, fmt.Errorf("the answer: %w", err))
		}
	}
	return answer, errors.Join(problems...)
}

// Close ends the states not in use; one in use ends with its call.
func (b *backend) Close() {
	for {
		select {
		case s := <-b.idle:
			s.l.Close()
		default:
			return
		}
	}
}

// seconds reads an optional number of seconds from options.
func seconds(l *lua.LState, options *lua.LTable, name string) time.Duration {
	switch value := options.RawGetString(name).(type) {
	case *lua.LNilType:
		return 0
	case lua.LNumber:
		if value > 0 {
			return time.Duration(float64(value) * float64(time.Second))
		}
	}
	l.RaiseError("%s must be a positive number of seconds", name)
	return 0
}
