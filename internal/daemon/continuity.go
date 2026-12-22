package daemon

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/spawn"
	"github.com/napisani/muxsy/internal/store"
	"github.com/napisani/muxsy/internal/worktrees"
)

// continuity owns this host's agent identities between runs: whether each
// conversation runs, is starting from a resume, or is stopped, and starting
// one again. It keeps at most one run on a conversation.
type continuity struct {
	server *Server
	// resuming holds one decision at a time, from the live check to the
	// launch it allows.
	resuming sync.Mutex
	mu       sync.Mutex
	// starting is each resumed run, by conversation, until it reports: the
	// tracker cannot tell it from a fresh agent before then.
	starting map[string]string
}

// resumeStart is where a resumed agent goes and what it is told first:
// session In (a short id or name) when set, else the session its latest run
// was in; when that session is gone, a new session called Name, or the
// agent's own session name.
type resumeStart struct {
	In, Name      string
	Prompt, Cause string
}

// errLiveRun is a resume of an agent whose conversation a run has open.
var errLiveRun = errors.New("already runs")

// stopped is the identities seen within api.StoppedWithin that no run has
// open, newest first, at most api.StoppedLimit.
func (c *continuity) stopped(ctx context.Context) ([]store.AgentEntry, error) {
	entries := c.server.deps.AgentEntries
	if entries == nil {
		return nil, nil
	}
	live := c.live()
	// Entries with a live run are skipped, so read enough to fill the list without them.
	recent, err := entries.Recent(ctx, time.Now().Add(-api.StoppedWithin), api.StoppedLimit+len(live))
	if err != nil {
		return nil, err
	}
	var stopped []store.AgentEntry
	for _, entry := range recent {
		if _, running := live[conversationKey(entry.Kind, entry.Conversation.ID)]; !running && len(stopped) < api.StoppedLimit {
			stopped = append(stopped, entry)
		}
	}
	return stopped, nil
}

// resume starts entry's agent again on its conversation, refusing one a run
// has open or is starting.
func (c *continuity) resume(ctx context.Context, entry store.AgentEntry, start resumeStart) (spawn.Result, error) {
	c.resuming.Lock()
	defer c.resuming.Unlock()
	if run, running := c.live()[conversationKey(entry.Kind, entry.Conversation.ID)]; running {
		return spawn.Result{}, invalidParams(fmt.Errorf("%s %w as %s", entry.Short, errLiveRun, run))
	}
	return c.launch(ctx, entry, start)
}

// reach gets start.Prompt to entry's conversation: as a Send, through
// deliver, to the run that has it open, else as the first prompt of the
// agent resumed. It returns the send and the run it went to.
func (c *continuity) reach(ctx context.Context, entry store.AgentEntry, start resumeStart, deliver func(agents.Agent) (string, error)) (string, string, error) {
	c.resuming.Lock()
	defer c.resuming.Unlock()
	if id, running := c.live()[conversationKey(entry.Kind, entry.Conversation.ID)]; running {
		run, ok := c.server.deps.Agents.Get(id)
		if !ok {
			return "", "", fmt.Errorf("%s's run %s is gone", entry.Short, id)
		}
		send, err := deliver(run)
		return send, run.ID, err
	}
	result, err := c.launch(ctx, entry, start)
	return result.Send, result.Agent, err
}

func conversationKey(kind agents.Kind, conversation string) string {
	return string(kind) + "\x00" + conversation
}

// live is each conversation a run has open, or a resumed run is starting
// on, by kind, and that run.
func (c *continuity) live() map[string]string {
	live := map[string]string{}
	tracker := c.server.deps.Agents
	if tracker == nil {
		return live
	}
	for _, run := range tracker.Agents() {
		if run.Session != "" && run.State != agents.Exited {
			live[conversationKey(run.Kind, run.Session)] = run.ID
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for key, id := range c.starting {
		run, found := tracker.Get(id)
		if !found || run.Session != "" || run.State == agents.Exited {
			delete(c.starting, key)
			continue
		}
		live[key] = id
	}
	return live
}

// launch starts entry's agent; the caller holds resuming and has checked
// that no run has the conversation.
func (c *continuity) launch(ctx context.Context, entry store.AgentEntry, start resumeStart) (spawn.Result, error) {
	s := c.server
	if !s.canLaunch() {
		return spawn.Result{}, api.Disabled("agent launch")
	}
	if s.deps.Spawner == nil {
		return spawn.Result{}, &api.Error{Code: api.CodeUnsupported, Message: "this daemon starts no agents"}
	}
	if !agents.CanResume(s.deps.AgentPrograms[entry.Kind], entry.Conversation) {
		return spawn.Result{}, invalidParams(fmt.Errorf("%s: %w", entry.Short, agents.ErrNoConversation))
	}
	if transcript := entry.Conversation.Transcript; filepath.IsAbs(transcript) {
		if stat, err := os.Stat(transcript); err != nil || !stat.Mode().IsRegular() {
			return spawn.Result{}, invalidParams(fmt.Errorf("%s's saved transcript %s is unavailable", entry.Short, transcript))
		}
	}
	if stat, err := os.Stat(entry.Dir); entry.Dir == "" || err != nil || !stat.IsDir() {
		return spawn.Result{}, invalidParams(fmt.Errorf("%s's directory %q is unavailable", entry.Short, entry.Dir))
	}
	request := spawn.Request{
		AgentRequest: worktrees.AgentRequest{Kind: entry.Kind, Prompt: start.Prompt, Cause: start.Cause},
		Dir:          entry.Dir, Resume: &entry.Conversation,
	}
	target := entry.Session
	if start.In != "" {
		target = start.In
	}
	if session, ok := c.session(target); ok {
		request.In = session
	} else {
		request.Name, request.Unique = start.Name, true
		if request.Name == "" {
			request.Name = entry.SessionName
		}
		if request.Name == "" {
			request.Name = filepath.Base(entry.Dir)
		}
	}
	result, err := s.deps.Spawner.Spawn(ctx, request)
	if result.Agent != "" {
		c.mu.Lock()
		if c.starting == nil {
			c.starting = map[string]string{}
		}
		c.starting[conversationKey(entry.Kind, entry.Conversation.ID)] = result.Agent
		c.mu.Unlock()
	}
	if err == nil {
		s.Refresh()
	}
	return result, err
}

// session is the session called name, if this host still has it.
func (c *continuity) session(name string) (mux.SessionID, bool) {
	if name == "" {
		return "", false
	}
	s := c.server
	current, err := s.deps.Snapshots.Load()
	if err != nil {
		return "", false
	}
	session, err := s.deps.Sessions.Resolve(name, current, s.deps.Self)
	return mux.SessionID(session.ID), err == nil
}
