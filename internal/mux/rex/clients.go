package rex

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/napisani/muxsy/internal/mux"
)

// A Rex client is an app or a program connected to the server. The server
// knows which blocks each client owns but not which session an app shows, so
// a client's current session is unknown here, and a session it shows that is
// destroyed is the app's to move away from.

// appClient is one entry of client.list.
type appClient struct {
	ClientID        string `json:"client_id"`
	ConnectedAt     string `json:"connected_at"`
	ConnectionState string `json:"connection_state"`
	Info            struct {
		Kind string `json:"kind"`
	} `json:"info"`
	Principal struct {
		PID int `json:"pid"`
	} `json:"principal"`
}

// apps are the connected Rex apps: the clients that show sessions. An app
// that lost its connection stays listed until it gives up reconnecting.
func (b *Backend) apps(ctx context.Context) ([]appClient, error) {
	var listed struct {
		Clients list[appClient] `json:"clients"`
	}
	err := b.call(ctx, false, "", "client.list", struct{}{}, &listed)
	if exitCode(err) == exitUnreachable {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var apps []appClient
	for _, client := range listed.Clients {
		if client.Info.Kind == "app" && client.ConnectionState != "lost" {
			apps = append(apps, client)
		}
	}
	return apps, nil
}

// Clients lists the connected apps, with no Session: see above.
func (b *Backend) Clients(ctx context.Context) ([]mux.Client, error) {
	apps, err := b.apps(ctx)
	if err != nil {
		return nil, err
	}
	clients := make([]mux.Client, 0, len(apps))
	for _, app := range apps {
		connected, _ := time.Parse(time.RFC3339Nano, app.ConnectedAt)
		clients = append(clients, mux.Client{ID: mux.ClientID(app.ClientID), PID: app.Principal.PID, Activity: connected.UnixNano()})
	}
	return clients, nil
}

// PaneClient is the app that owns pane's block, which it took when it showed
// the block's session; else the only app connected.
func (b *Backend) PaneClient(ctx context.Context, pane mux.PaneID) (mux.ClientID, error) {
	apps, err := b.apps(ctx)
	if err != nil {
		return "", err
	}
	var current view
	if err := b.call(ctx, false, string(pane), "session.view", struct{}{}, &current); err != nil {
		return "", err
	}
	connected := make(map[string]bool, len(apps))
	for _, app := range apps {
		connected[app.ClientID] = true
	}
	for _, w := range current.Windows {
		for _, l := range w.Layers {
			for _, block := range l.Blocks {
				if block.BlockID == string(pane) && connected[block.Owner] {
					return mux.ClientID(block.Owner), nil
				}
			}
		}
	}
	if len(apps) == 1 {
		return mux.ClientID(apps[0].ClientID), nil
	}
	return "", fmt.Errorf("%s: %w", pane, mux.ErrNoClient)
}

// CurrentSession is unknown for a Rex app, so a removal never moves one away
// first: the app shows another session itself.
func (b *Backend) CurrentSession(context.Context, mux.ClientID) (mux.SessionID, error) {
	return "", nil
}

// SwitchClient asks the app to show session, as its Go to Session action does.
func (b *Backend) SwitchClient(ctx context.Context, client mux.ClientID, session mux.SessionID) error {
	params := map[string]any{"client_id": client, "action": "session.select", "args": map[string]any{"session_id": session}}
	return b.call(ctx, false, "", "client.perform", params, nil)
}

// ShowPeerSession asks the app to show a session of another host's Rex
// server, which the app reaches itself when its hosts list names it.
func (b *Backend) ShowPeerSession(ctx context.Context, client mux.ClientID, session mux.SessionID, window mux.WindowID) error {
	args := map[string]any{"session_id": session}
	if window != "" {
		args["window_id"] = window
	}
	return b.call(ctx, false, "", "client.perform", map[string]any{"client_id": client, "action": "session.select", "args": args}, nil)
}

// PeerHosts are the labels of the user's Rex hosts, which the app reaches.
func (b *Backend) PeerHosts(ctx context.Context) ([]string, error) {
	output, err := b.run(ctx, false, "hosts", "--json")
	if err != nil {
		return nil, err
	}
	var listed struct {
		Hosts list[struct {
			Label string `json:"label"`
		}] `json:"hosts"`
	}
	if err := json.Unmarshal(output, &listed); err != nil {
		return nil, fmt.Errorf("read rex hosts: %w", err)
	}
	labels := make([]string, 0, len(listed.Hosts))
	for _, host := range listed.Hosts {
		labels = append(labels, host.Label)
	}
	return labels, nil
}

// SelectWindow makes window the one its session shows, in every app.
func (b *Backend) SelectWindow(ctx context.Context, window mux.WindowID) error {
	session, err := b.targetSession(ctx, "window", string(window))
	if err != nil {
		return err
	}
	return b.call(ctx, false, session, "session.focus_window", map[string]any{"session_id": session, "window_id": window}, nil)
}
