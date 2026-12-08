package api

import "testing"

func TestAWorktreeIsNamedAfterItsLine(t *testing.T) {
	for line, want := range map[string]string{"feat/one": "feat-one", "nick/LC-12 fix": "nick-LC-12-fix", "-x-": "x"} {
		if got := WorktreeName(line); got != want {
			t.Errorf("WorktreeName(%q)=%q, want %q", line, got, want)
		}
	}
}
