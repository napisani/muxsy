package daemon_test

import (
	"context"
	"strings"
	"testing"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/daemon/daemontest"
	"github.com/napisani/muxsy/internal/mux/muxtest"
)

func TestAClientKeepsItsOwnSettingsApartFromOthers(t *testing.T) {
	paths := daemontest.ShortPaths(t)
	deps := daemontest.Deps(t, muxtest.New(muxtest.Session("$1", "alpha")), nil)
	daemontest.Serve(t, paths, deps)
	client := dial(t, paths)
	ctx := context.Background()
	if err := client.UISet(ctx, "picker", "sort", "branch"); err != nil {
		t.Fatal(err)
	}
	if err := client.UISet(ctx, "web", "sort", "name"); err != nil {
		t.Fatal(err)
	}
	if settings, err := client.UIGet(ctx, "picker"); err != nil || len(settings) != 1 || settings["sort"] != "branch" {
		t.Fatalf("picker=%v err=%v", settings, err)
	}
	if err := client.UISet(ctx, "picker", "sort", ""); err != nil {
		t.Fatal(err)
	}
	if settings, err := client.UIGet(ctx, "picker"); err != nil || settings == nil || len(settings) != 0 {
		t.Fatalf("after removing its only setting=%v err=%v", settings, err)
	}
	if kept, err := deps.UIStore.Get(ctx, "picker"); err != nil || len(kept) != 0 {
		t.Fatal("an empty client's settings were kept")
	}
	for _, bad := range []api.UISetParams{
		{UI: "Picker", Key: "sort", Value: "x"},
		{UI: "picker", Key: "../sort", Value: "x"},
		{UI: "picker", Key: "sort", Value: strings.Repeat("x", 64<<10+1)},
	} {
		if err := client.UISet(ctx, bad.UI, bad.Key, bad.Value); err == nil {
			t.Errorf("stored %s.%s (%d bytes)", bad.UI, bad.Key, len(bad.Value))
		}
	}
}

func TestAClientHasAtMost64Settings(t *testing.T) {
	paths := daemontest.ShortPaths(t)
	daemontest.Serve(t, paths, daemontest.Deps(t, muxtest.New(muxtest.Session("$1", "alpha")), nil))
	client := dial(t, paths)
	ctx := context.Background()
	for index := range 64 {
		if err := client.UISet(ctx, "picker", "k"+strings.Repeat("x", index), "v"); err != nil {
			t.Fatal(err)
		}
	}
	if err := client.UISet(ctx, "picker", "one-more", "v"); err == nil {
		t.Fatal("a 65th setting was stored")
	}
	if err := client.UISet(ctx, "picker", "k", "changed"); err != nil {
		t.Fatalf("changing a kept setting: %v", err)
	}
}
