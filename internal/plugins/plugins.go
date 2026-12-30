// Package plugins runs the backend half of web plugins. A Runtime evaluates a
// backend's source against a Host, answers what it registered as data and
// calls one named handler with JSON. Schemas, limits, the log, which
// generation serves and what a caller may reach are the Manager's, written
// once for every runtime (ADR 0053).
package plugins

import (
	"context"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/napisani/muxsy/internal/automations"
	"github.com/napisani/muxsy/internal/command"
	"github.com/napisani/muxsy/internal/hook"
	"github.com/napisani/muxsy/internal/host"
)

// Host is what one generation of one plugin may reach.
type Host struct {
	ID string
	// Log writes a line to the plugin's own log.
	Log func(text string)
	// Settings are the plugin's settings in init.lua, as JSON.
	Settings json.RawMessage
	Secrets  Secrets
	Store    Store
	Muxsy    Muxsy
	Commands command.Runner
	HTTP     Fetcher
	// Publish sends a passing signal to the pages that are open.
	Publish func(signal string)
}

// Secrets resolves the values init.lua names by reference for a plugin.
type Secrets interface {
	// Get is the secret name, and false when init.lua names none.
	Get(ctx context.Context, name string) (string, bool, error)
}

// Store keeps a plugin's own JSON values by key. Session scopes a value to a
// Session by its short ID, whose removal removes it; empty is the host's.
type Store interface {
	Get(ctx context.Context, session, key string) (json.RawMessage, bool, error)
	// Set stores value, or removes key when value is nil.
	Set(ctx context.Context, session, key string, value json.RawMessage) error
	Keys(ctx context.Context, session, prefix string) ([]string, error)
}

// Muxsy is how a plugin reads and acts on sessions and agents. Call takes
// the methods an agent may call over MCP, and no others.
type Muxsy interface {
	Call(ctx context.Context, method string, params json.RawMessage) (json.RawMessage, error)
	Sessions(ctx context.Context, on host.Name) ([]hook.Value, error)
	Agents(ctx context.Context, on host.Name) ([]hook.Value, error)
	LastReply(ctx context.Context, agent string) (string, error)
}

// Request is a call to an outside service, and Response its answer.
type Request struct {
	Method, URL string
	Headers     map[string]string
	Body        string
}

type Response struct {
	Status  int
	Headers map[string]string
	Body    string
}

type Fetcher interface {
	Fetch(ctx context.Context, request Request) (Response, error)
}

// Kind is a kind of handler a backend registers.
type Kind string

const (
	Operation Kind = "operation"
	Tool      Kind = "tool"
	Event     Kind = "event"
	Scheduled Kind = "schedule"
	Dispose   Kind = "dispose"
)

// Handler is an operation or a tool: a named call with JSON in and out.
type Handler struct {
	Name        string
	Description string
	// Input and Output are JSON schemas; nil accepts anything.
	Input, Output json.RawMessage
	Timeout       time.Duration
}

// Schedule is timed work, as an automation's schedule is written.
type Schedule struct {
	Name string
	When automations.Schedule
}

// Registrations are what a backend declared while it loaded.
type Registrations struct {
	SettingsSchema json.RawMessage
	Operations     []Handler
	Tools          []Handler
	Events         []string
	Schedules      []Schedule
	Instructions   string
}

// Caller is who a handler is called for.
type Caller struct {
	// Kind is "browser", "person", "agent", "schedule" or "event".
	Kind       string `json:"kind"`
	Generation string `json:"-"`
	// Agent and Session describe a calling agent.
	Agent   string `json:"agent,omitempty"`
	Session string `json:"session,omitempty"`
}

// Runtime is the seam: one implementation for each language.
type Runtime interface {
	// Load evaluates source against host. It must start no work.
	Load(ctx context.Context, source string, host Host) (Backend, error)
}

// Backend is one loaded generation. Calls may run at once.
type Backend interface {
	Registered() Registrations
	// Call runs the handler of kind named name: every one, for an event or
	// dispose. The answer is JSON, null for a handler that returns nothing.
	Call(ctx context.Context, kind Kind, name string, in json.RawMessage, caller Caller) (json.RawMessage, error)
	Close()
}

// NeedsConfiguration is a backend that loaded far enough to say what a person
// has to set in init.lua before it can run.
type NeedsConfiguration struct {
	Message        string
	SettingsSchema json.RawMessage
}

func (e *NeedsConfiguration) Error() string { return "needs configuration: " + e.Message }

var (
	// ErrNoPlugin is a call of a plugin with no backend running.
	ErrNoPlugin = errors.New("no such plugin backend is running")
	// ErrNoHandler is a call of something the plugin did not register.
	ErrNoHandler = errors.New("the plugin registers no such handler")
)

// InputError is a call whose input does not match the handler's schema.
type InputError struct{ Err error }

func (e *InputError) Error() string { return "input: " + e.Err.Error() }

func (e *InputError) Unwrap() error { return e.Err }

// Limits on what a backend registers and passes.
const (
	maxHandlers     = 64
	maxInstructions = 2000
	maxPayload      = 1 << 20
	defaultTimeout  = 10 * time.Second
	// MaxTimeout is the longest an operation or a tool may ask for.
	MaxTimeout = 60 * time.Second
	// maxToolName fits the prefix an agent puts before an MCP server's tools.
	maxToolName = 50
)

var handlerName = regexp.MustCompile(`^[a-z][a-z0-9_]{0,40}$`)

// ToolName is a plugin's tool as an agent sees it: acme.deploys and status
// are acme__deploys__status.
func ToolName(id, tool string) string {
	return strings.ReplaceAll(id, ".", "__") + "__" + tool
}
