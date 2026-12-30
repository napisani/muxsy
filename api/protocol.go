// Package api is the contract between the muxsy daemon and its clients: the
// protocol version, JSON-RPC 2.0 envelopes carried over one WebSocket, and
// the methods, events and types they carry. It imports nothing else of
// muxsy's, so a client depends on the contract alone; package client speaks
// it.
package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Current is the protocol this build speaks. Minor versions only add methods
// and fields; a new major version is refused by peers on another major.
var Current = Protocol{Major: 6, Minor: 1}

const (
	// ProtocolHeader carries the caller's protocol, as "major.minor", on every
	// HTTP request and WebSocket upgrade.
	ProtocolHeader = "Muxsy-Protocol"
	// ProtocolQuery carries the protocol on a WebSocket upgrade from a
	// browser, which cannot set ProtocolHeader there (3.14).
	ProtocolQuery = "protocol"
	HelloPath     = "/v1/hello"
	// NotifyPath is where the multiplexer's hooks report a change; only the
	// unix socket serves it.
	NotifyPath = "/v1/notify"
	// AgentPath takes agents' reports, one JSON line each; only the unix
	// socket serves it.
	AgentPath = "/v1/agent"
	// PairPath exchanges a pairing code for a token, and TicketPath a token
	// for a WebSocket ticket; only the network listener serves them.
	PairPath   = "/v1/pair"
	TicketPath = "/v1/ticket"
	// HostHeader names the daemon's host on every response, so a refusal can
	// say where to upgrade.
	HostHeader = "Muxsy-Host"
	RPCPath    = "/v1/rpc"
	// MCPPath carries the same JSON-RPC calls with the MCP tool policy on
	// the private Unix socket only.
	MCPPath = "/v1/mcp"
	// NoisePath opens the encrypted transport for direct network clients.
	NoisePath = "/v1/noise"
	// MaxMessageBytes bounds one JSON-RPC message; a snapshot of hundreds of
	// sessions stays far below it.
	MaxMessageBytes = 16 << 20
)

// Protocol is a protocol version.
type Protocol struct {
	Major int `json:"major"`
	Minor int `json:"minor"`
}

func (p Protocol) String() string { return fmt.Sprintf("%d.%d", p.Major, p.Minor) }

// Before reports whether p is an older protocol than other.
func (p Protocol) Before(other Protocol) bool {
	return p.Major < other.Major || (p.Major == other.Major && p.Minor < other.Minor)
}

// ParseProtocol reads "major.minor".
func ParseProtocol(text string) (Protocol, error) {
	majorText, minorText, ok := strings.Cut(strings.TrimSpace(text), ".")
	major, majorErr := strconv.Atoi(majorText)
	minor, minorErr := strconv.Atoi(minorText)
	if !ok || majorErr != nil || minorErr != nil || major < 0 || minor < 0 {
		return Protocol{}, fmt.Errorf("protocol %q is not major.minor", text)
	}
	return Protocol{Major: major, Minor: minor}, nil
}

// Hello describes a running daemon.
type Hello struct {
	Protocol Protocol `json:"protocol"`
	// Caps lists the methods the daemon serves.
	Caps    []string `json:"caps"`
	Version string   `json:"version"`
	PID     int      `json:"pid"`
	// Host is the daemon's host name; Port its network listener's, or zero.
	Host string `json:"host"`
	Port int    `json:"port,omitempty"`
	// Multiplexer is the one the daemon watches: "tmux", "rex", or from
	// 3.40 "zellij" or "wezterm"; a daemon before protocol 3.13 leaves it
	// out, and watches tmux, which WatchedMultiplexer reads it as.
	Multiplexer string `json:"multiplexer,omitempty"`
	// Listen is the network listener's address, host and port, or empty
	// when it has none (3.14).
	Listen string `json:"listen,omitempty"`
	// Terminals is set when the host's multiplexer streams panes through
	// the network listener (3.15).
	Terminals    bool          `json:"terminals,omitempty"`
	Capabilities *Capabilities `json:"capabilities,omitempty"`
	WebApps      []WebApp      `json:"web_apps,omitempty"`
	DevFeedback  bool          `json:"dev_feedback,omitempty"`
	// PluginTools changes whenever what plugin.tools answers may have, and is
	// empty while no plugin gives agents anything (6.0).
	PluginTools string `json:"plugin_tools,omitempty"`
}

// WebApp names a hosted browser build and its origin-relative entry URL.
type WebApp struct {
	Name string `json:"name"`
	Path string `json:"path"`
}

// MismatchError is a refused connection between peers on different major
// protocol versions, or to a local daemon older than its client.
type MismatchError struct {
	Client Protocol `json:"client"`
	Daemon Protocol `json:"daemon"`
	// Host is the daemon's host, when known.
	Host string `json:"host,omitempty"`
}

func (e *MismatchError) Error() string {
	daemon := "the daemon"
	if e.Host != "" {
		daemon = "the daemon on " + e.Host
	}
	if e.DaemonOlder() {
		return fmt.Sprintf("muxsy speaks protocol %s and %s %s: upgrade %s by running `muxsy daemon stop` there; the next muxsy starts the installed one", e.Client, daemon, e.Daemon, daemon)
	}
	return fmt.Sprintf("muxsy speaks protocol %s and %s %s: upgrade this muxsy", e.Client, daemon, e.Daemon)
}

// DaemonOlder reports whether the daemon is the side to replace.
func (e *MismatchError) DaemonOlder() bool { return e.Daemon.Before(e.Client) }

// Request is a JSON-RPC 2.0 request; one without an ID is a notification.
type Request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

// Notification is a JSON-RPC 2.0 notification the daemon sends unasked.
type Notification struct {
	JSONRPC string `json:"jsonrpc"`
	Method  string `json:"method"`
	Params  any    `json:"params"`
}

// Response is a JSON-RPC 2.0 response. ID is null when the request's could
// not be read.
type Response struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *Error          `json:"error,omitempty"`
}

// Error is a JSON-RPC 2.0 error object.
type Error struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	// Data is more about the error, as its code describes.
	Data json.RawMessage `json:"data,omitempty"`
}

func (e *Error) Error() string { return e.Message }

// Error codes: JSON-RPC's own, then muxsy's.
const (
	CodeParse          = -32700
	CodeInvalidRequest = -32600
	CodeMethodNotFound = -32601
	CodeInvalidParams  = -32602
	CodeInternal       = -32603
	CodeUnsupported    = 1001
	CodeSessionGone    = 1002
	// CodeNotAttached reports a host window whose client has not attached
	// yet, which a caller retries.
	CodeNotAttached = 1003
	// CodeNoClient: no terminal shows the caller's session or pane.
	CodeNoClient = 1004
	// CodeUnknownHost: the host is not in the hosts list.
	CodeUnknownHost = 1005
	// CodeRenamed: the session was renamed since the caller saw it, so the
	// caller refreshes before acting on it.
	CodeRenamed = 1006
	// CodeNoSession: no session has the address.
	CodeNoSession = 1007
	// CodeAmbiguous: the address names several sessions; an id names one.
	CodeAmbiguous = 1008
	// CodeNoAgent: the session runs no agent.
	CodeNoAgent = 1009
	// CodeIndeterminate: a send may not have reached its agent, so no turn
	// is known to be its.
	CodeIndeterminate = 1010
	// CodeUnreachable: another host's daemon cannot be reached now.
	CodeUnreachable = 1011
	// CodeUntrusted: the repo's .muxsy.lua is not trusted as it is now.
	CodeUntrusted = 1012
	// CodeExists: the worktree exists, and the caller did not ask to open it.
	CodeExists = 1013
	// CodeKept: a removal was refused; the message says why.
	CodeKept = 1014
	// CodeConflict: a merge or rebase stopped on conflicts; the data is a
	// ConflictData.
	CodeConflict = 1015
	// CodeNoAutomation: no automation has the address.
	CodeNoAutomation = 1016
	// CodeNameTaken: another automation of the host has the name.
	CodeNameTaken = 1017
	// CodeConfigAutomation: init.lua defines the automation, so the API
	// cannot remove it.
	CodeConfigAutomation = 1018
	// CodeNotWaiting: agent.input to an agent that waits on nothing.
	CodeNotWaiting = 1019
	// CodeScreenChanged: the agent's screen is not the one the caller saw;
	// the data is an InputResult of the screen now.
	CodeScreenChanged = 1020
	// CodeAgentCaller: an automated caller attempted a human-only operation.
	CodeAgentCaller = 1021
	// CodeNoSnapshot: no saved layout is pinned to restore.
	CodeNoSnapshot = 1022
	// CodeDisabled identifies an intentional host policy, not an old binary.
	CodeDisabled = 1023
	// CodeForbidden identifies a caller that cannot use an operation.
	CodeForbidden = 1024
)

// What errors.Is matches a decoded Error against, by its code.
var (
	ErrSessionGone      = errors.New("the session is gone")
	ErrNoClient         = errors.New("no client shows it")
	ErrUnknownHost      = errors.New("the host is not in the hosts list")
	ErrRenamed          = errors.New("the session was renamed")
	ErrNoSession        = errors.New("no session has that address")
	ErrAmbiguous        = errors.New("the address names several sessions")
	ErrNoAgent          = errors.New("the session runs no agent")
	ErrIndeterminate    = errors.New("the send may not have reached its agent")
	ErrUnreachable      = errors.New("the host cannot be reached now")
	ErrUntrusted        = errors.New("the repo's .muxsy.lua is not trusted")
	ErrExists           = errors.New("the worktree exists")
	ErrKept             = errors.New("the worktree was kept")
	ErrConflict         = errors.New("the merge stopped on conflicts")
	ErrNoAutomation     = errors.New("no automation has that address")
	ErrNameTaken        = errors.New("an automation of that name exists")
	ErrConfigAutomation = errors.New("init.lua defines the automation")
	ErrNotWaiting       = errors.New("the agent waits on nothing")
	ErrScreenChanged    = errors.New("the agent's screen changed")
	ErrAgentCaller      = errors.New("an agent may not answer another agent")
	ErrNoSnapshot       = errors.New("no saved layout is pinned")
)

var errorCodes = map[error]int{
	ErrSessionGone: CodeSessionGone, ErrNoClient: CodeNoClient, ErrUnknownHost: CodeUnknownHost,
	ErrRenamed: CodeRenamed, ErrNoSession: CodeNoSession, ErrAmbiguous: CodeAmbiguous,
	ErrNoAgent: CodeNoAgent, ErrIndeterminate: CodeIndeterminate, ErrUnreachable: CodeUnreachable,
	ErrUntrusted: CodeUntrusted, ErrExists: CodeExists, ErrKept: CodeKept, ErrConflict: CodeConflict,
	ErrNoAutomation: CodeNoAutomation, ErrNameTaken: CodeNameTaken, ErrConfigAutomation: CodeConfigAutomation,
	ErrNotWaiting: CodeNotWaiting, ErrScreenChanged: CodeScreenChanged, ErrAgentCaller: CodeAgentCaller,
	ErrNoSnapshot: CodeNoSnapshot,
}

// Is lets errors.Is match a decoded error against the Err value of its code.
func (e *Error) Is(target error) bool {
	code, ok := errorCodes[target]
	return ok && e.Code == code
}

// How long a daemon lets a call run, and a client waits for it: a worktree is
// checked out, fetched for or torn down, and lifecycle hooks may run, for
// minutes. A client's wait only guards against a daemon that stopped
// answering.
const (
	WorktreeTimeout  = 30 * time.Minute
	LifecycleTimeout = 15 * time.Minute
)

// WatchedMultiplexer is the multiplexer a daemon that advertised the one
// named watches: a daemon before protocol 3.13 advertises none, and watches
// tmux.
func WatchedMultiplexer(advertised string) string {
	if advertised == "" {
		return "tmux"
	}
	return advertised
}
