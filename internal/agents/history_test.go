package agents

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"
)

// treeLine is a record of a tree, "id parent kind text" with "-" for no
// parent.
func treeLine(line []byte) (Record, bool) {
	fields := strings.SplitN(string(line), " ", 4)
	if len(fields) < 4 {
		return Record{}, false
	}
	record := Record{ID: fields[0], Parent: strings.Trim(fields[1], "-")}
	switch fields[2] {
	case "ask":
		record.IsPrompt, record.Prompt = true, fields[3]
	case "say":
		record.Steps = []Step{Said(fields[3])}
	case "run":
		record.Steps = []Step{{Tool: "bash", Text: fields[3]}}
	default:
		return record, false
	}
	return record, true
}

func brief(turns []Turn) string {
	var out []string
	for _, turn := range turns {
		out = append(out, fmt.Sprintf("%s>%d>%s", turn.Prompt, len(turn.Steps), turn.Answer))
	}
	return strings.Join(out, " | ")
}

func readAll(t *testing.T, file string, limit int, read ReadRecord) []string {
	t.Helper()
	var pages []string
	for before := ""; ; {
		turns, err := ReadTurns(t.Context(), strings.NewReader(file), int64(len(file)), before, limit, read)
		if err != nil {
			t.Fatal(err)
		}
		pages = append(pages, brief(turns))
		if len(turns) == 0 || turns[0].Cursor == "" {
			return pages
		}
		before = turns[0].Cursor
	}
}

func TestTurnsAreReadFromTheEndPageByPage(t *testing.T) {
	const file = `header
a - ask one
b a say looking
c b run ls
d c say done one
x d note not a message
e x ask two
f e say done two
nonsense
g f ask three
h g run make
`
	if got := readAll(t, file, 2, treeLine); fmt.Sprint(got) != "[two>0>done two | three>1> one>2>done one]" {
		t.Fatalf("pages: %q", got)
	}
	if got := readAll(t, file, 50, treeLine); len(got) != 1 || !strings.HasPrefix(got[0], "one>2>done one | two") {
		t.Fatalf("whole: %q", got)
	}
}

// A prompt taken back leaves its branch in the file.
func TestAnAbandonedBranchIsLeftOut(t *testing.T) {
	const file = `a - ask one
b a say done one
c b ask typo
d c say what?
e b ask two
f e say done two
`
	for _, limit := range []int{1, 9} {
		if got := strings.Join(readAll(t, file, limit, treeLine), " "); strings.Contains(got, "typo") || !strings.Contains(got, "one>0>done one") {
			t.Errorf("%d at a time: %q", limit, got)
		}
	}
}

func TestALineStillBeingWrittenWaits(t *testing.T) {
	const file = "a - ask one\nb a say half a rec"
	if got := readAll(t, file, 5, treeLine); fmt.Sprint(got) != "[one>0>]" {
		t.Fatalf("read %q", got)
	}
}

// One record can be far longer than what is read at a time.
func TestAHugeRecordIsReadWhole(t *testing.T) {
	huge := strings.Repeat("x", 3<<20)
	file := "a - ask one\nb a say " + huge + "\nc b run ls\nd c say end\n"
	turns, err := ReadTurns(t.Context(), strings.NewReader(file), int64(len(file)), "", 5, treeLine)
	if err != nil || len(turns) != 1 || turns[0].Answer != "end" || turns[0].Steps[0].Text != huge {
		t.Fatalf("%d turns, %v", len(turns), err)
	}
}

func TestACursorFromElsewhereIsRefused(t *testing.T) {
	for _, before := range []string{"nonsense", "9999|a", "-1|a", "x|y"} {
		if _, err := ReadTurns(t.Context(), strings.NewReader("a - ask one\n"), 12, before, 5, treeLine); !errors.Is(err, ErrBadCursor) {
			t.Errorf("%q: %v", before, err)
		}
	}
	if _, err := TurnsBefore(nil, "4", 5); !errors.Is(err, ErrBadCursor) {
		t.Errorf("a whole document: %v", err)
	}
}

func FuzzLinesBackward(f *testing.F) {
	f.Add([]byte("one\ntwo\n\nthree"))
	f.Add([]byte("\n"))
	f.Fuzz(func(t *testing.T, file []byte) {
		var got []string
		err := linesBackward(t.Context(), bytes.NewReader(file), int64(len(file)), 0, func(offset int64, line []byte) bool {
			if !bytes.HasPrefix(file[offset:], append(bytes.Clone(line), '\n')) {
				t.Fatalf("%q is not at %d", line, offset)
			}
			got = append([]string{string(line)}, got...)
			return true
		})
		if err != nil {
			t.Fatal(err)
		}
		var want []string
		lines := strings.Split(string(file), "\n")
		for _, line := range lines[:len(lines)-1] {
			if line != "" {
				want = append(want, line)
			}
		}
		if fmt.Sprint(got) != fmt.Sprint(want) {
			t.Fatalf("got %q, want %q", got, want)
		}
	})
}

func TestAStepSaysWhatAToolWasUsedOn(t *testing.T) {
	for args, want := range map[string]string{
		`{"timeout":5,"command":"make check\nmake lint"}`: "make check\nmake lint",
		`{"offset":1,"path":"a.go"}`:                      "a.go",
		`"text(await tools.exec())"`:                      "text(await tools.exec())",
		`{"questions":[{"q":1}]}`:                         "",
		`{"command":"` + strings.Repeat("é", 2400) + `"}`: strings.Repeat("é", stepText) + "…",
	} {
		if got := ToolStep("t", json.RawMessage(args)); got.Tool != "t" || got.Text != want {
			t.Errorf("%.40s: %q", args, got.Text)
		}
	}
}

func TestTurnsMatchResultsWithinTheirPrompt(t *testing.T) {
	t.Parallel()
	turns := TurnsOf([]Record{
		{IsPrompt: true},
		{Steps: []Step{{Tool: "read", Call: "a"}, {Tool: "open", Call: "b"}}},
		{Results: map[string]string{"b": "second", "a": "first"}},
		{IsPrompt: true},
		{Results: map[string]string{"a": "unmatched"}},
		{Steps: []Step{{Tool: "read", Call: "a"}}, Results: map[string]string{"a": "third"}},
	})
	if turns[0].Steps[0].Output != "first" || turns[0].Steps[1].Output != "second" || turns[1].Steps[0].Output != "third" {
		t.Fatalf("outputs: %+v", turns)
	}
}

func TestATurnKeepsWhenItEndedAndHow(t *testing.T) {
	at := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	turns := TurnsOf([]Record{
		{At: at, Steps: []Step{Said("the end of an earlier turn")}},
		{ID: "a", At: at, IsPrompt: true, Prompt: " fix it "},
		{At: at.Add(time.Minute), Steps: []Step{{Text: "on it", Aside: true}}},
		{At: at.Add(2 * time.Minute), Outcome: Aborted},
	})
	if len(turns) != 1 || turns[0].Prompt != "fix it" || turns[0].Ended.Sub(turns[0].Began) != 2*time.Minute ||
		turns[0].Outcome != Aborted || turns[0].Answer != "" || len(turns[0].Steps) != 1 {
		t.Fatalf("%+v", turns)
	}
}
