package daemon

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/store"
)

// pinnedLimit is how many widgets a host's Home holds.
const pinnedLimit = 24

var errNoPinned = &api.Error{Code: api.CodeUnsupported, Message: "this daemon keeps no pinned widgets"}

// pinWidget copies a Session's widget to this host's Home. The copy keeps
// the state it had and the agent identity that made it, and nothing else of
// the Session.
func (s *Server) pinWidget(ctx context.Context, ref api.WidgetRef) (api.WidgetRef, error) {
	if ctx.Value(pairingKindKey{}) != api.PairBrowser {
		return api.WidgetRef{}, &api.Error{Code: api.CodeForbidden, Message: "pin a widget from a paired browser"}
	}
	if s.deps.Pinned == nil {
		return api.WidgetRef{}, errNoPinned
	}
	e, err := s.findWidget(ref)
	if err != nil {
		return api.WidgetRef{}, err
	}
	pinned := store.PinnedWidget{ID: rand.Text(), Revision: 1, Title: e.Title, HTML: e.HTML, Data: e.Data, State: e.State, Version: e.Version, Pinned: time.Now()}
	if s.deps.Agents != nil {
		if agent, ok := s.deps.Agents.Get(e.Run); ok {
			pinned.Identity = agent.Identity
		}
	}
	if err := s.deps.Pinned.Put(ctx, pinned, pinnedLimit); err != nil {
		if errors.Is(err, store.ErrLimit) {
			return api.WidgetRef{}, invalidParams(fmt.Errorf("Home holds up to %d widgets or 12 MiB; unpin one first", pinnedLimit))
		}
		return api.WidgetRef{}, err
	}
	return api.WidgetRef{ID: pinned.ID, Revision: 1}, nil
}

func (s *Server) unpinWidget(ctx context.Context, ref api.WidgetRef) error {
	if ctx.Value(pairingKindKey{}) != api.PairBrowser {
		return &api.Error{Code: api.CodeForbidden, Message: "unpin a widget from a paired browser"}
	}
	if s.deps.Pinned == nil {
		return errNoPinned
	}
	// An overlapping merge must not put the removed widget back.
	s.pinnedMu.Lock()
	defer s.pinnedMu.Unlock()
	if pin, ok := s.pinned(ctx, ref.ID); !ok || pin.Revision != ref.Revision {
		return errWidgetChanged
	}
	if err := s.deps.Pinned.Remove(ctx, ref.ID); err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return errWidgetChanged
		}
		return err
	}
	delete(s.pinnedErrors, ref)
	return nil
}

func (s *Server) pinnedWidgets(ctx context.Context, p api.WidgetPinnedParams) (api.WidgetList, error) {
	if s.deps.Pinned == nil {
		return api.WidgetList{}, nil
	}
	pinned, err := s.deps.Pinned.List(ctx)
	if err != nil {
		return api.WidgetList{}, err
	}
	sum := sha256.New()
	widgets := make([]api.Widget, len(pinned))
	for i, widget := range pinned {
		fmt.Fprintf(sum, "%s %d %d\n", widget.ID, widget.Revision, widget.Version)
		widgets[i] = wirePinned(widget)
	}
	out := api.WidgetList{Generation: fmt.Sprintf("%x", sum.Sum(nil)[:12])}
	if p.Since != out.Generation {
		out.Widgets = widgets
	}
	return widgetPage(out, p.Index, p.ID, p.KnownRevision)
}

// pinned is the pinned widget id names.
func (s *Server) pinned(ctx context.Context, id string) (store.PinnedWidget, bool) {
	if s.deps.Pinned == nil {
		return store.PinnedWidget{}, false
	}
	pinned, err := s.deps.Pinned.List(ctx)
	if err != nil {
		return store.PinnedWidget{}, false
	}
	for _, widget := range pinned {
		if widget.ID == id {
			return widget, true
		}
	}
	return store.PinnedWidget{}, false
}

func (s *Server) revisePinned(ctx context.Context, pin store.PinnedWidget, p api.WidgetOpenParams) (api.WidgetRef, error) {
	if p.Revision != 0 && p.Revision != pin.Revision {
		return api.WidgetRef{}, errWidgetChanged
	}
	next := widgetEntry{Widget: wirePinned(pin), Kept: pin.Kept}
	previous := next.WidgetRef
	if err := s.reviseWidget(&next, p, false, ""); err != nil {
		return api.WidgetRef{}, err
	}
	pin.Title, pin.HTML, pin.Data = next.Title, next.HTML, next.Data
	pin.Revision, pin.Updated, pin.Kept = next.Revision, next.Updated, next.Kept
	if err := s.deps.Pinned.Put(ctx, pin, pinnedLimit); err != nil {
		if errors.Is(err, store.ErrLimit) {
			return api.WidgetRef{}, invalidParams(errors.New("Home holds up to 12 MiB of widgets"))
		}
		return api.WidgetRef{}, err
	}
	delete(s.pinnedErrors, previous)
	return next.WidgetRef, nil
}

// mergePinned merges patch into a pinned widget's state.
func (s *Server) mergePinned(ctx context.Context, widget store.PinnedWidget, patch []byte) (api.WidgetState, error) {
	state, err := patchedWidgetState(widget.State, widget.Version, patch)
	if err != nil {
		return api.WidgetState{}, err
	}
	widget.State, widget.Version = state.State, state.Version
	if err := s.deps.Pinned.Put(ctx, widget, pinnedLimit); err != nil {
		if errors.Is(err, store.ErrLimit) {
			return api.WidgetState{}, invalidParams(errors.New("Home holds up to 12 MiB of widgets"))
		}
		return api.WidgetState{}, err
	}
	return state, nil
}
