package vcs

import (
	"encoding/json"
	"os"
	"testing"
)

func TestFileKindsMatchChanges(t *testing.T) {
	data, err := os.ReadFile("testdata/filekinds.json")
	if err != nil {
		t.Fatal(err)
	}
	var paths map[string]string
	if err := json.Unmarshal(data, &paths); err != nil {
		t.Fatal(err)
	}
	for path, want := range paths {
		if got := FileKind(path); got != want {
			t.Errorf("%s: got %s, want %s", path, got, want)
		}
	}
}
