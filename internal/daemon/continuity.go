package daemon

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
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

// continuity owns this host's agent identities (ADR 0036): remembering the
// conversation each run reports and giving the run its identity, whether a
// conversation runs, is starting from a resume, or is stopped, and reaching
// or starting one again. It keeps at most one run on a conversation.
type continuity struct {
	// entries and tracker may be nil on a daemon that remembers or tracks
	// no agents.
	entries  store.AgentEntries
	tracker  *agents.Tracker
	programs agents.Programs
	logger   *slog.Logger
	// paneOf is the session showing pane, and the pane's directory.
	paneOf func(pane mux.PaneID) (session api.Session, dir string, ok bool)
	// sessionNamed is this host's session called name, if it still has it.
	sessionNamed func(name string) (mux.SessionID, bool)
	// start launches a resumed agent; changed tells clients one started.
	start   func(ctx context.Context, request spawn.Request) (spawn.Result, error)
	changed func()

	// gate holds one decision at a time, from the live check to the launch
	// it allows; a caller that gives up stops waiting for it.
	gate chan struct{}
	mu   sync.Mutex
	// starting is each resumed run, by conversation, until it reports: the
	// tracker cannot tell it from a fresh agent before then.
	starting map[string]string
}

func (s *Server) newContinuity() *continuity {
	c := &continuity{
		tracker: s.deps.Agents, programs: s.deps.AgentPrograms, logger: s.deps.Logger, gate: make(chan struct{}, 1),
		paneOf: func(pane mux.PaneID) (api.Session, string, bool) {
			session, held, ok := s.hub.holding(string(pane))
			return session, held.Dir, ok
		},
		sessionNamed: func(name string) (mux.SessionID, bool) {
			current, err := s.deps.Snapshots.Load()
			if err != nil {
				return "", false
			}
			session, err := s.deps.Sessions.Resolve(name, current, s.deps.Self)
			return mux.SessionID(session.ID), err == nil
		},
		start: func(ctx context.Context, request spawn.Request) (spawn.Result, error) {
			if !s.canLaunch() {
				return spawn.Result{}, api.Disabled("agent launch")
			}
			if s.deps.Spawner == nil {
				return spawn.Result{}, &api.Error{Code: api.CodeUnsupported, Message: "this daemon starts no agents"}
			}
			return s.deps.Spawner.Spawn(ctx, request)
		},
		changed: s.Refresh,
	}
	// A nil store.AgentEntries in the interface would not compare equal to nil.
	if s.deps.AgentEntries != nil {
		c.entries = s.deps.AgentEntries
	}
	return c
}

// resumeStart is where a resumed agent goes and what it is told first:
// session In (a short id or name) when set, else the session its latest run
// was in; when that session is gone, a new session called Name, or the
// agent's own session name.
type resumeStart struct {
	Tuning        agents.Tuning
	In, Name      string
	Prompt, Cause string
}

// errLiveRun is a resume of an agent whose conversation a run has open, and
// errStopped a send to an identity no run has open.
var (
	errLiveRun = errors.New("already runs")
	errStopped = errors.New("is stopped")
)

// observe remembers the conversation event reports, and gives the run that
// reported it its identity. A run muxsy launched brings its initiator and
// labels to an identity new to them (ADR 0038).
func (c *continuity) observe(ctx context.Context, event agents.Event) {
	if c.entries == nil || c.tracker == nil || event.Session == "" {
		return
	}
	conversation := agents.Conversation{ID: event.Session, Transcript: event.Transcript}
	if !agents.CanResume(c.programs[event.Agent], conversation) {
		return
	}
	sighting := store.AgentSighting{Kind: event.Agent, Conversation: conversation, At: time.Now()}
	if filepath.IsAbs(event.Dir) {
		sighting.Dir = event.Dir
	}
	if session, dir, ok := c.paneOf(event.Pane); ok {
		if session.ShortID != "" {
			sighting.Session, sighting.SessionName = session.ShortID, session.Name
		}
		// Not every agent reports its directory; the pane's is where it started.
		if sighting.Dir == "" && filepath.IsAbs(dir) {
			sighting.Dir = dir
		}
	}
	if run, ok := c.tracker.OnPane(event.Pane); ok && run.Kind == event.Agent && run.Session == event.Session {
		sighting.Run = run.ID
		sighting.Initiator, sighting.Labels = run.Initiator, run.Labels
		if run.Plan != nil {
			sighting.Initiator, sighting.Labels = run.Plan.Initiator, run.Plan.Labels
		}
	}
	entry, err := c.entries.Remember(ctx, sighting)
	if err != nil {
		c.logger.Warn("daemon.remember_agent", "kind", string(event.Agent), "err", err.Error())
		return
	}
	run, identified := c.tracker.Identify(event.Pane, event.Agent, event.Session, agents.Identified{
		Identity: entry.Short, Pinned: entry.Pinned, Initiator: entry.Initiator, Labels: entry.Labels,
	})
	// A pin set before the run had an identity is the identity's from now on.
	if current, ok := c.tracker.Get(run); identified && ok && current.Pinned && !entry.Pinned {
		if err := c.entries.Pin(ctx, entry.Short, true); err != nil {
			c.logger.Warn("agent.pin", "agent", entry.Short, "err", err.Error())
		}
	}
}

// named is this host's identity called short, such as g3.
func (c *continuity) named(ctx context.Context, short string) (store.AgentEntry, error) {
	if c.entries == nil {
		return store.AgentEntry{}, &api.Error{Code: api.CodeUnsupported, Message: "this daemon remembers no agents"}
	}
	entry, found, err := c.entries.Named(ctx, short)
	if err != nil {
		return store.AgentEntry{}, err
	}
	if !found {
		return store.AgentEntry{}, invalidParams(fmt.Errorf("no agent %s", short))
	}
	return entry, nil
}

// find is the identity named short, if this host has one.
func (c *continuity) find(ctx context.Context, short string) (store.AgentEntry, bool, error) {
	if c.entries == nil {
		return store.AgentEntry{}, false, nil
	}
	return c.entries.Named(ctx, short)
}

// ofConversation is the identity of kind's conversation, if it has one.
func (c *continuity) ofConversation(ctx context.Context, kind agents.Kind, conversation string) (store.AgentEntry, bool, error) {
	if c.entries == nil {
		return store.AgentEntry{}, false, nil
	}
	return c.entries.Find(ctx, kind, conversation)
}

// ofRun is the identity whose latest run is run, if any.
func (c *continuity) ofRun(ctx context.Context, run string) (store.AgentEntry, bool, error) {
	if c.entries == nil {
		return store.AgentEntry{}, false, nil
	}
	return c.entries.ForRun(ctx, run)
}

// stoppedPage is how many identities a stopped list reads at a time.
const stoppedPage = 200

// stopped is the identities seen within api.StoppedWithin that no run has
// open and selector, when set, names, newest first, at most
// api.StoppedLimit. It reads the window page by page until it has them all.
func (c *continuity) stopped(ctx context.Context, selector *api.Selector) ([]store.AgentEntry, error) {
	if c.entries == nil {
		return nil, nil
	}
	live := c.live()
	since := time.Now().Add(-api.StoppedWithin)
	var stopped []store.AgentEntry
	var after *store.AgentEntry
	for len(stopped) < api.StoppedLimit {
		page, err := c.entries.Recent(ctx, since, after, stoppedPage)
		if err != nil {
			return nil, err
		}
		for _, entry := range page {
			if _, running := live[conversationKey(entry.Kind, entry.Conversation.ID)]; !running && len(stopped) < api.StoppedLimit && selects(selector, entry) {
				stopped = append(stopped, entry)
			}
		}
		if len(page) < stoppedPage {
			break
		}
		after = &page[len(page)-1]
	}
	return stopped, nil
}

// hold waits for the decision gate, or for ctx to end.
func (c *continuity) hold(ctx context.Context) (func(), error) {
	select {
	case c.gate <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	release := func() { <-c.gate }
	// The gate may have opened as the caller gave up.
	if err := ctx.Err(); err != nil {
		release()
		return nil, err
	}
	return release, nil
}

// resume starts entry's agent again on its conversation, refusing one a run
// has open or is starting.
func (c *continuity) resume(ctx context.Context, entry store.AgentEntry, start resumeStart) (spawn.Result, error) {
	release, err := c.hold(ctx)
	if err != nil {
		return spawn.Result{}, err
	}
	defer release()
	if run, running := c.live()[conversationKey(entry.Kind, entry.Conversation.ID)]; running {
		return spawn.Result{}, invalidParams(fmt.Errorf("%s %w as %s", entry.Short, errLiveRun, run))
	}
	return c.launch(ctx, entry, start)
}

// reach gets start.Prompt to entry's conversation: as a Send, through
// deliver, to the run that has it open, else, when wake allows, as the first
// prompt of the agent resumed. It returns the send and the run it went to.
func (c *continuity) reach(ctx context.Context, entry store.AgentEntry, start resumeStart, wake bool, deliver func(agents.Agent) (string, error)) (string, string, error) {
	release, err := c.hold(ctx)
	if err != nil {
		return "", "", err
	}
	defer release()
	if id, running := c.live()[conversationKey(entry.Kind, entry.Conversation.ID)]; running {
		run, ok := c.tracker.Get(id)
		if !ok {
			return "", "", fmt.Errorf("%s's run %s is gone", entry.Short, id)
		}
		send, err := deliver(run)
		return send, run.ID, err
	}
	if !wake {
		return "", "", invalidParams(fmt.Errorf("%s %w: send with wake to resume it with this message", entry.Short, errStopped))
	}
	result, err := c.launch(ctx, entry, start)
	return result.Send, result.Agent, err
}

// runsElsewhere reports whether a run other than except has kind's
// conversation open.
func (c *continuity) runsElsewhere(kind agents.Kind, conversation, except string) bool {
	id, running := c.live()[conversationKey(kind, conversation)]
	return running && id != except
}

func conversationKey(kind agents.Kind, conversation string) string {
	return string(kind) + "\x00" + conversation
}

// live is each conversation a run has open, or a resumed run is starting
// on, by kind, and that run.
func (c *continuity) live() map[string]string {
	live := map[string]string{}
	if c.tracker == nil {
		return live
	}
	for _, run := range c.tracker.Agents() {
		if run.Session != "" && run.State != agents.Exited {
			live[conversationKey(run.Kind, run.Session)] = run.ID
		}
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	for key, id := range c.starting {
		run, found := c.tracker.Get(id)
		if !found || run.Session != "" || run.State == agents.Exited {
			delete(c.starting, key)
			continue
		}
		live[key] = id
	}
	return live
}

// launch starts entry's agent; the caller holds the gate and has checked
// that no run has the conversation.
func (c *continuity) launch(ctx context.Context, entry store.AgentEntry, start resumeStart) (spawn.Result, error) {
	if !agents.CanResume(c.programs[entry.Kind], entry.Conversation) {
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
		AgentRequest: worktrees.AgentRequest{
			Kind: entry.Kind, Tuning: start.Tuning, Prompt: start.Prompt, Cause: start.Cause, Initiator: entry.Initiator, Labels: entry.Labels,
		},
		Dir: entry.Dir, Resume: &entry.Conversation,
	}
	target := entry.Session
	if start.In != "" {
		target = start.In
	}
	if session, ok := c.sessionOf(target); ok {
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
	result, err := c.start(ctx, request)
	if result.Agent != "" {
		c.mu.Lock()
		if c.starting == nil {
			c.starting = map[string]string{}
		}
		c.starting[conversationKey(entry.Kind, entry.Conversation.ID)] = result.Agent
		c.mu.Unlock()
	}
	if err == nil {
		c.changed()
	}
	return result, err
}

func (c *continuity) sessionOf(name string) (mux.SessionID, bool) {
	if name == "" {
		return "", false
	}
	return c.sessionNamed(name)
}
