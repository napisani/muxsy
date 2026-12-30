package sqlite_test

import (
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/napisani/muxsy/internal/store"
	"github.com/napisani/muxsy/internal/store/sqlite/sqlitetest"
)

func TestPinnedWidgetsKeepTheirOrderTheirStateAndALimit(t *testing.T) {
	t.Parallel()
	pinned := sqlitetest.Open(t).PinnedWidgets()
	first := store.PinnedWidget{ID: "A", Title: "Deploys", HTML: "<p>d</p>", Data: json.RawMessage(`{}`), State: json.RawMessage(`{}`), Identity: "g3", Pinned: time.UnixMilli(1000)}
	second := store.PinnedWidget{ID: "B", Title: "Notes", HTML: "<p>n</p>", Data: json.RawMessage(`null`), State: json.RawMessage(`{}`), Pinned: time.UnixMilli(2000)}
	for _, widget := range []store.PinnedWidget{second, first} {
		if err := pinned.Put(t.Context(), widget, 2); err != nil {
			t.Fatal(err)
		}
	}
	first.State, first.Version = json.RawMessage(`{"seen":true}`), 1
	if err := pinned.Put(t.Context(), first, 2); err != nil {
		t.Fatalf("a change to a pinned widget counts as one more: %v", err)
	}
	if err := pinned.Put(t.Context(), store.PinnedWidget{ID: "C", Pinned: time.UnixMilli(3000)}, 2); !errors.Is(err, store.ErrLimit) {
		t.Fatalf("a third widget on a host that keeps two: %v", err)
	}
	listed, err := pinned.List(t.Context())
	if err != nil || len(listed) != 2 || listed[0].ID != "A" || string(listed[0].State) != `{"seen":true}` || listed[0].Identity != "g3" || listed[1].ID != "B" {
		t.Fatalf("listed %+v: %v", listed, err)
	}
	if err := pinned.Remove(t.Context(), "A"); err != nil {
		t.Fatal(err)
	}
	if err := pinned.Remove(t.Context(), "A"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("removing a widget that is gone: %v", err)
	}
}
