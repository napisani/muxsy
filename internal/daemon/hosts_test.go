package daemon_test

import (
	"context"
	"errors"
	"testing"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/daemon/daemontest"
	"github.com/napisani/muxsy/internal/mux/muxtest"
)

func TestACallNamingAnUnlinkedHostIsRefused(t *testing.T) {
	backend := muxtest.New(muxtest.Session("$1", "alpha"))
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, daemontest.Deps(t, backend, nil))
	client := dial(t, paths)
	ctx := context.Background()
	if _, err := client.CreateSession(ctx, api.SessionCreateParams{Host: "nowhere", Name: "x"}); !errors.Is(err, api.ErrUnknownHost) {
		t.Fatalf("create: %v", err)
	}
	ref := api.SessionRef{Host: "nowhere", ID: "$1"}
	if _, err := client.RemoveSession(ctx, api.SessionRemoveParams{Session: ref, Name: "alpha"}); !errors.Is(err, api.ErrUnknownHost) {
		t.Fatalf("remove: %v", err)
	}
	// Text before a "/" that names no linked host is part of a local name.
	if _, err := client.CreateSession(ctx, api.SessionCreateParams{Host: api.LocalHost, Name: "feat/x"}); err != nil {
		t.Fatalf("a local name with a slash: %v", err)
	}
}
