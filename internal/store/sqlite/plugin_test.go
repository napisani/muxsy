package sqlite_test

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"

	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/store"
	"github.com/napisani/muxsy/internal/store/sqlite/sqlitetest"
)

func TestAPluginsSessionValuesGoWithTheSession(t *testing.T) {
	t.Parallel()
	db := sqlitetest.Open(t)
	ids, err := db.Sessions().Reconcile(t.Context(), "one", map[mux.SessionID]string{"$1": "1", "$2": "2"})
	if err != nil {
		t.Fatal(err)
	}
	values, limit := db.PluginValues(), store.PluginLimit{Values: 4, Bytes: 100}
	set := func(plugin, session, key, value string) error {
		return values.Set(t.Context(), plugin, session, key, json.RawMessage(value), limit)
	}
	for _, one := range [][4]string{{"acme.a", "", "seen", "1"}, {"acme.a", ids["$1"], "seen", "2"}, {"acme.a", ids["$2"], "seen", "3"}, {"acme.b", "", "seen", "4"}} {
		if err := set(one[0], one[1], one[2], one[3]); err != nil {
			t.Fatal(err)
		}
	}
	if err := set("acme.a", ids["$1"], "seen", "20"); err != nil {
		t.Fatal(err)
	}
	read := func(plugin, session string) string {
		value, _, err := values.Get(t.Context(), plugin, session, "seen")
		if err != nil {
			t.Fatal(err)
		}
		return string(value)
	}
	if got := []string{read("acme.a", ""), read("acme.a", ids["$1"]), read("acme.a", ids["$2"]), read("acme.b", "")}; !slices.Equal(got, []string{"1", "20", "3", "4"}) {
		t.Fatalf("each plugin and session has its own: %v", got)
	}
	if _, err := db.Sessions().Reconcile(t.Context(), "one", map[mux.SessionID]string{"$2": "2"}); err != nil {
		t.Fatal(err)
	}
	if got := []string{read("acme.a", ""), read("acme.a", ids["$1"]), read("acme.a", ids["$2"])}; !slices.Equal(got, []string{"1", "", "3"}) {
		t.Fatalf("after its session was removed: %v", got)
	}
	if err := set("acme.a", ids["$1"], "late", "1"); !errors.Is(err, store.ErrNotFound) {
		t.Fatalf("a value for a session that is gone: %v", err)
	}
	if err := set("acme.a", "", "se%n", "1"); err != nil {
		t.Fatal(err)
	}
	if keys, err := values.Keys(t.Context(), "acme.a", "", "se%"); err != nil || !slices.Equal(keys, []string{"se%n"}) {
		t.Fatalf("keys by prefix: %v %v", keys, err)
	}
	if err := set("acme.a", "", "x", `"0123456789012345678901234567890123456789012345678901234567890123456789012345678901234567890123456789"`); !errors.Is(err, store.ErrLimit) {
		t.Fatalf("past the plugin's bytes: %v", err)
	}
	if err := set("acme.a", "", "y", "1"); err != nil {
		t.Fatal(err)
	}
	if err := set("acme.a", "", "z", "1"); !errors.Is(err, store.ErrLimit) {
		t.Fatalf("past the plugin's values: %v", err)
	}
	if err := values.Set(t.Context(), "acme.a", "", "y", nil, limit); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := values.Get(t.Context(), "acme.a", "", "y"); ok || err != nil {
		t.Fatalf("a deleted value: %v %v", ok, err)
	}
}
