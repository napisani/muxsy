package hook

import (
	"slices"
	"testing"
)

// counting runs no hooks and counts the payloads it was given.
type counting struct{ tables []Table }

func (c *counting) Fire(_ Spec, payloads []Table) []Result {
	c.tables = append(c.tables, payloads...)
	return make([]Result, len(payloads))
}

// thing is a payload with every kind of field a hook's ev holds.
type thing struct {
	Name   string   `lua:"name"`
	Tags   []string `lua:"tags"`
	Nested struct {
		ID string `lua:"id"`
	} `lua:"nested"`
	Hidden string
}

func TestAnEventGivesItsRunnerEachPayloadsTable(t *testing.T) {
	event := NewEvent(Spec{Name: "thing.happening"}, func(name string) thing {
		payload := thing{Name: name, Hidden: "x"}
		payload.Nested.ID = name + "1"
		return payload
	})
	if event.Fields.Name() != "thing" {
		t.Fatalf("fields=%v", event.Fields)
	}
	if results := event.Fire(nil, "a", "b"); len(results) != 2 || results[0].Veto != "" {
		t.Fatalf("a nil runner: %+v", results)
	}
	runner := &counting{}
	event.Fire(runner, "a", "b")
	table := runner.tables[1]
	tags, _ := table["tags"].([]string)
	// SAFETY: TableOf makes a nested struct a Table.
	if len(runner.tables) != 2 || table["name"] != "b" || tags == nil || len(tags) != 0 || table["nested"].(Table)["id"] != "b1" || len(table) != 3 {
		t.Fatalf("tables=%+v", runner.tables)
	}
}

// fixed holds decoded Settings.
type fixed map[string]Value

func (f fixed) Setting(name string) (Value, bool) { value, ok := f[name]; return value, ok }

func TestASettingIsReadBackAsItsType(t *testing.T) {
	names := Setting[[]string]{Name: "names"}
	if value, ok := names.Get(fixed{"names": []string{"a"}}); !ok || !slices.Equal(value, []string{"a"}) {
		t.Fatalf("value=%v ok=%v", value, ok)
	}
	if _, ok := names.Get(fixed{}); ok {
		t.Fatal("an unset setting was found")
	}
	if _, ok := names.Get(nil); ok {
		t.Fatal("a nil source has a setting")
	}
}
