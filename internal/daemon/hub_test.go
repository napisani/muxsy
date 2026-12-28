package daemon

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
)

func list(names ...string) api.SessionList {
	var all []api.Session
	for index, name := range names {
		all = append(all, api.Session{ShortID: fmt.Sprintf("s%d", index+1), Name: name})
	}
	return api.SessionList{All: all}
}

func TestPastTheRingASubscriberGetsASnapshot(t *testing.T) {
	h := newHub()
	for index := range ringSize + 10 {
		h.publish(list(fmt.Sprint(index)), []api.Event{{Type: api.EventListChanged}})
	}
	if result, _ := h.subscribe(5, h.generation); result.List == nil || result.Seq != ringSize+10 {
		t.Fatalf("resume past the ring=%+v", result.Seq)
	}
	if result, _ := h.subscribe(ringSize+5, h.generation); result.List != nil || len(result.Events) != 5 {
		t.Fatalf("resume within the ring: %d events", len(result.Events))
	}
	if result, _ := h.subscribe(ringSize+5, "an earlier daemon"); result.List == nil {
		t.Fatal("a number from an earlier daemon was resumed")
	}
}

func TestOversizedReplayFallsBackToCurrentSnapshot(t *testing.T) {
	h := newHub()
	h.publish(list("start"), []api.Event{{Type: api.EventListChanged}})
	large := api.SessionList{Agents: []api.Agent{{Model: strings.Repeat("m", 32<<10)}}}
	for range 512 {
		h.publish(large, []api.Event{{Type: api.EventListChanged, List: &large}})
	}
	result, events := h.subscribe(1, h.generation)
	defer h.unsubscribe(events)
	if result.List == nil || len(result.List.Agents) != 1 || result.Seq != 513 || result.Events != nil {
		t.Fatalf("snapshot=%t seq=%d events=%d", result.List != nil, result.Seq, len(result.Events))
	}
	h.notify([]api.Event{{Type: api.EventListChanged}})
	if next := <-events; next.Seq != result.Seq+1 {
		t.Fatalf("gap after snapshot: %d", next.Seq)
	}
}

func TestEveryCursorAcrossRingWrapCanRebuildTheCurrentLocalList(t *testing.T) {
	h := newHub()
	shapes := []api.SessionList{list(), list("alpha"), list("alpha", "beta"), list("renamed", "beta"), list("renamed")}
	previous := shapes[0]
	history := []api.SessionList{previous}
	for index := 1; index <= ringSize+3; index++ {
		next := shapes[index%len(shapes)]
		events := api.Diff(previous, next)
		if len(events) != 1 {
			t.Fatalf("the fixture must change one row at a time: %v", events)
		}
		h.publish(next, events)
		history = append(history, next)
		previous = next
	}
	rows := func(list api.SessionList) []string {
		names := make([]string, 0, len(list.All))
		for _, row := range list.All {
			names = append(names, row.ShortID+"/"+row.Name)
		}
		slices.Sort(names)
		return names
	}
	latest := uint64(len(history) - 1)
	want := rows(history[latest])
	for index, known := range history {
		cursor := uint64(index)
		result, events := h.subscribe(cursor, h.generation)
		h.unsubscribe(events)
		type answer struct {
			Seq    uint64
			Replay bool
		}
		got := answer{result.Seq, result.List == nil}
		if want := (answer{latest, cursor > 0 && latest-cursor <= ringSize}); got != want {
			t.Fatalf("cursor %d: answered %+v, want %+v", cursor, got, want)
		}
		mirror := apiclient.NewMirror(known, cursor)
		if result.List != nil {
			mirror = apiclient.NewMirror(*result.List, result.Seq)
		}
		for _, event := range result.Events {
			if event.Seq != mirror.Seq()+1 {
				t.Fatalf("cursor %d: event seq=%d after %d", cursor, event.Seq, mirror.Seq())
			}
			mirror.Apply(event)
		}
		if got := rows(mirror.List()); mirror.Seq() != latest || !slices.Equal(got, want) {
			t.Fatalf("cursor %d: rebuilt %v at %d, want %v at %d", cursor, got, mirror.Seq(), want, latest)
		}
	}
}

func TestASubscriberTooFarBehindIsDropped(t *testing.T) {
	h := newHub()
	_, events := h.subscribe(0, "")
	for range subscriberBuffer + 1 {
		h.publish(list(), []api.Event{{Type: api.EventListChanged}})
	}
	for range subscriberBuffer {
		<-events
	}
	if _, open := <-events; open {
		t.Fatal("the subscriber was kept")
	}
	h.unsubscribe(events)
}

func TestASubscriptionWhoseReplyWasNotWrittenIsForgotten(t *testing.T) {
	s := New(Deps{})
	_, pump, err := s.subscribe(context.Background(), nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	pump(false)
	if len(s.hub.subscribers) != 0 {
		t.Fatalf("%d subscribers left", len(s.hub.subscribers))
	}
}
