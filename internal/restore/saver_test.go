package restore

import (
	"context"
	"testing"
	"time"

	"github.com/napisani/muxsy/internal/mux"
)

func layout(boot string, at time.Duration, names ...string) Saved {
	saved := Saved{BootID: boot, TakenAt: fixedTime.Add(at)}
	for _, name := range names {
		saved.Sessions = append(saved.Sessions, SavedSession{Name: name})
	}
	return saved
}

var ctx = context.Background()

const settle = 3 * time.Second

func TestALayoutIsSavedOnceItStandsStillAndAgainOnlyWhenItChanges(t *testing.T) {
	file := open(t)
	saver := NewSaver(file, settle)
	_ = saver.Keep(ctx, layout("boot-1", 0, "web"))
	if _, ok, _ := file.Current(ctx); ok {
		t.Fatal("a layout seen once was saved")
	}
	_ = saver.Keep(ctx, layout("boot-1", 5*time.Second, "web"))
	current, ok, _ := file.Current(ctx)
	if !ok || len(current.Sessions) != 1 {
		t.Fatalf("current=%+v ok=%v", current, ok)
	}
	saved := current.TakenAt
	_ = saver.Keep(ctx, layout("boot-1", 10*time.Second, "web"))
	if current, _, _ = file.Current(ctx); !current.TakenAt.Equal(saved) {
		t.Fatal("an unchanged layout was saved again")
	}
	_ = saver.Keep(ctx, layout("boot-1", 15*time.Second, "web", "api"))
	_ = saver.Keep(ctx, layout("boot-1", 20*time.Second, "web", "api"))
	if current, _, _ = file.Current(ctx); len(current.Sessions) != 2 {
		t.Fatalf("current=%+v", current)
	}
}

func TestAChangeThatDoesNotStandStillIsNotSaved(t *testing.T) {
	file := open(t)
	saver := NewSaver(file, settle)
	_ = saver.Keep(ctx, layout("boot-1", 0, "web", "api"))
	_ = saver.Keep(ctx, layout("boot-1", 5*time.Second, "web", "api"))
	// A shutdown ends sessions one by one; the server is gone before any of
	// these stands still.
	_ = saver.Keep(ctx, layout("boot-1", 6*time.Second, "web"))
	_ = saver.Keep(ctx, layout("boot-1", 7*time.Second))
	current, _, _ := file.Current(ctx)
	if len(current.Sessions) != 2 {
		t.Fatalf("a passing change was saved: %+v", current)
	}
}

func TestAnEmptyServerOrNoServerSavesNothing(t *testing.T) {
	file := open(t)
	saver := NewSaver(file, settle)
	for index := range 3 {
		_ = saver.Keep(ctx, layout("", time.Duration(index)*10*time.Second, "web"))
		_ = saver.Keep(ctx, layout("boot-1", time.Duration(index)*10*time.Second))
	}
	if _, ok, _ := file.Current(ctx); ok {
		t.Fatal("an empty layout was saved")
	}
}

func TestALayoutSeenOnAnotherBootStartsItsWaitAgain(t *testing.T) {
	file := open(t)
	saver := NewSaver(file, settle)
	_ = saver.Keep(ctx, layout("boot-1", 0, "web"))
	// The same layout, on the next boot, 5 s after it was first seen on the
	// last one: it has not yet stood still on this boot.
	_ = saver.Keep(ctx, layout("boot-2", 5*time.Second, "web"))
	if _, ok, _ := file.Current(ctx); ok {
		t.Fatal("a layout was saved on the strength of the last boot's wait")
	}
	_ = saver.Keep(ctx, layout("boot-2", 10*time.Second, "web"))
	if current, ok, _ := file.Current(ctx); !ok || current.BootID != "boot-2" {
		t.Fatalf("current=%+v ok=%v", current, ok)
	}
}

func TestARestartedServerPinsTheLastLayoutAndCannotOverwriteIt(t *testing.T) {
	file := open(t)
	first := NewSaver(file, settle)
	_ = first.Keep(ctx, layout("boot-1", 0, "web", "api"))
	_ = first.Keep(ctx, layout("boot-1", 5*time.Second, "web", "api"))
	// A new daemon, as after a reboot: it reads what is saved.
	second := NewSaver(file, settle)
	if err := second.Keep(ctx, layout("boot-2", time.Hour)); err != nil {
		t.Fatal(err)
	}
	previous, ok, _ := file.Previous(ctx)
	if !ok || previous.BootID != "boot-1" || len(previous.Sessions) != 2 {
		t.Fatalf("previous=%+v ok=%v", previous, ok)
	}
	if _, ok, _ := file.Current(ctx); ok {
		t.Fatal("the empty new server became the current layout")
	}
	_ = second.Keep(ctx, layout("boot-2", time.Hour+10*time.Second, "scratch"))
	_ = second.Keep(ctx, layout("boot-2", time.Hour+20*time.Second, "scratch"))
	current, _, _ := file.Current(ctx)
	previous, _, _ = file.Previous(ctx)
	if len(current.Sessions) != 1 || previous.BootID != "boot-1" {
		t.Fatalf("current=%+v previous=%+v", current, previous)
	}
}

func TestALateCaptureCannotReplaceThePinFromThePreviousBoot(t *testing.T) {
	file := open(t)
	saver := NewSaver(file, settle)
	for _, captured := range []Saved{
		layout("boot-1", 0, "editor"),
		layout("boot-1", 5*time.Second, "editor"),
		layout("boot-2", 10*time.Second, "scratch"),
		layout("boot-2", 15*time.Second, "scratch"),
		layout("boot-1", 6*time.Second, "editor"),
	} {
		if err := saver.Keep(ctx, captured); err != nil {
			t.Fatal(err)
		}
	}
	if pinned, ok, err := file.Previous(ctx); err != nil || !ok || pinned.BootID != "boot-1" {
		t.Errorf("pin after the late capture: %+v, found=%v, err=%v", pinned, ok, err)
	}
	if current, ok, err := file.Current(ctx); err != nil || !ok || current.BootID != "boot-2" {
		t.Errorf("current after the late capture: %+v, found=%v, err=%v", current, ok, err)
	}
}

func rect(left, width int) *mux.Rect { return &mux.Rect{Left: left, Width: width, Height: 24} }

func TestCaptureKeepsAWindowsSizeAndASessionTakesItsLargest(t *testing.T) {
	topology := mux.Topology{Sessions: []mux.Session{{ID: "$1", Name: "web", Windows: []mux.Window{
		{ID: "@1", Name: "a", Size: mux.Size{Width: 120, Height: 40}, Panes: []mux.Pane{{ID: "%1"}}},
		{ID: "@2", Index: 1, Name: "b", Size: mux.Size{Width: 200, Height: 30}, Panes: []mux.Pane{{ID: "%2"}}},
	}}}}
	saved := Capture(topology, "boot-1", fixedTime, func(mux.SessionID) Settings { return Settings{} }, func(mux.PaneID) *SavedAgent { return nil })
	session := saved.Sessions[0]
	if width, height := session.size(); width != 200 || height != 40 || session.Windows[0].Width != 120 {
		t.Fatalf("size=%dx%d windows=%+v", width, height, session.Windows)
	}
}

func TestCaptureReadsWindowsInOrderWithSettingsLayoutsAndAgents(t *testing.T) {
	topology := mux.Topology{Sessions: []mux.Session{
		{ID: "$1", Name: "web", Windows: []mux.Window{
			{ID: "@1", Name: "code", Active: true, Panes: []mux.Pane{
				{ID: "%1", Dir: "/src", Program: "claude", Active: true, Rect: rect(0, 40)},
				{ID: "%2", Dir: "/src", Rect: rect(41, 39)},
			}},
			{ID: "@2", Index: 1, Name: "logs", Panes: []mux.Pane{{ID: "%3", Dir: "/var/log"}}},
		}},
		{ID: "$2", Name: "notes", Windows: []mux.Window{{ID: "@4", Name: "n", Panes: []mux.Pane{{ID: "%7"}}}}},
	}}
	saved := Capture(topology, "boot-1", fixedTime, func(id mux.SessionID) Settings {
		if id == "$1" {
			return Settings{Category: "work", RemoveBlocked: "keep", Labels: map[string]string{"area": "ui"}}
		}
		return Settings{}
	}, func(pane mux.PaneID) *SavedAgent {
		if pane == "%1" {
			return &SavedAgent{Kind: "claude", Conversation: "7d1f"}
		}
		return nil
	})
	if len(saved.Sessions) != 2 || saved.Sessions[0].Name != "web" || saved.Sessions[0].Category != "work" || saved.Sessions[0].RemoveBlocked != "keep" || saved.Sessions[0].Labels["area"] != "ui" {
		t.Fatalf("sessions=%+v", saved.Sessions)
	}
	windows := saved.Sessions[0].Windows
	if len(windows) != 2 || windows[0].Name != "code" || !windows[0].Active || windows[1].Name != "logs" || windows[1].Layout.Pane.Dir != "/var/log" {
		t.Fatalf("windows=%+v", windows)
	}
	code := windows[0].Layout
	if !code.Horizontal || code.First.Pane.Agent == nil || code.First.Pane.Agent.Conversation != "7d1f" || !code.First.Pane.Active || code.Second.Pane.Dir != "/src" {
		t.Fatalf("code=%+v", code)
	}
}
