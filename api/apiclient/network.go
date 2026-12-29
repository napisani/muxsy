package apiclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"time"

	"github.com/coder/websocket"
	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/transport/noisews"
)

// networkTransport reaches daemons' network listeners directly: a proxy
// taken from the environment must never see a token. It is shared, so idle
// connections are reused and expire.
var networkTransport = &http.Transport{Proxy: nil, IdleConnTimeout: 30 * time.Second}

func networkHTTP() *http.Client { return &http.Client{Transport: networkTransport} }

// Remote is a daemon's network listener: at Address, or at Socket, a local
// unix socket that an ssh tunnel forwards to it.
type Remote struct {
	Address string
	Socket  string
}

func (r Remote) client() *http.Client {
	if r.Socket == "" {
		return networkHTTP()
	}
	return &http.Client{Transport: &http.Transport{
		Proxy:             nil,
		DisableKeepAlives: true,
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			var dialer net.Dialer
			return dialer.DialContext(ctx, "unix", r.Socket)
		},
	}}
}

func (r Remote) host() string {
	if r.Socket == "" {
		return r.Address
	}
	return "muxsy"
}

// Reach is what `muxsy daemon ensure --json` prints: how to reach a daemon.
type Reach struct {
	Port  int      `json:"port"`
	Proto string   `json:"proto"`
	Caps  []string `json:"caps"`
	Host  string   `json:"host"`
	// Multiplexer is as Hello's.
	Multiplexer  string            `json:"multiplexer,omitempty"`
	Capabilities *api.Capabilities `json:"capabilities,omitempty"`
}

// ErrNotPaired is a daemon refusing this host's code or token.
var ErrNotPaired = errors.New("the daemon refused the pairing")

// post sends body as JSON to the daemon at remote and decodes its answer.
func post[B, A any](ctx context.Context, remote Remote, path, token string, body B, answer *A) error {
	payload, err := json.Marshal(body)
	if err != nil {
		return err
	}
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://"+remote.host()+path, bytes.NewReader(payload))
	if err != nil {
		return err
	}
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set(api.ProtocolHeader, api.Current.String())
	if token != "" {
		request.Header.Set("Authorization", "Bearer "+token)
	}
	response, err := remote.client().Do(request)
	if err != nil {
		return err
	}
	defer response.Body.Close()
	switch response.StatusCode {
	case http.StatusOK:
		return json.NewDecoder(response.Body).Decode(answer)
	case http.StatusUnauthorized:
		return ErrNotPaired
	case http.StatusUpgradeRequired:
		daemon, _ := api.ParseProtocol(response.Header.Get(api.ProtocolHeader))
		return &api.MismatchError{Client: api.Current, Daemon: daemon, Host: response.Header.Get(api.HostHeader)}
	}
	message, _ := io.ReadAll(io.LimitReader(response.Body, 512))
	return fmt.Errorf("%s: %s: %s", path, response.Status, bytes.TrimSpace(message))
}

// Pair exchanges a pairing code minted by the daemon at remote for this
// host's token.
func Pair(ctx context.Context, remote Remote, code string) (api.PairToken, error) {
	if remote.Socket == "" {
		_, reply, _, err := openNetwork(ctx, remote, api.NetworkOpen{Op: "pair", Code: code})
		return api.PairToken{ID: reply.ID, Token: reply.Token}, err
	}
	var token api.PairToken
	err := post(ctx, remote, api.PairPath, "", api.PairExchange{Code: code}, &token)
	return token, err
}

// DialNetwork connects to the daemon at remote as the host token was paired
// for. The token buys a single-use ticket, so it never appears in a URL.
func DialNetwork(ctx context.Context, remote Remote, token string) (*Client, error) {
	ticket, err := Ticket(ctx, remote, token)
	if err != nil {
		return nil, err
	}
	if remote.Socket == "" {
		conn, _, version, err := openNetwork(ctx, remote, api.NetworkOpen{Op: "rpc", Ticket: ticket})
		if err != nil {
			return nil, err
		}
		client := newClient(conn)
		client.Daemon = version
		return client, nil
	}
	return dialRPC(ctx, remote.client(), "ws://"+remote.host()+api.RPCPath+"?ticket="+url.QueryEscape(ticket))
}

// Ticket buys, with the host's token, a ticket for one WebSocket to remote.
func Ticket(ctx context.Context, remote Remote, token string) (string, error) {
	if remote.Socket == "" {
		_, reply, _, err := openNetwork(ctx, remote, api.NetworkOpen{Op: "ticket", Token: token})
		return reply.Ticket, err
	}
	var ticket api.Ticket
	err := post(ctx, remote, api.TicketPath, token, struct{}{}, &ticket)
	return ticket.Ticket, err
}

// TerminalConn carries text controls and binary terminal bytes.
type TerminalConn = noisews.Conn

// DialTerminal spends a ticket for one encrypted stream of a pane of host, a
// host linked to remote, or of remote itself when host is empty.
func DialTerminal(ctx context.Context, remote Remote, ticket, host, pane string) (*TerminalConn, int, error) {
	conn, reply, _, err := openNetwork(ctx, remote, api.NetworkOpen{Op: "terminal", Ticket: ticket, Host: host, Pane: pane})
	return conn, reply.Status, err
}

func openNetwork(ctx context.Context, remote Remote, request api.NetworkOpen) (*noisews.Conn, api.NetworkReply, api.Protocol, error) {
	var reply api.NetworkReply
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	ws, version, err := upgrade(ctx, remote.client(), "ws://"+remote.host()+api.NoisePath)
	if err != nil {
		return nil, reply, version, err
	}
	keep := false
	defer func() {
		if !keep {
			_ = ws.CloseNow()
		}
	}()
	conn, err := noisews.Handshake(ctx, ws, true)
	if err != nil {
		return nil, reply, version, err
	}
	data, err := json.Marshal(request)
	if err != nil {
		return nil, reply, version, err
	}
	if err = conn.Write(ctx, websocket.MessageText, data); err != nil {
		return nil, reply, version, err
	}
	conn.SetReadLimit(4096)
	kind, data, err := conn.Read(ctx)
	if err != nil {
		return nil, reply, version, err
	}
	if kind != websocket.MessageText || json.Unmarshal(data, &reply) != nil {
		return nil, reply, version, errors.New("invalid network reply")
	}
	switch reply.Status {
	case http.StatusOK:
		if request.Op != "rpc" && request.Op != "terminal" {
			return nil, reply, version, nil
		}
		keep = true
		conn.SetReadLimit(api.MaxMessageBytes)
		return conn, reply, version, nil
	case http.StatusUnauthorized:
		return nil, reply, version, ErrNotPaired
	default:
		return nil, reply, version, fmt.Errorf("open %s: status %d", request.Op, reply.Status)
	}
}

// FetchHelloAt asks the daemon at remote to describe itself; it needs no
// pairing.
func FetchHelloAt(ctx context.Context, remote Remote) (api.Hello, error) {
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://"+remote.host()+api.HelloPath, nil)
	if err != nil {
		return api.Hello{}, err
	}
	response, err := remote.client().Do(request)
	if err != nil {
		return api.Hello{}, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return api.Hello{}, fmt.Errorf("hello: %s", response.Status)
	}
	var hello api.Hello
	return hello, json.NewDecoder(response.Body).Decode(&hello)
}
