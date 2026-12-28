package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"time"

	"github.com/coder/websocket"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/auth"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/transport/noisews"
)

const admissionWriteTimeout = 5 * time.Second

// Hold the permit through credential checks and close, but not for an authenticated stream.
func (s *Server) noiseHandler() http.HandlerFunc {
	pending := make(chan struct{}, 32)
	return func(w http.ResponseWriter, r *http.Request) {
		if !s.compatible(w, r, true) {
			return
		}
		select {
		case pending <- struct{}{}:
		default:
			http.Error(w, "too many pending connections", http.StatusServiceUnavailable)
			return
		}
		release := sync.OnceFunc(func() { <-pending })
		defer release()
		conn, request, err := acceptNetwork(w, r)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		ctx := r.Context()
		switch request.Op {
		case "pair", "ticket":
			reply := s.credentials(ctx, request)
			sendReply(ctx, conn, reply)
			_ = conn.Close(websocket.StatusNormalClosure, "")
		case "rpc", "terminal":
			var required api.PairingKind
			if request.Op == "terminal" {
				required = api.PairBrowser
			}
			s.withTicket(ctx, request.Ticket, required, func(ctx context.Context, pairing string) {
				release()
				if request.Op == "terminal" {
					s.serveTerminal(ctx, conn, pairing, mux.PaneID(request.Pane))
				} else if sendStatus(ctx, conn, http.StatusOK) {
					s.runRPC(ctx, conn)
				}
			}, func(status int) { sendStatus(ctx, conn, status) })
		default:
			sendStatus(ctx, conn, http.StatusBadRequest)
		}
	}
}

func acceptNetwork(w http.ResponseWriter, r *http.Request) (*noisews.Conn, api.NetworkOpen, error) {
	var request api.NetworkOpen
	ws, err := websocket.Accept(w, r, nil)
	if err != nil {
		return nil, request, err
	}
	ctx, cancel := context.WithTimeout(r.Context(), authReadTimeout)
	defer cancel()
	conn, err := noisews.Handshake(ctx, ws, false)
	if err != nil {
		_ = ws.CloseNow()
		return nil, request, err
	}
	conn.SetReadLimit(maxAuthBody)
	kind, data, err := conn.Read(ctx)
	if err != nil || kind != websocket.MessageText || json.Unmarshal(data, &request) != nil {
		_ = conn.CloseNow()
		return nil, request, auth.ErrDenied
	}
	return conn, request, nil
}

func (s *Server) credentials(ctx context.Context, request api.NetworkOpen) api.NetworkReply {
	if request.Op == "pair" {
		token, id, err := s.deps.Pairings.Exchange(ctx, request.Code)
		if err != nil {
			if errors.Is(err, auth.ErrDenied) {
				return api.NetworkReply{Status: http.StatusUnauthorized}
			}
			return api.NetworkReply{Status: http.StatusInternalServerError}
		}
		s.deps.Logger.Info("daemon.paired", "pairing", id)
		return api.NetworkReply{Status: http.StatusOK, ID: id, Token: token}
	}
	ticket, status := s.issueTicket(ctx, request.Token, "")
	return api.NetworkReply{Status: status, Ticket: ticket}
}

func sendStatus(ctx context.Context, conn messageConn, status int) bool {
	return sendReply(ctx, conn, api.NetworkReply{Status: status})
}

func sendReply(ctx context.Context, conn messageConn, reply api.NetworkReply) bool {
	data, err := json.Marshal(reply)
	writeCtx, cancel := context.WithTimeout(ctx, admissionWriteTimeout)
	defer cancel()
	return err == nil && conn.Write(writeCtx, websocket.MessageText, data) == nil
}
