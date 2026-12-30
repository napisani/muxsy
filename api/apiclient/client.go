package apiclient

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"syscall"

	"github.com/coder/websocket"

	"github.com/napisani/muxsy/api"
)

// ErrNoDaemon reports that nothing is listening on the daemon's socket.
var ErrNoDaemon = errors.New("no muxsy daemon is running")

type messageConn interface {
	Read(context.Context) (websocket.MessageType, []byte, error)
	Write(context.Context, websocket.MessageType, []byte) error
	Close(websocket.StatusCode, string) error
	CloseNow() error
}

// Client is one WebSocket connection to a daemon. Calls may run
// concurrently; one reader routes each response to the call that awaits it.
type Client struct {
	conn messageConn
	// Daemon is the protocol the daemon answered the upgrade with.
	Daemon api.Protocol

	mu      sync.Mutex
	next    int64
	pending map[string]chan api.Response
	// events receives a subscription's notifications; nil without one.
	events chan api.Event
	// done closes when the connection fails or closes; readErr says why.
	done    chan struct{}
	readErr error
}

func newClient(conn messageConn) *Client {
	client := &Client{conn: conn, pending: make(map[string]chan api.Response), done: make(chan struct{})}
	go client.read()
	return client
}

func (c *Client) read() {
	for {
		_, data, err := c.conn.Read(context.Background())
		if err != nil {
			c.mu.Lock()
			c.readErr = err
			c.mu.Unlock()
			close(c.done)
			return
		}
		var message struct {
			api.Response
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if json.Unmarshal(data, &message) != nil {
			continue
		}
		if message.Method == api.MethodEvent {
			c.deliver(message.Params)
			continue
		}
		c.mu.Lock()
		waiting := c.pending[string(message.ID)]
		delete(c.pending, string(message.ID))
		c.mu.Unlock()
		if waiting != nil {
			waiting <- message.Response
		}
	}
}

// eventBuffer bounds the events a slow subscriber may fall behind by; past
// it the subscription ends, and the subscriber resumes from its last event.
const eventBuffer = 1024

// ErrEventsLost reports a subscription that fell too far behind.
var ErrEventsLost = errors.New("fell behind the daemon's events; subscribe again")

func (c *Client) deliver(params json.RawMessage) {
	var event api.Event
	if json.Unmarshal(params, &event) != nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.events == nil {
		return
	}
	select {
	case c.events <- event:
	default:
		// The daemon keeps sending on this connection, so it is closed
		// rather than reused for a new subscription.
		close(c.events)
		c.events = nil
		go c.conn.CloseNow()
	}
}

// Subscription is the stream of Events after a SubscribeResult.
type Subscription struct {
	client *Client
	events chan api.Event
}

// Subscribe starts the connection's one subscription, resuming as params ask
// when the daemon still can.
func (c *Client) Subscribe(ctx context.Context, params api.SubscribeParams) (api.SubscribeResult, *Subscription, error) {
	events := make(chan api.Event, eventBuffer)
	c.mu.Lock()
	if c.events != nil {
		c.mu.Unlock()
		return api.SubscribeResult{}, nil, errors.New("this connection already has a subscription")
	}
	c.events = events
	c.mu.Unlock()
	var result api.SubscribeResult
	if err := c.Call(ctx, api.MethodSubscribe, params, &result); err != nil {
		c.mu.Lock()
		c.events = nil
		c.mu.Unlock()
		return api.SubscribeResult{}, nil, err
	}
	return result, &Subscription{client: c, events: events}, nil
}

// Next waits for the next Event.
func (s *Subscription) Next(ctx context.Context) (api.Event, error) {
	select {
	case event, ok := <-s.events:
		if !ok {
			return api.Event{}, ErrEventsLost
		}
		return event, nil
	case <-s.client.done:
		s.client.mu.Lock()
		defer s.client.mu.Unlock()
		return api.Event{}, fmt.Errorf("connection to the daemon lost: %w", s.client.readErr)
	case <-ctx.Done():
		return api.Event{}, ctx.Err()
	}
}

// unixHTTP sends every request to the socket, whatever the URL's host.
func unixHTTP(socket string) *http.Client {
	return &http.Client{Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var dialer net.Dialer
			return dialer.DialContext(ctx, "unix", socket)
		},
	}}
}

// Dial connects to the daemon listening on socket.
func Dial(ctx context.Context, socket string) (*Client, error) {
	return dialUnix(ctx, socket, api.RPCPath)
}

func dialUnix(ctx context.Context, socket, path string) (*Client, error) {
	client, err := dialRPC(ctx, unixHTTP(socket), "ws://muxsy"+path)
	if errors.Is(err, syscall.ENOENT) || errors.Is(err, syscall.ECONNREFUSED) {
		return nil, fmt.Errorf("%w at %s", ErrNoDaemon, socket)
	}
	return client, err
}

// DialMCP connects to the private socket as the bundled MCP adapter.
func DialMCP(ctx context.Context, socket string) (*Client, error) {
	return dialUnix(ctx, socket, api.MCPPath)
}

// dialRPC opens the JSON-RPC WebSocket at url, refusing a daemon on another
// major protocol with a MismatchError that names its host.
func dialRPC(ctx context.Context, httpClient *http.Client, url string) (*Client, error) {
	conn, version, err := upgrade(ctx, httpClient, url)
	if err != nil {
		return nil, err
	}
	conn.SetReadLimit(api.MaxMessageBytes)
	client := newClient(conn)
	client.Daemon = version
	return client, nil
}

func upgrade(ctx context.Context, httpClient *http.Client, url string) (*websocket.Conn, api.Protocol, error) {
	conn, response, err := websocket.Dial(ctx, url, &websocket.DialOptions{
		HTTPClient: httpClient,
		HTTPHeader: http.Header{api.ProtocolHeader: {api.Current.String()}},
	})
	if response != nil && response.Body != nil {
		_ = response.Body.Close()
	}
	if err != nil {
		if response != nil && response.StatusCode == http.StatusUpgradeRequired {
			daemon, _ := api.ParseProtocol(response.Header.Get(api.ProtocolHeader))
			return nil, api.Protocol{}, &api.MismatchError{Client: api.Current, Daemon: daemon, Host: response.Header.Get(api.HostHeader)}
		}
		if errors.Is(err, syscall.ENOENT) || errors.Is(err, syscall.ECONNREFUSED) {
			return nil, api.Protocol{}, err
		}
		return nil, api.Protocol{}, fmt.Errorf("connect to the muxsy daemon: %w", err)
	}
	version, _ := api.ParseProtocol(response.Header.Get(api.ProtocolHeader))
	return conn, version, nil
}

// Notify tells the daemon on socket that the multiplexer changed.
func Notify(ctx context.Context, socket string) error {
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://muxsy"+api.NotifyPath, nil)
	if err != nil {
		return err
	}
	response, err := unixHTTP(socket).Do(request)
	if err != nil {
		return err
	}
	return response.Body.Close()
}

// FetchHello asks the daemon on socket to describe itself, whatever protocol
// it speaks.
func FetchHello(ctx context.Context, socket string) (api.Hello, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://muxsy"+api.HelloPath, nil)
	if err != nil {
		return api.Hello{}, err
	}
	client := unixHTTP(socket)
	defer client.CloseIdleConnections()
	response, err := client.Do(request)
	if err != nil {
		if errors.Is(err, syscall.ENOENT) || errors.Is(err, syscall.ECONNREFUSED) {
			return api.Hello{}, fmt.Errorf("%w at %s", ErrNoDaemon, socket)
		}
		return api.Hello{}, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return api.Hello{}, fmt.Errorf("hello: %s", response.Status)
	}
	var hello api.Hello
	if err := json.NewDecoder(response.Body).Decode(&hello); err != nil {
		return api.Hello{}, fmt.Errorf("hello: %w", err)
	}
	return hello, nil
}

func (c *Client) Close() error { return c.conn.Close(websocket.StatusNormalClosure, "") }

// Call sends method with params and decodes the result into result, which
// may be nil. A daemon error is returned as *Error.
//
// CONTRACT: encoding/json encodes params and decodes into result, which
// take any value; a method cannot have type parameters.
func (c *Client) Call(ctx context.Context, method string, params, result any) error {
	request := api.Request{JSONRPC: "2.0", Method: method}
	if params != nil {
		encoded, err := json.Marshal(params)
		if err != nil {
			return fmt.Errorf("%s: %w", method, err)
		}
		request.Params = encoded
	}
	answer := make(chan api.Response, 1)
	c.mu.Lock()
	c.next++
	request.ID = json.RawMessage(strconv.FormatInt(c.next, 10))
	c.pending[string(request.ID)] = answer
	c.mu.Unlock()
	defer func() {
		c.mu.Lock()
		delete(c.pending, string(request.ID))
		c.mu.Unlock()
	}()
	payload, err := json.Marshal(request)
	if err != nil {
		return fmt.Errorf("%s: %w", method, err)
	}
	if err := c.conn.Write(ctx, websocket.MessageText, payload); err != nil {
		return fmt.Errorf("%s: %w", method, err)
	}
	var response api.Response
	select {
	case response = <-answer:
	case <-c.done:
		c.mu.Lock()
		defer c.mu.Unlock()
		return fmt.Errorf("%s: connection to the daemon lost: %w", method, c.readErr)
	case <-ctx.Done():
		return fmt.Errorf("%s: %w", method, ctx.Err())
	}
	if response.Error != nil {
		return response.Error
	}
	if result == nil {
		return nil
	}
	if err := json.Unmarshal(response.Result, result); err != nil {
		return fmt.Errorf("%s: malformed result: %w", method, err)
	}
	return nil
}

// ListSessions is session.list.
func (c *Client) ListSessions(ctx context.Context) (api.SessionList, error) {
	var list api.SessionList
	err := c.Call(ctx, api.MethodSessionList, nil, &list)
	return list, err
}

// EnrichSession is session.enrich.
// HostOf is the linked host a qualified address such as "supermicro/s2"
// names, or empty for the daemon's own: a prefix is a host only when the
// daemon links it, as the daemon reads addresses.
func (c *Client) HostOf(ctx context.Context, address string) (string, error) {
	prefix, _, qualified := strings.Cut(address, "/")
	if !qualified || prefix == api.LocalHost {
		return "", nil
	}
	list, err := c.ListSessions(ctx)
	if err != nil {
		return "", err
	}
	for _, state := range list.HostStates {
		if state.Name == prefix {
			return prefix, nil
		}
	}
	return "", nil
}

func (c *Client) AgentKinds(ctx context.Context, params api.AgentKindsParams) (api.AgentKinds, error) {
	var result api.AgentKinds
	err := c.Call(ctx, api.MethodAgentKinds, params, &result)
	return result, err
}

// AgentSkills is agent.skills.
func (c *Client) AgentSkills(ctx context.Context, params api.AgentSkillsParams) (api.AgentSkills, error) {
	var result api.AgentSkills
	err := c.Call(ctx, api.MethodAgentSkills, params, &result)
	return result, err
}

// AgentModels is agent.models.
func (c *Client) AgentModels(ctx context.Context, params api.AgentModelsParams) (api.AgentModels, error) {
	var result api.AgentModels
	err := c.Call(ctx, api.MethodAgentModels, params, &result)
	return result, err
}

func (c *Client) EnrichSession(ctx context.Context, params api.SessionEnrichParams) (api.SessionEnrichResult, error) {
	var result api.SessionEnrichResult
	err := c.Call(ctx, api.MethodSessionEnrich, params, &result)
	return result, err
}

func (c *Client) RefreshMetadata(ctx context.Context) (api.MetadataRefresh, error) {
	var result api.MetadataRefresh
	err := c.Call(ctx, api.MethodRefreshMetadata, struct{}{}, &result)
	return result, err
}

func (c *Client) RecoverPane(ctx context.Context, params api.RecoverParams) (api.Recovered, error) {
	var result api.Recovered
	err := c.Call(ctx, api.MethodSessionRecover, params, &result)
	return result, err
}

// PreviewSession is session.preview.
func (c *Client) PreviewSession(ctx context.Context, params api.SessionPreviewParams) (api.SessionPreview, error) {
	var result api.SessionPreview
	err := c.Call(ctx, api.MethodSessionPreview, params, &result)
	return result, err
}

// SessionCheckout is session.checkout.
func (c *Client) SessionCheckout(ctx context.Context, params api.SessionCheckoutParams) (api.SessionCheckoutResult, error) {
	var result api.SessionCheckoutResult
	err := c.Call(ctx, api.MethodSessionCheckout, params, &result)
	return result, err
}

// CacheSession is session.cache.
func (c *Client) CacheSession(ctx context.Context, params api.SessionCacheParams) error {
	return c.Call(ctx, api.MethodSessionCache, params, nil)
}

// RegisterClient is client.register.
func (c *Client) RegisterClient(ctx context.Context, params api.ClientRegisterParams) (api.ClientRegisterResult, error) {
	var result api.ClientRegisterResult
	err := c.Call(ctx, api.MethodClientRegister, params, &result)
	return result, err
}

// SwitchClient is client.switch.
func (c *Client) SwitchClient(ctx context.Context, params api.ClientSwitchParams) error {
	return c.Call(ctx, api.MethodClientSwitch, params, nil)
}

// Send is agent.send.
func (c *Client) Send(ctx context.Context, params api.SendParams) (api.Send, error) {
	var send api.Send
	err := c.Call(ctx, api.MethodSend, params, &send)
	return send, err
}

// SendStatus is agent.send_status.
func (c *Client) SendStatus(ctx context.Context, params api.SendStatusParams) (api.Send, error) {
	var send api.Send
	err := c.Call(ctx, api.MethodSendStatus, params, &send)
	return send, err
}

// Queue is agent.queue.
func (c *Client) Queue(ctx context.Context, params api.QueueParams) (api.Queue, error) {
	var queue api.Queue
	err := c.Call(ctx, api.MethodQueue, params, &queue)
	return queue, err
}

// Unsend is agent.unsend.
func (c *Client) Unsend(ctx context.Context, params api.UnsendParams) (api.Send, error) {
	var send api.Send
	err := c.Call(ctx, api.MethodUnsend, params, &send)
	return send, err
}

// Wait is agent.wait.
func (c *Client) Wait(ctx context.Context, params api.WaitParams) (api.WaitResult, error) {
	var result api.WaitResult
	err := c.Call(ctx, api.MethodWait, params, &result)
	return result, err
}

// Read is agent.read.
func (c *Client) Read(ctx context.Context, params api.ReadParams) (api.ReadResult, error) {
	var result api.ReadResult
	err := c.Call(ctx, api.MethodRead, params, &result)
	return result, err
}

// History is agent.history.
func (c *Client) History(ctx context.Context, params api.HistoryParams) (api.History, error) {
	var result api.History
	err := c.Call(ctx, api.MethodHistory, params, &result)
	return result, err
}

// Input is agent.input.
func (c *Client) Input(ctx context.Context, params api.InputParams) (api.InputResult, error) {
	var result api.InputResult
	err := c.Call(ctx, api.MethodInput, params, &result)
	return result, err
}

// Mark is agent.mark.
func (c *Client) Mark(ctx context.Context, params api.MarkParams) (api.MarkResult, error) {
	var result api.MarkResult
	err := c.Call(ctx, api.MethodMark, params, &result)
	return result, err
}

// RemoveNamed removes the session called name, or with that short id, as
// host/name for another host's, as a person names it.
func (c *Client) RemoveNamed(ctx context.Context, name string, caller api.Caller) (api.Removed, error) {
	list, err := c.ListSessions(ctx)
	if err != nil {
		return api.Removed{}, err
	}
	for _, session := range list.All {
		prefix := ""
		if session.Ref().Remote() {
			prefix = session.Host + "/"
		}
		if name != prefix+session.Name && name != prefix+session.ShortID {
			continue
		}
		removed, err := c.RemoveSession(ctx, api.SessionRemoveParams{Session: session.Ref(), Name: session.Name, Caller: caller})
		if err == nil && removed.Failure != "" {
			err = errors.New(removed.Failure)
		}
		return removed, err
	}
	return api.Removed{}, fmt.Errorf("session %q not found", name)
}

// Spawn is agent.spawn.
func (c *Client) Spawn(ctx context.Context, params api.SpawnParams) (api.Spawned, error) {
	var result api.Spawned
	err := c.Call(ctx, api.MethodSpawn, params, &result)
	return result, err
}

// Fork is agent.fork.
func (c *Client) Stopped(ctx context.Context, params api.StoppedParams) (api.Stopped, error) {
	var result api.Stopped
	err := c.Call(ctx, api.MethodStopped, params, &result)
	return result, err
}

func (c *Client) Resume(ctx context.Context, params api.ResumeParams) (api.Spawned, error) {
	var result api.Spawned
	err := c.Call(ctx, api.MethodResume, params, &result)
	return result, err
}

func (c *Client) Fork(ctx context.Context, params api.ForkParams) (api.Spawned, error) {
	var result api.Spawned
	err := c.Call(ctx, api.MethodFork, params, &result)
	return result, err
}

func (c *Client) RestartAgent(ctx context.Context, params api.RestartParams) (api.Restarted, error) {
	var result api.Restarted
	err := c.Call(ctx, api.MethodRestart, params, &result)
	return result, err
}

// SubmitFeedback records feedback locally if the host has opted in.
func (c *Client) SubmitFeedback(ctx context.Context, p api.FeedbackParams) error {
	return c.Call(ctx, api.MethodFeedbackSubmit, p, nil)
}

// RecordToolIntent stores an MCP tool call's purpose and outcome locally.
func (c *Client) RecordToolIntent(ctx context.Context, p api.ToolIntentParams) error {
	return c.Call(ctx, api.MethodFeedbackIntent, p, nil)
}

// AuditQuery is audit.query.
func (c *Client) AuditQuery(ctx context.Context, filter api.AuditFilter) ([]api.AuditEntry, error) {
	var entries []api.AuditEntry
	err := c.Call(ctx, api.MethodAuditQuery, filter, &entries)
	return entries, err
}

// SwitchSession is session.switch.
func (c *Client) SwitchSession(ctx context.Context, params api.SessionSwitchParams) error {
	return c.Call(ctx, api.MethodSessionSwitch, params, nil)
}

// CreateSession is session.create.
func (c *Client) CreateSession(ctx context.Context, params api.SessionCreateParams) (api.Created, error) {
	var created api.Created
	err := c.Call(ctx, api.MethodSessionCreate, params, &created)
	return created, err
}

// SetSession is session.set.
func (c *Client) SetSession(ctx context.Context, params api.SessionSetParams) error {
	return c.Call(ctx, api.MethodSessionSet, params, nil)
}

// UIConfig returns the UI's Lua block as a JSON object, empty when unset.
func (c *Client) UIConfig(ctx context.Context, ui string) (json.RawMessage, error) {
	var config json.RawMessage
	err := c.Call(ctx, api.MethodUIConfig, api.UIGetParams{UI: ui}, &config)
	return config, err
}

// UIGet is ui.get: the settings the client called ui keeps.
func (c *Client) UIGet(ctx context.Context, ui string) (map[string]string, error) {
	var settings map[string]string
	err := c.Call(ctx, api.MethodUIGet, api.UIGetParams{UI: ui}, &settings)
	return settings, err
}

// UISet is ui.set.
func (c *Client) UISet(ctx context.Context, ui, key, value string) error {
	return c.Call(ctx, api.MethodUISet, api.UISetParams{UI: ui, Key: key, Value: value}, nil)
}

// RemoveSession is session.remove.
func (c *Client) RemoveSession(ctx context.Context, params api.SessionRemoveParams) (api.Removed, error) {
	var removed api.Removed
	err := c.Call(ctx, api.MethodSessionRemove, params, &removed)
	return removed, err
}

// RepoList is repo.list.
func (c *Client) RepoList(ctx context.Context, params api.RepoListParams) (api.Repos, error) {
	var result api.Repos
	err := c.Call(ctx, api.MethodRepoList, params, &result)
	return result, err
}

// RepoStatus is repo.status.
func (c *Client) RepoStatus(ctx context.Context, params api.RepoParams) (api.Repo, error) {
	var result api.Repo
	err := c.Call(ctx, api.MethodRepoStatus, params, &result)
	return result, err
}

// RepoTrust is repo.trust.
func (c *Client) RepoTrust(ctx context.Context, params api.RepoTrustParams) (api.Repo, error) {
	var result api.Repo
	err := c.Call(ctx, api.MethodRepoTrust, params, &result)
	return result, err
}

// RepoOpen is repo.open.
func (c *Client) RepoOpen(ctx context.Context, params api.RepoOpenParams) (api.RepoOpened, error) {
	var result api.RepoOpened
	err := c.Call(ctx, api.MethodRepoOpen, params, &result)
	return result, err
}

// WorktreeList is worktree.list.
func (c *Client) WorktreeList(ctx context.Context, params api.WorktreeListParams) (api.Worktrees, error) {
	var result api.Worktrees
	err := c.Call(ctx, api.MethodWorktreeList, params, &result)
	return result, err
}

// WorktreeCreate is worktree.create.
func (c *Client) WorktreeCreate(ctx context.Context, params api.WorktreeCreateParams) (api.WorktreeCreated, error) {
	var result api.WorktreeCreated
	err := c.Call(ctx, api.MethodWorktreeCreate, params, &result)
	return result, err
}

// WorktreeRemove is worktree.remove.
func (c *Client) WorktreeRemove(ctx context.Context, params api.WorktreeRemoveParams) (api.WorktreeRemoved, error) {
	var result api.WorktreeRemoved
	err := c.Call(ctx, api.MethodWorktreeRemove, params, &result)
	return result, err
}

// WorktreeMerge is worktree.merge.
func (c *Client) WorktreeMerge(ctx context.Context, params api.WorktreeMergeParams) (api.WorktreeMerged, error) {
	var result api.WorktreeMerged
	err := c.Call(ctx, api.MethodWorktreeMerge, params, &result)
	return result, err
}

// WorktreeAdopt is worktree.adopt.
func (c *Client) WorktreeAdopt(ctx context.Context, params api.WorktreeAdoptParams) (api.Worktrees, error) {
	var result api.Worktrees
	err := c.Call(ctx, api.MethodWorktreeAdopt, params, &result)
	return result, err
}

// WorktreePrune is worktree.prune.
func (c *Client) WorktreePrune(ctx context.Context, params api.WorktreePruneParams) (api.WorktreePruned, error) {
	var result api.WorktreePruned
	err := c.Call(ctx, api.MethodWorktreePrune, params, &result)
	return result, err
}

// RestoreRun is restore.run.
func (c *Client) RestoreRun(ctx context.Context, params api.RestoreRunParams) (api.RestoreReport, error) {
	var result api.RestoreReport
	if required := params.RequiredProtocol(); c.Daemon.Before(required) {
		return result, &api.MismatchError{Client: required, Daemon: c.Daemon}
	}
	err := c.Call(ctx, api.MethodRestoreRun, params, &result)
	return result, err
}

// RestoreDiscard is restore.discard.
func (c *Client) RestoreDiscard(ctx context.Context, params api.RestoreDiscardParams) error {
	return c.Call(ctx, api.MethodRestoreDiscard, params, nil)
}

// WorktreeSetup is worktree.setup.
func (c *Client) WorktreeSetup(ctx context.Context, params api.WorktreeSetupParams) (api.WorktreeSetup, error) {
	var result api.WorktreeSetup
	err := c.Call(ctx, api.MethodWorktreeSetup, params, &result)
	return result, err
}

// WorktreeSetupDone is worktree.setup_done.
func (c *Client) WorktreeSetupDone(ctx context.Context, params api.WorktreeSetupDoneParams) error {
	return c.Call(ctx, api.MethodWorktreeSetupDone, params, nil)
}
