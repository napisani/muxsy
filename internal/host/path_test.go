package host

import (
	"path/filepath"
	"testing"
)

func TestAPathIsReadAsThisHostReadsIt(t *testing.T) {
	t.Setenv("HOME", "/home/nick")
	for dir, want := range map[string]string{
		"": "/home/nick", "~": "/home/nick", "~/code": "/home/nick/code", "/srv/app/": "/srv/app",
	} {
		if got, err := Path(dir); err != nil || got != filepath.FromSlash(want) {
			t.Errorf("%q: got %q err=%v", dir, got, err)
		}
	}
	if _, err := Path("code"); err == nil {
		t.Error("a relative path was taken")
	}
}
