package snapshot

import (
	"errors"
	"testing"
	"time"

	"github.com/napisani/muxsy/internal/mux"
)

var began = time.Date(2026, 12, 30, 9, 0, 0, 0, time.UTC)

// reads answers each Load in turn, the last one from then on.
type reads struct {
	next []Snapshot
	fail map[int]error
	made int
}

func (r *reads) Load() (Snapshot, error) {
	r.made++
	current := r.next[min(r.made, len(r.next))-1]
	return current, r.fail[r.made]
}

func running(sessions ...Session) Snapshot { return Snapshot{All: sessions} }

func in(short, pane string, dead bool) Session {
	return Session{ShortID: short, Name: "session " + short, Windows: []Window{{Panes: []Pane{{ID: pane, Dead: dead}}}}}
}

func look(t *testing.T, w *Watcher) *Sighting {
	t.Helper()
	seen, err := w.Look()
	if err != nil {
		t.Fatal(err)
	}
	return seen
}

func watching(source *reads) *Watcher { return NewWatcher(source, func() time.Time { return began }) }

func TestNothingHasLeftUntilASecondReadLacksItToo(t *testing.T) {
	whole := running(in("s1", "%1", false), in("s2", "%2", false))
	partial := running(in("s1", "%1", false))
	source := &reads{next: []Snapshot{partial, whole}}
	seen := look(t, watching(source))
	if seen.SessionLeft("s2", began) || seen.Pane("%2", began) != mux.PaneOpen {
		t.Fatal("one short answer took a running session for gone")
	}
	if len(seen.Snapshot().All) != 2 {
		t.Fatalf("the list is the short answer: %+v", seen.Snapshot().All)
	}

	source = &reads{next: []Snapshot{partial}}
	seen = look(t, watching(source))
	if !seen.SessionLeft("s2", began) || seen.Pane("%2", began) != mux.PaneLeft || seen.SessionLeft("s1", began) {
		t.Fatal("two reads without it did not settle that it left")
	}
	if source.made != 2 {
		t.Fatalf("read %d times, want 2 however much is asked", source.made)
	}
}

func TestALookThatMissesNothingReadsOnce(t *testing.T) {
	source := &reads{next: []Snapshot{running(in("s1", "%1", false))}}
	seen := look(t, watching(source))
	if seen.SessionLeft("s1", began) || seen.Pane("%1", began) != mux.PaneOpen || source.made != 1 {
		t.Fatalf("read %d times", source.made)
	}
}

func TestALookJudgesNothingNewerThanItself(t *testing.T) {
	source := &reads{next: []Snapshot{running(in("s1", "%1", true))}}
	seen := look(t, watching(source))
	later := began.Add(time.Millisecond)
	if seen.SessionLeft("s2", later) || seen.Pane("%2", later) != mux.PaneUnsure || seen.Pane("%1", later) != mux.PaneUnsure {
		t.Fatal("a look judged what came after it")
	}
	if seen.Pane("%1", began) != mux.PaneDead {
		t.Fatal("a pane kept open after its program ended is not dead")
	}
	if source.made != 1 {
		t.Fatalf("read %d times", source.made)
	}
}

func TestAFailedSecondReadSettlesNothing(t *testing.T) {
	source := &reads{next: []Snapshot{running()}, fail: map[int]error{2: errors.New("busy")}}
	seen := look(t, watching(source))
	for range 2 {
		if seen.SessionLeft("s1", began) || seen.Pane("%1", began) != mux.PaneUnsure {
			t.Fatal("a read that failed took something for gone")
		}
	}
}

func TestAPaneThatLeftIsStillNamedForItsSession(t *testing.T) {
	source := &reads{next: []Snapshot{running(in("s1", "%1", false)), running()}}
	watcher := watching(source)
	look(t, watcher)
	seen := look(t, watcher)
	if session, ok := seen.SessionOf("%1"); !ok || session.ShortID != "s1" || session.Name != "session s1" {
		t.Fatalf("session=%+v ok=%v", session, ok)
	}
	if _, ok := look(t, watcher).SessionOf("%1"); ok {
		t.Fatal("a pane two looks gone still has a session")
	}
}
