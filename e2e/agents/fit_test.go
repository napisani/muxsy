package agents

import (
	"strings"
	"testing"
)

// A row wider than the pane is left to the terminal to wrap, and the cursor stays on the text it was
// at, as muxsy finds a composer by the cursor.
func TestFitWrapsWideRowsAndKeepsTheCursorOnItsText(t *testing.T) {
	rows := []string{"head", "", "----", "> \x1b[2mplaceholder\x1b[22m", "----", "foot"}
	for _, test := range []struct {
		name          string
		x, y          int
		width, height int
		want          string
		column, line  int
	}{
		{"wide enough", 2, 3, 20, 6, strings.Join(rows, "\r\n"), 2, 3},
		{"a placeholder wraps under the cursor", 2, 3, 8, 6, "\r\n----\r\n> \x1b[2mplaceholder\x1b[22m\r\n----\r\nfoot", 2, 2},
		{"a cursor past the first wrapped row", 10, 3, 8, 7, "head\r\n\r\n----\r\n> \x1b[2mplaceholder\x1b[22m\r\n----\r\nfoot", 2, 4},
	} {
		got, column, line := fit(rows, test.x, test.y, test.width, test.height)
		if got != test.want || column != test.column || line != test.line {
			t.Errorf("%s: %q cursor %d,%d, want %q cursor %d,%d", test.name, got, column, line, test.want, test.column, test.line)
		}
	}
	if got, _, line := fit([]string{"> two\nlines", "$ "}, 2, 1, 8, 6); got != "> two\r\nlines\r\n$ " || line != 2 {
		t.Errorf("a row with a line break: %q cursor row %d", got, line)
	}
}
