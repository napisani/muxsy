package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"time"

	"github.com/coder/websocket"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
	"github.com/napisani/muxsy/internal/host"
)

// peerOpenTimeout bounds opening a peer's pane, as long as the page waits.
const peerOpenTimeout = 10 * time.Second

// relayTerminal joins conn to a stream of peer's pane. The peer checks, sizes
// and draws the pane as it does its own browsers'; this daemon only passes
// messages on, waiting for each side to take them, so a slow browser fills
// the peer's backlog rather than this daemon's memory.
func (s *Server) relayTerminal(ctx context.Context, conn messageConn, peer host.Name, pane string) {
	remote, status := s.openPeerTerminal(ctx, peer, pane)
	if remote == nil {
		sendStatus(ctx, conn, status)
		return
	}
	defer remote.CloseNow()
	s.joinTerminal(ctx, conn, remote, string(peer)+"/"+pane)
}

// joinTerminal passes messages between conn and remote, an open stream of
// target, until either ends.
func (s *Server) joinTerminal(ctx context.Context, conn, remote messageConn, target string) {
	// Ending either direction must end the other: the peer gives the pane its
	// size back only once this stream closes.
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	conn.SetReadLimit(maxTyped)
	by, opened := s.pairedHost(ctx), time.Now()
	s.auditTerminal(ctx, "terminal.open", target, by)
	if sendStatus(ctx, conn, http.StatusOK) {
		go func() {
			defer cancel()
			passMessages(ctx, remote, conn)
		}()
		go keepAlive(ctx, remote)
		passMessages(ctx, conn, remote)
	}
	s.auditTerminal(context.WithoutCancel(ctx), "terminal.close", target, fmt.Sprintf("%s after %s", by, time.Since(opened).Round(time.Second)))
	_ = conn.Close(websocket.StatusNormalClosure, "")
}

// openPeerTerminal opens peer's pane, or returns the status that says why not.
func (s *Server) openPeerTerminal(ctx context.Context, peer host.Name, pane string) (*apiclient.TerminalConn, int) {
	connection, err := s.peers.Peer(peer)
	if err != nil {
		return nil, http.StatusBadGateway
	}
	if !connection.Terminals {
		return nil, http.StatusNotImplemented
	}
	ctx, cancel := context.WithTimeout(ctx, peerOpenTimeout)
	defer cancel()
	remote, status, err := connection.OpenTerminal(ctx, pane)
	if err == nil {
		return remote, http.StatusOK
	}
	s.deps.Logger.Warn("terminal.relay", "peer", string(peer), "pane", pane, "err", err.Error())
	// A peer that refuses this daemon's pairing says nothing of the browser's.
	if status == 0 || status == http.StatusUnauthorized {
		status = http.StatusBadGateway
	}
	return nil, status
}

// passMessages writes to to what it reads from from until either fails.
func passMessages(ctx context.Context, to, from messageConn) {
	for {
		kind, data, err := from.Read(ctx)
		if err != nil || writeWithin(ctx, to, kind, data) != nil {
			return
		}
	}
}

// keepAlive tells the owner of a stream that this daemon is still there. A
// websocket ping would not do: one the owner cannot answer within five
// seconds, while it writes to a slow reader, breaks the connection.
func keepAlive(ctx context.Context, remote messageConn) {
	alive, _ := json.Marshal(api.TerminalMessage{Type: api.TerminalAlive})
	ticker := time.NewTicker(aliveInterval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
			if writeWithin(ctx, remote, websocket.MessageText, alive) != nil {
				return
			}
		}
	}
}
