package daemon

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// A reply is read again once its file changes: at once when its turn has
// ended, and no more often than replyReread while it is working.
func TestARepliesFileIsReadAgainOnlyOnceItChanges(t *testing.T) {
	path := filepath.Join(t.TempDir(), "session.jsonl")
	if err := os.WriteFile(path, []byte("one\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	reads := 0
	read := func(path string) (string, error) {
		reads++
		data, err := os.ReadFile(path)
		return string(data), err
	}
	var cache replyCache
	start := time.Now()
	for range 3 {
		if reply, err := cache.reply(path, true, start, read); err != nil || reply != "one\n" {
			t.Fatalf("reply=%q err=%v", reply, err)
		}
	}
	if err := os.WriteFile(path, []byte("one\ntwo\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if reply, _ := cache.reply(path, true, start.Add(time.Second), read); reply != "one\n" || reads != 1 {
		t.Fatalf("a growing file was read again at once: reply=%q reads=%d", reply, reads)
	}
	if reply, _ := cache.reply(path, true, start.Add(replyReread), read); reply != "one\ntwo\n" || reads != 2 {
		t.Fatalf("a changed file was not read again: reply=%q reads=%d", reply, reads)
	}
	if err := os.WriteFile(path, []byte("one\ntwo\nthree\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if reply, _ := cache.reply(path, false, start.Add(replyReread+time.Second), read); reply != "one\ntwo\nthree\n" || reads != 3 {
		t.Fatalf("an ended turn's reply was not read at once: reply=%q reads=%d", reply, reads)
	}
}
