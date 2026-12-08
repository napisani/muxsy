package daemon

import (
	"context"
	"fmt"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/snapshot"
)

// previewSession reads the active pane of one of this host's Sessions.
func (s *Server) previewSession(ctx context.Context, params api.SessionPreviewParams) (api.SessionPreview, error) {
	session, err := s.own(params.Session, "")
	if err != nil {
		return api.SessionPreview{}, err
	}
	if err := checkWindow(session, params.Window); err != nil {
		return api.SessionPreview{}, err
	}
	pane, screen, err := s.deps.Backend.Preview(ctx, mux.SessionID(session.ID), mux.WindowID(params.Window))
	return api.SessionPreview{Pane: string(pane), Screen: screen}, err
}

// checkWindow refuses a window id that is not one of session's; empty names
// the window it shows.
func checkWindow(session snapshot.Session, window string) error {
	if window == "" {
		return nil
	}
	for _, candidate := range session.Windows {
		if candidate.ID == window {
			return nil
		}
	}
	return &api.Error{Code: api.CodeInvalidParams, Message: fmt.Sprintf("session %s has no window %s", snapshot.Printable(session.Name), window)}
}
