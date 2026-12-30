package plugins

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/napisani/muxsy/internal/hook"
)

// Selection is the build of a plugin with a backend that should be running.
type Selection struct {
	ID string
	// Generation names the build, web half and backend together.
	Generation string
	Source     string
}

// Ports are what every plugin's Host is made of.
type Ports struct {
	Runtime Runtime
	// Config is init.lua's plugins table as it stands.
	Config func() map[string]Config
	// Host fills in what the daemon gives plugin id: its Store, Muxsy,
	// Commands, HTTP and Publish.
	Host func(id string) Host
	// Changed is called when tools, instructions or schedules may differ.
	Changed func()
	Logger  *slog.Logger
}

// Manager runs the selected generation of each plugin's backend. A
// generation that does not load leaves the one before it serving.
type Manager struct {
	ports Ports
	ctx   context.Context

	mu       sync.Mutex
	selected map[string]Selection
	plugins  map[string]*running
	closing  sync.WaitGroup
}

// running is a plugin the library selected.
type running struct {
	// current is nil while no generation of it has loaded.
	current *generation
	// tried is the build and config last loaded, whether or not it did.
	tried   attempt
	retryAt time.Time
	problem string
	needs   string
	schema  json.RawMessage
	lines   []Line
}

type attempt struct {
	generation string
	config     Config
}

func (c Config) equal(other Config) bool {
	return bytes.Equal(c.Settings, other.Settings) && maps.Equal(c.Secrets, other.Secrets) && c.ToolsDisabled == other.ToolsDisabled
}

// generation is one loaded build and the calls it is serving.
type generation struct {
	name      string
	secrets   *references
	backend   Backend
	handlers  map[string]checkedHandler
	backendID string
	config    Config
	// said is what the source logged while it loaded.
	said  []Line
	calls sync.WaitGroup
}

type checkedHandler struct {
	Handler
	input, output *jsonschema.Resolved
}

// Line is one line of a plugin's log.
type Line struct {
	At   time.Time
	Text string
}

const maxLines = 100

// Status is how a plugin's backend stands.
type Status struct {
	// Generation is the build serving, empty for none.
	Generation string
	Problem    string
	Needs      string
	Registrations
	Log []Line
}

func NewManager(ctx context.Context, ports Ports) *Manager {
	return &Manager{ctx: ctx, ports: ports, selected: map[string]Selection{}, plugins: map[string]*running{}}
}

// Check loads source and lets it go, so that a build whose backend is broken
// is refused before it is selected. One that only needs configuration passes.
func (m *Manager) Check(ctx context.Context, id, source string) error {
	generation, err := m.load(ctx, Selection{ID: id, Source: source}, m.ports.Config()[id], func(string) {})
	var needs *NeedsConfiguration
	if errors.As(err, &needs) {
		return nil
	}
	if err == nil {
		generation.backend.Close()
	}
	return err
}

// Select runs exactly these builds: it loads what is new, and ends what is
// no longer selected.
func (m *Manager) Select(selections []Selection) {
	m.mu.Lock()
	m.selected = make(map[string]Selection, len(selections))
	for _, selection := range selections {
		m.selected[selection.ID] = selection
	}
	m.mu.Unlock()
	m.Reload()
}

// Reload brings what runs in line with the selection and init.lua.
func (m *Manager) Reload() {
	changed := false
	m.mu.Lock()
	config := m.ports.Config()
	for id, plugin := range m.plugins {
		if _, ok := m.selected[id]; !ok {
			delete(m.plugins, id)
			m.retire(plugin.current)
			changed = true
		}
	}
	for _, id := range slices.Sorted(maps.Keys(m.selected)) {
		selection := m.selected[id]
		plugin, ok := m.plugins[id]
		if !ok {
			plugin = &running{}
			m.plugins[id] = plugin
		}
		wanted := attempt{generation: selection.Generation, config: config[id]}
		same := plugin.tried.generation == wanted.generation && plugin.tried.config.equal(wanted.config)
		if same && (plugin.retryAt.IsZero() || time.Now().Before(plugin.retryAt)) {
			continue
		}
		plugin.tried, changed = wanted, true
		plugin.retryAt = time.Time{}
		next, err := m.load(m.ctx, selection, config[id], func(text string) { m.log(id, text) })
		var needs *NeedsConfiguration
		plugin.problem, plugin.needs, plugin.schema = "", "", nil
		// A fallback may be several builds behind. Its grants must still match init.lua.
		if err != nil && plugin.current != nil && !plugin.current.config.equal(wanted.config) {
			m.retire(plugin.current)
			plugin.current = nil
		}
		switch {
		case errors.As(err, &needs):
			plugin.needs, plugin.schema = needs.Message, needs.SettingsSchema
			m.ports.Logger.Info("plugin.needs_configuration", "id", id)
		case err != nil:
			// The watcher drives one delayed retry; a looping source must not stall every scan.
			if !same && errors.Is(err, context.DeadlineExceeded) {
				plugin.retryAt = time.Now().Add(2 * time.Second)
			}
			plugin.problem = err.Error()
			m.ports.Logger.Warn("plugin.backend_rejected", "id", id, "generation", selection.Generation)
		default:
			m.retire(plugin.current)
			plugin.current = next
			plugin.lines = append(plugin.lines, next.said...)
			plugin.lines = plugin.lines[max(0, len(plugin.lines)-maxLines):]
			m.ports.Logger.Info("plugin.backend", "id", id, "generation", selection.Generation)
		}
	}
	m.mu.Unlock()
	if changed && m.ports.Changed != nil {
		m.ports.Changed()
	}
}

// load evaluates a build. It runs under mu or before the plugin is known, so
// what the source logs while it loads must not take mu: see log.
func (m *Manager) load(ctx context.Context, selection Selection, config Config, log func(string)) (*generation, error) {
	host := m.ports.Host(selection.ID)
	secrets := &references{from: config.Secrets, commands: host.Commands}
	host.ID, host.Settings, host.Secrets = selection.ID, settingsJSON(config), secrets
	loaded := false
	publish := host.Publish
	host.Publish = func(signal string) {
		if secrets.redact(signal) == signal {
			publish(signal)
		}
	}
	var early []Line
	host.Log = func(text string) {
		if !loaded {
			if len(early) < maxLines {
				early = append(early, logLine(text))
			}
			return
		}
		log(secrets.redact(text))
	}
	backend, err := m.ports.Runtime.Load(ctx, selection.Source, host)
	if err != nil {
		return nil, err
	}
	loaded = true
	next := &generation{backendID: selection.ID, name: selection.Generation, secrets: secrets, said: early, backend: backend, handlers: map[string]checkedHandler{}, config: config}
	if err := next.check(selection.ID); err != nil {
		backend.Close()
		return nil, err
	}
	return next, nil
}

// check resolves the schemas and holds the registrations to their limits.
func (g *generation) check(id string) error {
	registered := g.backend.Registered()
	if len(registered.Operations)+len(registered.Tools)+len(registered.Schedules)+len(registered.Events) > maxHandlers {
		return fmt.Errorf("a backend registers at most %d handlers", maxHandlers)
	}
	if len(registered.Instructions) > maxInstructions {
		return fmt.Errorf("instructions are at most %d characters", maxInstructions)
	}
	for kind, handlers := range map[Kind][]Handler{Operation: registered.Operations, Tool: registered.Tools} {
		for _, handler := range handlers {
			checked, err := checkHandler(kind, id, handler)
			if err != nil {
				return fmt.Errorf("%s %s: %w", kind, handler.Name, err)
			}
			g.handlers[string(kind)+"/"+handler.Name] = checked
		}
	}
	for _, schedule := range registered.Schedules {
		if !handlerName.MatchString(schedule.Name) {
			return fmt.Errorf("schedule %s: %w", schedule.Name, errHandlerName)
		}
	}
	for _, event := range registered.Events {
		if !slices.Contains(Events, event) {
			return fmt.Errorf("no event %q; a plugin may react to %s", event, strings.Join(Events, ", "))
		}
	}
	return nil
}

var errHandlerName = errors.New("a name is lowercase letters, digits and _, starting with a letter")

func checkHandler(kind Kind, id string, handler Handler) (checkedHandler, error) {
	checked := checkedHandler{Handler: handler}
	switch {
	case !handlerName.MatchString(handler.Name):
		return checked, errHandlerName
	case handler.Timeout < 0 || handler.Timeout > MaxTimeout:
		return checked, fmt.Errorf("a timeout is at most %s", MaxTimeout)
	case kind == Tool && strings.TrimSpace(handler.Description) == "":
		return checked, errors.New("a tool needs a description, which is how an agent knows when to use it")
	case kind == Tool && strings.Contains(handler.Name, "__"):
		return checked, errors.New("a double underscore separates the plugin id and the tool name")
	case kind == Tool && len(ToolName(id, handler.Name)) > maxToolName:
		return checked, fmt.Errorf("%s is longer than the %d characters agents accept", ToolName(id, handler.Name), maxToolName)
	}
	if kind == Tool && len(handler.Input) > 0 {
		var schema struct {
			Type string `json:"type"`
		}
		if json.Unmarshal(handler.Input, &schema) != nil || schema.Type != "object" || bytes.Contains(handler.Input, []byte(`"x-mcp-header"`)) {
			return checked, errors.New("a tool needs an object input schema without MCP header annotations")
		}
	}
	if handler.Timeout == 0 {
		checked.Timeout = defaultTimeout
	}
	var err error
	if checked.input, err = resolveSchema(handler.Input); err != nil {
		return checked, fmt.Errorf("input: %w", err)
	}
	if checked.output, err = resolveSchema(handler.Output); err != nil {
		return checked, fmt.Errorf("output: %w", err)
	}
	return checked, nil
}

func resolveSchema(raw json.RawMessage) (*jsonschema.Resolved, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var schema jsonschema.Schema
	if err := json.Unmarshal(raw, &schema); err != nil {
		return nil, err
	}
	return schema.Resolve(nil)
}

func conforms(schema *jsonschema.Resolved, raw json.RawMessage) error {
	if schema == nil {
		return nil
	}
	// CONTRACT: jsonschema validates what encoding/json makes of any JSON.
	var value any
	if err := json.Unmarshal(raw, &value); err != nil {
		return err
	}
	return schema.Validate(value)
}

// retire ends a generation once its calls have: it runs the generation's
// dispose handlers, then closes it. The caller holds mu.
func (m *Manager) retire(old *generation) {
	if old == nil {
		return
	}
	m.closing.Go(func() {
		old.calls.Wait()
		ctx, cancel := context.WithTimeout(context.WithoutCancel(m.ctx), defaultTimeout)
		defer cancel()
		if _, err := old.backend.Call(WithCaller(ctx, old.backendID, Caller{Kind: "event"}), Dispose, "", nil, Caller{Kind: "event"}); err != nil && !errors.Is(err, ErrNoHandler) {
			m.ports.Logger.Warn("plugin.dispose", "generation", old.name, "err", old.secrets.redact(err.Error()))
		}
		old.backend.Close()
	})
}

// Close ends every backend, and waits for their dispose handlers.
func (m *Manager) Close() {
	m.mu.Lock()
	for id, plugin := range m.plugins {
		delete(m.plugins, id)
		m.retire(plugin.current)
	}
	m.selected = map[string]Selection{}
	m.mu.Unlock()
	m.closing.Wait()
}

// use is plugin id's serving generation, held until release.
func (m *Manager) use(id string) (*generation, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	plugin, ok := m.plugins[id]
	if !ok || plugin.current == nil {
		if ok && plugin.needs != "" {
			return nil, &NeedsConfiguration{Message: plugin.needs}
		}
		return nil, fmt.Errorf("%s: %w", id, ErrNoPlugin)
	}
	plugin.current.calls.Add(1)
	return plugin.current, nil
}

// Call runs plugin id's operation or tool name, checking what goes in and
// what comes out against its schemas. A failure is in the plugin's log.
func (m *Manager) Call(ctx context.Context, id string, kind Kind, name string, in json.RawMessage, caller Caller) (json.RawMessage, error) {
	serving, err := m.use(id)
	if err != nil {
		return nil, err
	}
	defer serving.calls.Done()
	if caller.Generation != "" && caller.Generation != serving.name {
		return nil, &InputError{Err: errors.New("the plugin build changed; reload the page")}
	}
	handler, ok := serving.handlers[string(kind)+"/"+name]
	if !ok || kind == Tool && bool(serving.config.ToolsDisabled) {
		return nil, fmt.Errorf("%s: %s: %w", id, name, ErrNoHandler)
	}
	if len(in) == 0 || bytes.Equal(in, []byte("null")) {
		in = json.RawMessage("{}")
	}
	if len(in) > maxPayload {
		return nil, &InputError{Err: errors.New("larger than 1 MiB")}
	}
	if err := conforms(handler.input, in); err != nil {
		return nil, &InputError{Err: err}
	}
	answer, err := m.run(ctx, id, serving, kind, name, handler.Timeout, in, caller)
	if err != nil {
		return nil, err
	}
	if len(answer) > maxPayload {
		err = errors.New("the answer is larger than 1 MiB")
	} else if serving.secrets.inJSON(answer) {
		err = errors.New("a plugin cannot return a resolved secret")
	} else if wrong := conforms(handler.output, answer); wrong != nil {
		err = fmt.Errorf("the answer does not match its output schema: %w", wrong)
	}
	if err != nil {
		m.log(id, fmt.Sprintf("%s %s: %s", kind, name, err))
		return nil, err
	}
	return answer, nil
}

// run calls a handler within its time, and logs how it failed.
func (m *Manager) run(ctx context.Context, id string, serving *generation, kind Kind, name string, timeout time.Duration, in json.RawMessage, caller Caller) (json.RawMessage, error) {
	ctx, cancel := context.WithTimeout(WithCaller(ctx, id, caller), timeout)
	defer cancel()
	answer, err := serving.backend.Call(ctx, kind, name, in, caller)
	if err != nil {
		err = errors.New(serving.secrets.redact(err.Error()))
		m.log(id, fmt.Sprintf("%s %s: %s", kind, name, err))
	}
	return answer, err
}

// RunSchedule runs plugin id's schedule name for an occurrence.
func (m *Manager) RunSchedule(ctx context.Context, id, name string, occurrence json.RawMessage) error {
	serving, err := m.use(id)
	if err != nil {
		return err
	}
	defer serving.calls.Done()
	_, err = m.run(ctx, id, serving, Scheduled, name, MaxTimeout, occurrence, Caller{Kind: "schedule"})
	return err
}

// Events are the moments a plugin may react to. Each has happened, so no
// plugin can hold one up or refuse it.
var Events = []string{
	"agent.settled", "agent.asked", "agent.exited", "session.created", "session.removed",
	"spawn.created", "worktree.created", "worktree.removed",
}

// Fire tells every plugin that reacts to event of it, in the background. A
// turn a plugin's own message started is not told to that plugin, which
// would otherwise answer itself for ever.
func (m *Manager) Fire(event string, payload json.RawMessage, cause string) {
	m.mu.Lock()
	var ids []string
	for id, plugin := range m.plugins {
		if id != cause && plugin.current != nil && slices.Contains(plugin.current.backend.Registered().Events, event) {
			ids = append(ids, id)
		}
	}
	m.mu.Unlock()
	for _, id := range ids {
		serving, err := m.use(id)
		if err != nil {
			continue
		}
		go func() {
			defer serving.calls.Done()
			_, _ = m.run(m.ctx, id, serving, Event, event, defaultTimeout, payload, Caller{Kind: "event"})
		}()
	}
}

// PluginTool is a tool agents get from a plugin.
type PluginTool struct {
	Plugin string
	Handler
}

// Tools are every tool plugins give agents, and what they tell them.
func (m *Manager) Tools() (tools []PluginTool, instructions string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var told []string
	for _, id := range slices.Sorted(maps.Keys(m.plugins)) {
		current := m.plugins[id].current
		if current == nil || bool(current.config.ToolsDisabled) {
			continue
		}
		registered := current.backend.Registered()
		for _, tool := range registered.Tools {
			tools = append(tools, PluginTool{Plugin: id, Handler: tool})
		}
		if registered.Instructions != "" {
			told = append(told, "Plugin "+id+": "+registered.Instructions)
		}
	}
	return tools, strings.Join(told, "\n\n")
}

// PluginSchedule is a schedule a plugin registered.
type PluginSchedule struct {
	Plugin string
	Schedule
}

func (m *Manager) Schedules() []PluginSchedule {
	m.mu.Lock()
	defer m.mu.Unlock()
	var schedules []PluginSchedule
	for _, id := range slices.Sorted(maps.Keys(m.plugins)) {
		if current := m.plugins[id].current; current != nil {
			for _, schedule := range current.backend.Registered().Schedules {
				schedules = append(schedules, PluginSchedule{Plugin: id, Schedule: schedule})
			}
		}
	}
	return schedules
}

// Status is every plugin with a backend, by ID.
func (m *Manager) Status() map[string]Status {
	m.mu.Lock()
	defer m.mu.Unlock()
	all := make(map[string]Status, len(m.plugins))
	for id, plugin := range m.plugins {
		status := Status{Problem: plugin.problem, Needs: plugin.needs, Log: slices.Clone(plugin.lines)}
		if plugin.current != nil {
			status.Generation, status.Registrations = plugin.current.name, plugin.current.backend.Registered()
		}
		if plugin.schema != nil {
			status.SettingsSchema = plugin.schema
		}
		all[id] = status
	}
	return all
}

func logLine(text string) Line {
	if len(text) > 2000 {
		text = strings.ToValidUTF8(text[:2000], "") + "…"
	}
	return Line{At: time.Now(), Text: text}
}

func (m *Manager) log(id, text string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if plugin, ok := m.plugins[id]; ok {
		plugin.lines = append(plugin.lines, logLine(text))
		plugin.lines = plugin.lines[max(0, len(plugin.lines)-maxLines):]
	}
}

type callerKey struct{}

type calledFor struct {
	id     string
	caller Caller
}

// WithCaller marks ctx as a call made by plugin id's handler, for caller.
func WithCaller(ctx context.Context, id string, caller Caller) context.Context {
	return context.WithValue(ctx, callerKey{}, calledFor{id: id, caller: caller})
}

// CallerOf is the plugin whose handler makes a call, and who it is for.
func CallerOf(ctx context.Context) (id string, caller Caller, ok bool) {
	called, ok := ctx.Value(callerKey{}).(calledFor)
	return called.id, called.caller, ok
}

// Hooks passes every event on to init.lua's hooks, and those that have
// happened to plugins.
type Hooks struct {
	Next hook.Runner
	mu   sync.Mutex
	to   *Manager
}

var _ hook.Runner = (*Hooks)(nil)

// Attach sends events to m from now on.
func (h *Hooks) Attach(m *Manager) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.to = m
}

func (h *Hooks) Fire(spec hook.Spec, payloads []hook.Table) []hook.Result {
	results := h.Next.Fire(spec, payloads)
	h.mu.Lock()
	to := h.to
	h.mu.Unlock()
	if to == nil || spec.Answer != hook.None {
		return results
	}
	for _, payload := range payloads {
		told := maps.Clone(payload)
		told["event"] = spec.Name
		body, err := json.Marshal(told)
		if err != nil {
			continue
		}
		cause, _ := payload["cause"].(string)
		to.Fire(spec.Name, body, cause)
	}
	return results
}
