package tmux

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/napisani/muxsy/internal/mux"
)

func TestNotifyRunsOnChangesKeepsTheUsersHooksAndCleansUpAfterItself(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux -u is not installed")
	}
	ctx := context.Background()
	socket := fmt.Sprintf("muxsy-events-test-%d", os.Getpid())
	scratchServer(t, socket)
	runner := socketRunner{socket: socket}
	backend := New(runner)
	if _, _, err := backend.CreateSession(ctx, mux.SessionSpec{Name: "first", Command: []string{"sleep", "600"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := runner.Run(ctx, "tmux", "set-hook", "-g", "session-created", "display-message user-hook"); err != nil {
		t.Fatal(err)
	}
	dir, err := os.MkdirTemp("/tmp", "mxe")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	marker := filepath.Join(dir, "changed")
	touch, err := exec.LookPath("touch")
	if err != nil {
		t.Fatal(err)
	}
	command := []string{touch, "-m", marker}

	events, err := mux.EventsOf(backend)
	if err != nil {
		t.Fatal(err)
	}
	// A first Notify from another program path with the same arguments
	// stands in for a crash that left its entries behind.
	previousPath := filepath.Dir(touch) + "/./" + filepath.Base(touch)
	if _, err := events.Notify(ctx, mux.Change{Command: []string{previousPath, "-m", marker}}); err != nil {
		t.Fatal(err)
	}
	remove, err := events.Notify(ctx, mux.Change{Command: command})
	if err != nil {
		t.Fatal(err)
	}
	hooks := func() string {
		output, err := runner.Run(ctx, "tmux", "show-hooks", "-g", "session-created")
		if err != nil {
			t.Fatal(err)
		}
		return string(output)
	}
	if listed := hooks(); strings.Count(listed, marker) != 1 || !strings.Contains(listed, "user-hook") {
		t.Fatalf("hooks after two Notify calls:\n%s", listed)
	}
	ours := func() int {
		lines, err := backend.globalHooks(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return strings.Count(strings.Join(lines, "\n"), marker)
	}
	if count := ours(); count != len(changeHooks) {
		t.Fatalf("%d entries installed, want one per hook (%d)", count, len(changeHooks))
	}

	if _, _, err := backend.CreateSession(ctx, mux.SessionSpec{Name: "second", Command: []string{"sleep", "600"}}); err != nil {
		t.Fatal(err)
	}
	for deadline := time.Now().Add(3 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if _, err := os.Stat(marker); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("creating a session did not run the command")
		}
	}

	if err := remove(ctx); err != nil {
		t.Fatal(err)
	}
	if listed := hooks(); strings.Contains(listed, marker) || !strings.Contains(listed, "user-hook") {
		t.Fatalf("hooks after remove:\n%s", listed)
	}
	if count := ours(); count != 0 {
		t.Fatalf("%d entries left behind", count)
	}
}

func TestNotifyRefusesACommandTmuxWouldRequote(t *testing.T) {
	for _, command := range [][]string{{"/bin/muxsy"}, {"/bin/muxsy", "internal", "notify", "/tmp/a b/daemon.sock"}, {"/bin/muxsy", "internal", "#{pane_id}"}} {
		if _, err := New(&scriptRunner{}).Notify(context.Background(), mux.Change{Command: command}); err == nil {
			t.Fatalf("%q was accepted", command)
		}
	}
}

func TestBootIDNamesOneRunOfTheServer(t *testing.T) {
	if _, err := exec.LookPath("tmux"); err != nil {
		t.Skip("tmux -u is not installed")
	}
	ctx := context.Background()
	socket := fmt.Sprintf("muxsy-boot-test-%d", os.Getpid())
	scratchServer(t, socket)
	backend := New(socketRunner{socket: socket})
	if boot, err := backend.BootID(ctx); err != nil || boot != "" {
		t.Fatalf("no server: boot=%q err=%v", boot, err)
	}
	start := func() string {
		if _, _, err := backend.CreateSession(ctx, mux.SessionSpec{Command: []string{"sleep", "600"}}); err != nil {
			t.Fatal(err)
		}
		boot, err := backend.BootID(ctx)
		if err != nil || boot == "" {
			t.Fatalf("boot=%q err=%v", boot, err)
		}
		return boot
	}
	first := start()
	if _, err := (socketRunner{socket: socket}).Run(ctx, "tmux", "kill-server"); err != nil {
		t.Fatal(err)
	}
	if second := start(); second == first {
		t.Fatalf("a restarted server kept boot id %q", first)
	}
}
