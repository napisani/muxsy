package daemon

import (
	"errors"
	"os"
	"sync"
	"time"

	"github.com/napisani/muxsy/internal/agents"
)

// replyReread is the longest a working agent's reply is reused while its
// session file grows: a preview asks every few seconds, and a long file
// takes a while to read.
const replyReread = 5 * time.Second

// repliesKept bounds the cache; past it, every entry goes.
const repliesKept = 64

// replyCache keeps the last reply read from each session file, so polling
// a reply rereads a file only once it changed. The zero value is ready to
// use.
type replyCache struct {
	mu      sync.Mutex
	entries map[string]cachedReply
}

type cachedReply struct {
	size     int64
	modified time.Time
	read     time.Time
	reply    string
}

// reply is the reply of the session file at path: cached, or read with
// read. While working, a file that changed is reread at most every
// replyReread, since the reply of a turn under way is not its last yet; once
// the turn ends, a change is always read.
func (c *replyCache) reply(path string, working bool, now time.Time, read func(path string) (string, error)) (string, error) {
	info, err := os.Stat(path)
	if path == "" || err != nil {
		return read(path)
	}
	c.mu.Lock()
	cached, ok := c.entries[path]
	c.mu.Unlock()
	unchanged := cached.size == info.Size() && cached.modified.Equal(info.ModTime())
	if ok && (unchanged || (working && now.Sub(cached.read) < replyReread)) {
		return cached.reply, nil
	}
	reply, err := read(path)
	if err != nil {
		return "", err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.entries == nil || len(c.entries) >= repliesKept {
		c.entries = make(map[string]cachedReply)
	}
	c.entries[path] = cachedReply{size: info.Size(), modified: info.ModTime(), read: now, reply: reply}
	return reply, nil
}

// noReplyYet is an empty reply for an agent that has not written its session
// file, which is not a failure to read one.
func noReplyYet(reply string, err error) (string, error) {
	if errors.Is(err, agents.ErrNoTranscript) {
		return "", nil
	}
	return reply, err
}
