package daemon

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/automations"
	"github.com/napisani/muxsy/internal/hook"
	"github.com/napisani/muxsy/internal/host"
	"github.com/napisani/muxsy/internal/plugins"
	"github.com/napisani/muxsy/internal/store"
	"github.com/napisani/muxsy/internal/webui"
)

// pluginLimit is what one plugin keeps, and maxPluginValue one value.
var pluginLimit = store.PluginLimit{Values: 10_000, Bytes: 32 << 20}

const (
	maxPluginValue = 256 << 10
	maxPluginKey   = 200
	// unattendedActs is how many messages and agents a plugin may start in an
	// hour from events and schedules, which could otherwise set each other off.
	unattendedActs = 60
)

// SetPlugins gives the server the manager of plugins' backends, before Serve.
func (s *Server) SetPlugins(manager *plugins.Manager, library *webui.Library) {
	s.plugins = manager
	s.watchPlugins = func(ctx context.Context) { library.Watch(ctx, manager) }
}

// PluginHost is what this daemon gives the backend of plugin id. The Manager
// adds its settings, secrets and log.
func (s *Server) PluginHost(id string) plugins.Host {
	return plugins.Host{
		Store: pluginStore{id: id, values: s.deps.PluginValues}, Muxsy: pluginMuxsy{s: s, id: id},
		Commands: s.deps.Commands, HTTP: plugins.HTTPClient{Client: http.DefaultClient},
		Publish: func(signal string) {
			s.hub.notify([]api.Event{{Type: api.EventPluginSignal, Plugin: id, Signal: signal}})
		},
	}
}

// PluginsChanged takes the plugins' schedules as they now stand.
func (s *Server) PluginsChanged() { s.ConfigureAutomations() }

type pluginStore struct {
	id     string
	values store.PluginValues
}

func (p pluginStore) Get(ctx context.Context, session, key string) (json.RawMessage, bool, error) {
	if p.values == nil {
		return nil, false, errors.New("this daemon keeps no values")
	}
	return p.values.Get(ctx, p.id, session, key)
}

func (p pluginStore) Set(ctx context.Context, session, key string, value json.RawMessage) error {
	switch {
	case p.values == nil:
		return errors.New("this daemon keeps no values")
	case key == "" || len(key) > maxPluginKey:
		return fmt.Errorf("a key is 1 to %d bytes", maxPluginKey)
	case len(value) > maxPluginValue:
		return fmt.Errorf("a value is at most %d KiB", maxPluginValue>>10)
	}
	err := p.values.Set(ctx, p.id, session, key, value, pluginLimit)
	if errors.Is(err, store.ErrLimit) {
		return fmt.Errorf("a plugin keeps at most %d values and %d MiB", pluginLimit.Values, pluginLimit.Bytes>>20)
	}
	if errors.Is(err, store.ErrNotFound) {
		return fmt.Errorf("there is no session %s", session)
	}
	return err
}

func (p pluginStore) Keys(ctx context.Context, session, prefix string) ([]string, error) {
	if p.values == nil {
		return nil, errors.New("this daemon keeps no values")
	}
	return p.values.Keys(ctx, p.id, session, prefix)
}

// pluginMuxsy is plugin id reaching the daemon's own methods, routed to other
// hosts as any client's calls are.
type pluginMuxsy struct {
	s  *Server
	id string
}

// starts are the methods that make an agent work.
var starts = []string{api.MethodSend, api.MethodSpawn, api.MethodFork, api.MethodResume, api.MethodWorktreeCreate}

func (p pluginMuxsy) Call(ctx context.Context, method string, params json.RawMessage) (json.RawMessage, error) {
	call, known := routes[method]
	if !known {
		return nil, errors.New("no such method")
	}
	if !api.MCPControl.Allows(method) || method == api.MethodPluginTool {
		return nil, errors.New("a plugin may call only what an agent may over MCP; the rest is for a person")
	}
	_, caller, _ := plugins.CallerOf(ctx)
	if unattended := caller.Kind == "event" || caller.Kind == "schedule" || caller.Kind == "automation"; unattended && slices.Contains(starts, method) && !p.s.pluginActs.allow(p.id, time.Now()) {
		return nil, fmt.Errorf("a plugin's events and schedules start at most %d messages and agents an hour", unattendedActs)
	}
	ctx, cancel := p.context(ctx, caller)
	defer cancel()
	result, err := call.call(p.s, ctx, params)
	if call.audited {
		p.s.audit(ctx, method, call, params, result, err)
	}
	if err != nil {
		return nil, err
	}
	if call.changes {
		p.s.Refresh()
	}
	return json.Marshal(result)
}

// context ends with ctx but carries none of its provenance: the call is the
// plugin's, not that of the browser or agent it serves.
func (p pluginMuxsy) context(ctx context.Context, caller plugins.Caller) (context.Context, context.CancelFunc) {
	own, cancel := context.WithCancel(plugins.WithCaller(context.Background(), p.id, caller))
	stop := context.AfterFunc(ctx, cancel)
	return own, func() { stop(); cancel() }
}

func (p pluginMuxsy) Sessions(ctx context.Context, on host.Name) ([]hook.Value, error) {
	return programFunctions{s: p.s}.Sessions(ctx, on)
}

func (p pluginMuxsy) Agents(ctx context.Context, on host.Name) ([]hook.Value, error) {
	return programFunctions{s: p.s}.Agents(ctx, on)
}

func (p pluginMuxsy) LastReply(ctx context.Context, agent string) (string, error) {
	return programFunctions{s: p.s}.LastReply(ctx, agent)
}

// actLimiter counts what each plugin started by itself in the last hour.
type actLimiter struct {
	mu   sync.Mutex
	acts map[string][]time.Time
}

func (a *actLimiter) allow(id string, now time.Time) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	recent := slices.DeleteFunc(a.acts[id], func(at time.Time) bool { return now.Sub(at) >= time.Hour })
	if a.acts == nil {
		a.acts = make(map[string][]time.Time)
	}
	if len(recent) >= unattendedActs {
		a.acts[id] = recent
		return false
	}
	a.acts[id] = append(recent, now)
	return true
}

// pluginCaller is who asks a plugin, or a refusal: another host's daemon
// has plugins of its own.
func (s *Server) pluginCaller(ctx context.Context) (plugins.Caller, error) {
	c := s.callerOf(ctx, nil)
	switch {
	case c.isAgent:
		sender := c.sender()
		return plugins.Caller{Kind: "agent", Agent: sender.ID, Session: sender.Session}, nil
	case c.mcp:
		return plugins.Caller{Kind: "agent"}, nil
	case c.pairing == api.PairBrowser:
		return plugins.Caller{Kind: "browser"}, nil
	case c.person():
		return plugins.Caller{Kind: "person"}, nil
	}
	return plugins.Caller{}, &api.Error{Code: api.CodeForbidden, Message: "call a plugin from this host or a paired browser"}
}

func (f programFunctions) Plugin(ctx context.Context, id, operation string, params json.RawMessage) (json.RawMessage, error) {
	if f.s.plugins == nil {
		return nil, api.Disabled("web plugins")
	}
	return f.s.plugins.Call(ctx, id, plugins.Operation, operation, params, plugins.Caller{Kind: "automation"})
}

func (s *Server) callPlugin(ctx context.Context, p api.PluginCallParams) (api.PluginAnswer, error) {
	return s.askPlugin(ctx, p.Plugin, plugins.Operation, p.Operation, p.Params, p.Generation)
}

func (s *Server) callPluginTool(ctx context.Context, p api.PluginToolParams) (api.PluginAnswer, error) {
	if s.plugins != nil {
		tools, _ := s.plugins.Tools()
		for _, tool := range tools {
			if plugins.ToolName(tool.Plugin, tool.Name) == p.Tool {
				return s.askPlugin(ctx, tool.Plugin, plugins.Tool, tool.Name, p.Input, "")
			}
		}
	}
	return api.PluginAnswer{}, invalidParams(fmt.Errorf("no plugin gives a tool named %q now", p.Tool))
}

func (s *Server) askPlugin(ctx context.Context, id string, kind plugins.Kind, name string, in json.RawMessage, generation string) (api.PluginAnswer, error) {
	caller, err := s.pluginCaller(ctx)
	if err != nil {
		return api.PluginAnswer{}, err
	}
	if s.plugins == nil {
		return api.PluginAnswer{}, api.Disabled("web plugins")
	}
	caller.Generation = generation
	result, err := s.plugins.Call(ctx, id, kind, name, in, caller)
	var wrong *plugins.InputError
	var needs *plugins.NeedsConfiguration
	if errors.As(err, &wrong) || errors.As(err, &needs) || errors.Is(err, plugins.ErrNoPlugin) || errors.Is(err, plugins.ErrNoHandler) {
		return api.PluginAnswer{}, invalidParams(err)
	}
	return api.PluginAnswer{Result: result}, err
}

func (s *Server) pluginTools(context.Context, struct{}) (api.PluginTools, error) {
	if s.plugins == nil {
		return api.PluginTools{Tools: []api.PluginTool{}}, nil
	}
	return wirePluginTools(s.plugins.Tools()), nil
}

// pluginToolsVersion tells one answer of plugin.tools from another.
func (s *Server) pluginToolsVersion() string {
	given, _ := s.pluginTools(context.Background(), struct{}{})
	if len(given.Tools) == 0 && given.Instructions == "" {
		return ""
	}
	body, err := json.Marshal(given)
	if err != nil {
		return ""
	}
	return fmt.Sprintf("%x", sha256.Sum256(body))[:16]
}

// pluginAutomations are the plugins' schedules as automations, which gives
// each a pause, a cap and a history.
func (s *Server) pluginAutomations() []automations.Automation {
	if s.plugins == nil {
		return nil
	}
	var all []automations.Automation
	for _, schedule := range s.plugins.Schedules() {
		limit := automations.DefaultCap
		all = append(all, automations.Automation{
			Name: strings.ToLower(schedule.Plugin + "." + schedule.Name), Host: s.deps.Self, Source: automations.Plugin,
			Creator: automations.Creator{Kind: "plugin"}, Schedule: &schedule.When,
			Program: automations.Program{Plugin: schedule.Plugin, Schedule: schedule.Name},
			Missed:  automations.SkipMissed, Cap: limit, Timeout: automations.DefaultTimeout,
		})
	}
	return all
}

// runPluginSchedule runs a plugin's schedule for an occurrence.
func (s *Server) runPluginSchedule(ctx context.Context, program automations.Program, occurrence automations.Occurrence) (automations.Outcome, string, []automations.Call) {
	body, err := json.Marshal(map[string]string{"trigger": string(occurrence.Trigger), "due": occurrence.Due.Format(time.RFC3339)})
	if err == nil {
		err = s.plugins.RunSchedule(ctx, program.Plugin, program.Schedule, body)
	}
	if err != nil {
		return automations.Failed, err.Error(), nil
	}
	return automations.Done, "", nil
}
