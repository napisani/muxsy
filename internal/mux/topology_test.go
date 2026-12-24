package mux

import (
	"fmt"
	"reflect"
	"slices"
	"testing"
)

func at(id string, left, top, width, height int) Pane {
	return Pane{ID: PaneID(id), Rect: &Rect{Left: left, Top: top, Width: width, Height: height}}
}

func ids(layout Layout) []string {
	var all []string
	for _, pane := range layout.Panes() {
		all = append(all, string(pane))
	}
	return all
}

func TestOnePaneIsALeaf(t *testing.T) {
	layout := Window{Panes: []Pane{at("a", 0, 0, 80, 24)}}.Layout()
	if layout.Pane != "a" || layout.First != nil {
		t.Fatalf("layout=%+v", layout)
	}
}

func TestAWindowWithNoPanesHasNoLayout(t *testing.T) {
	if layout := (Window{}).Layout(); layout.Pane != "" || layout.First != nil {
		t.Fatalf("layout=%+v", layout)
	}
}

func TestTwoPanesSideBySideSplitHorizontally(t *testing.T) {
	// 40 + border + 39 cells.
	layout := Window{Panes: []Pane{at("a", 0, 0, 40, 24), at("b", 41, 0, 39, 24)}}.Layout()
	if !layout.Horizontal || layout.Percent != 49 || !reflect.DeepEqual(ids(layout), []string{"a", "b"}) {
		t.Fatalf("layout=%+v ids=%v", layout, ids(layout))
	}
}

func TestTwoStackedPanesSplitVertically(t *testing.T) {
	layout := Window{Panes: []Pane{at("a", 0, 0, 80, 12), at("b", 0, 13, 80, 11)}}.Layout()
	if layout.Horizontal || layout.Percent != 46 || !reflect.DeepEqual(ids(layout), []string{"a", "b"}) {
		t.Fatalf("layout=%+v", layout)
	}
}

func TestPanesThatTouchSplitAsPanesWithABorderDo(t *testing.T) {
	layout := Window{Panes: []Pane{at("a", 0, 0, 40, 24), at("b", 40, 0, 40, 24)}}.Layout()
	if !layout.Horizontal || layout.Percent != 50 || !reflect.DeepEqual(ids(layout), []string{"a", "b"}) {
		t.Fatalf("layout=%+v", layout)
	}
}

func TestAnLShapedWindowNestsASplit(t *testing.T) {
	// a on the left, b above c on the right.
	layout := Window{Panes: []Pane{at("c", 41, 13, 39, 11), at("a", 0, 0, 40, 24), at("b", 41, 0, 39, 12)}}.Layout()
	if !layout.Horizontal || layout.Second == nil || layout.Second.Horizontal || layout.Second.First.Pane != "b" {
		t.Fatalf("layout=%+v", layout)
	}
	if !reflect.DeepEqual(ids(layout), []string{"a", "b", "c"}) {
		t.Fatalf("ids=%v", ids(layout))
	}
}

func TestANestedLayoutKeepsTheSameRegionsInAnyEnumerationOrder(t *testing.T) {
	for _, border := range []int{0, 1} {
		panes := []Pane{at("left", 0, 0, 28, 20), at("upper", 28+border, 0, 51, 8), at("lower", 28+border, 8+border, 51, 12-border)}
		for first := range panes {
			for second := range panes {
				if first == second {
					continue
				}
				window := Window{Panes: []Pane{panes[first], panes[second], panes[3-first-second]}}
				layout := window.Layout()
				if !layout.Horizontal || layout.Second == nil || layout.Second.Horizontal || !slices.Equal(ids(layout), []string{"left", "upper", "lower"}) {
					t.Fatalf("border=%d order=%d,%d: %+v", border, first, second, layout)
				}
			}
		}
	}
}

func TestPanesNoSplitExplainsComeBackAsAnEvenRowInScreenOrder(t *testing.T) {
	// A pinwheel: no line runs the whole way across.
	layout := Window{Panes: []Pane{at("d", 0, 11, 29, 13), at("b", 51, 0, 29, 16), at("a", 0, 0, 50, 10), at("c", 30, 17, 50, 7)}}.Layout()
	if got := ids(layout); !reflect.DeepEqual(got, []string{"a", "b", "d", "c"}) {
		t.Fatalf("ids=%v", got)
	}
	if !layout.Horizontal || layout.Percent != 75 {
		t.Fatalf("layout=%+v", layout)
	}
}

func TestPanesWithNoRectanglesComeBackAsAnEvenRowAsGiven(t *testing.T) {
	layout := Window{Panes: []Pane{{ID: "x"}, {ID: "y"}, {ID: "z"}}}.Layout()
	if got := ids(layout); !reflect.DeepEqual(got, []string{"x", "y", "z"}) {
		t.Fatalf("ids=%v", got)
	}
}

func TestATreeThatDoesNotHoldEachPaneOnceIsNotUsed(t *testing.T) {
	panes := []Pane{at("p", 0, 0, 40, 24), at("q", 41, 0, 39, 24)}
	for name, tree := range map[string]Layout{
		"a pane left out": {Pane: "p"},
		"an unknown pane": {
			Horizontal: true,
			Percent:    30,
			First:      &Layout{Pane: "p"},
			Second:     &Layout{Pane: "z"},
		},
		"a pane twice": {
			Horizontal: true,
			Percent:    30,
			First:      &Layout{Pane: "p"},
			Second:     &Layout{Pane: "p"},
		},
		"half a split": {
			Horizontal: true,
			Percent:    30,
			First:      &Layout{Pane: "p"},
		},
		"a leaf with a split": {
			Pane:       "p",
			Horizontal: true,
			First:      &Layout{Pane: "p"},
			Second:     &Layout{Pane: "q"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			layout := Window{Panes: panes, Tree: &tree}.Layout()
			if got := ids(layout); !reflect.DeepEqual(got, []string{"p", "q"}) || layout.Percent == 30 {
				t.Fatalf("layout=%+v ids=%v: the tree was used", layout, got)
			}
		})
	}
}

func TestFirstPaneIsTheFirstPaneOfTheFirstWindowOfTheSession(t *testing.T) {
	topology := Topology{Sessions: []Session{
		{ID: "$1", Windows: []Window{{Panes: []Pane{{ID: "%1"}, {ID: "%2"}}}, {Panes: []Pane{{ID: "%3"}}}}},
		{ID: "$2"},
	}}
	if pane, ok := topology.FirstPane("$1"); !ok || pane != "%1" {
		t.Fatalf("pane=%q ok=%v", pane, ok)
	}
	for _, session := range []SessionID{"$2", "$9"} {
		if _, ok := topology.FirstPane(session); ok {
			t.Errorf("%s has a first pane", session)
		}
	}
}

func TestAMultiplexersOwnTreeIsKept(t *testing.T) {
	tree := Layout{Horizontal: true, Percent: 30, First: &Layout{Pane: "p"}, Second: &Layout{Pane: "q"}}
	layout := Window{Panes: []Pane{at("q", 0, 0, 10, 10), at("p", 0, 0, 10, 10)}, Tree: &tree}.Layout()
	if layout.Percent != 30 || !reflect.DeepEqual(ids(layout), []string{"p", "q"}) {
		t.Fatalf("layout=%+v", layout)
	}
}

// Whatever rectangles and tree the multiplexer reports, a window's layout
// holds each of its panes exactly once, so a restore makes every pane.
func FuzzLayoutHoldsEveryPaneOnce(f *testing.F) {
	f.Add([]byte{2, 1, 0, 0, 40, 24, 1, 41, 0, 39, 24, 0})
	f.Add([]byte{3, 1, 0, 0, 10, 10, 1, 0, 0, 10, 10, 1, 5, 5, 1, 1, 1, 0, 0, 1})
	f.Add([]byte{4, 0, 0, 1, 2, 3, 4, 5, 1, 2, 2, 3})
	f.Fuzz(func(t *testing.T, data []byte) {
		next := func() int {
			if len(data) == 0 {
				return 0
			}
			b := data[0]
			data = data[1:]
			return int(b)
		}
		count := next()%6 + 1
		var panes []Pane
		var want []string
		for index := range count {
			pane := Pane{ID: PaneID(fmt.Sprintf("%%%d", index))}
			if next()%4 != 0 {
				pane.Rect = &Rect{Left: next() % 60, Top: next() % 40, Width: next() % 60, Height: next() % 40}
			}
			panes = append(panes, pane)
			want = append(want, string(pane.ID))
		}
		window := Window{Panes: panes}
		// A tree from the rest, which may name a pane twice or miss one.
		if next()%2 == 1 {
			leaf := func() *Layout { return &Layout{Pane: PaneID(fmt.Sprintf("%%%d", next()%(count+1)))} }
			tree := leaf()
			for range next() % 5 {
				tree = &Layout{Horizontal: next()%2 == 0, Percent: next() % 100, First: tree, Second: leaf()}
			}
			window.Tree = tree
		}
		got := ids(window.Layout())
		slices.Sort(got)
		if !slices.Equal(got, want) {
			t.Fatalf("layout panes %v, want each of %v once", got, want)
		}
	})
}
