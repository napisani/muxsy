package daemon

import (
	"context"
	"testing"

	"github.com/napisani/muxsy/api"
)

func TestPluginSelectionBelongsToTheLocalOperator(t *testing.T) {
	calls := 0
	s := &Server{deps: Deps{ManagePlugins: func(api.PluginParams) (api.PluginStatus, error) {
		calls++
		return api.PluginStatus{}, nil
	}}}
	browser := context.WithValue(t.Context(), pairingKindKey{}, api.PairBrowser)
	peer := context.WithValue(t.Context(), pairingKindKey{}, api.PairPeer)
	local := context.WithValue(t.Context(), peerKey{}, []int{123})
	rollback := api.PluginParams{Action: "rollback", ID: "example.demo"}
	for _, ctx := range []context.Context{browser, peer, t.Context()} {
		if _, err := s.managePlugins(ctx, rollback); err == nil {
			t.Fatal("accepted nonlocal change")
		}
	}
	if _, err := s.managePlugins(peer, api.PluginParams{}); err == nil {
		t.Fatal("disclosed selection to peer")
	}
	if _, err := s.managePlugins(browser, api.PluginParams{}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.managePlugins(local, rollback); err != nil {
		t.Fatal(err)
	}
	if calls != 2 {
		t.Fatalf("got %d authorized calls", calls)
	}
}
