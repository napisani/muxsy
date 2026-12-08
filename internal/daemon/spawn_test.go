package daemon_test

import (
	"context"
	"testing"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/daemon/daemontest"
	"github.com/napisani/muxsy/internal/mux/muxtest"
)

func TestASpawnIntoASessionMustNameOneOfThisHosts(t *testing.T) {
	backend := muxtest.New(muxtest.Session("$1", "alpha"))
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, daemontest.Deps(t, backend, nil))
	client := dial(t, paths)
	if _, err := client.Spawn(context.Background(), api.SpawnParams{Kind: "claude", In: "nowhere", Dir: t.TempDir()}); err == nil {
		t.Fatal("a spawn into a session that does not exist was taken")
	}
	started, err := client.Spawn(context.Background(), api.SpawnParams{Kind: "claude", In: "alpha", Dir: t.TempDir()})
	if err != nil || started.Session != "$1" {
		t.Fatalf("started=%+v err=%v", started, err)
	}
}
