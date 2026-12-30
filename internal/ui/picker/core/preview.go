package core

import (
	"context"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/ui/present"
)

// The preview's settings, remembered between launches.
const (
	// SettingPreview is "off" while the preview is hidden.
	SettingPreview = "preview"
	// SettingPreviewText is "agent" while the preview shows the agent's last
	// reply rather than the terminal.
	SettingPreviewText = "preview_text"
)

// previewTimeout bounds one read; the next refresh tries again.
const previewTimeout = 5 * time.Second

// Preview is what an Entry showed when last read: its pane's screen, or the
// last reply of the agent a reply goes to. NoAgent says why a read for the
// reply shows the screen instead.
type Preview struct {
	Screen string
	Agent  string
	Reply  string
	// Problem is why Reply is only the last reply, not the conversation.
	Problem string
	NoAgent error
	Err     error
}

// previewKey is one Entry read one way: its screen, or its agent's reply.
type previewKey struct {
	entry   EntryKey
	shortID string
	reply   bool
}

// PreviewShown reports whether the preview is shown.
func (c *Core) PreviewShown() bool { return c.previewShown }

// PreviewReply reports whether the preview shows the agent's last reply
// rather than the terminal.
func (c *Core) PreviewReply() bool { return c.previewReply }

// TogglePreview shows or hides the preview at once; the Task remembers it
// for the next launch.
func (c *Core) TogglePreview() Task {
	c.previewShown = !c.previewShown
	value := ""
	if !c.previewShown {
		value = "off"
	}
	return c.rememberPreview(SettingPreview, value)
}

// TogglePreviewText switches the preview between the terminal and the
// agent's last reply at once; the Task remembers it for the next launch.
func (c *Core) TogglePreviewText() Task {
	c.previewReply = !c.previewReply
	value := ""
	if c.previewReply {
		value = "agent"
	}
	return c.rememberPreview(SettingPreviewText, value)
}

func (c *Core) rememberPreview(key, value string) Task {
	return func() Event { return PreviewSaved{Err: c.remember(key, value)} }
}

// LoadPreview reads what entry shows, the way the preview shows it: its
// pane's screen, or the last reply of the agent a reply to it goes to, the
// screen again when it has none. It returns nil while the preview is hidden
// or the same read is in flight.
func (c *Core) LoadPreview(entry Entry) Task {
	key := previewKey{entry: entry.Key(), shortID: entry.Session.ShortID, reply: c.previewReply}
	if !c.previewShown || c.previewing[key] {
		return nil
	}
	c.previewing[key] = true
	var noAgent error
	if key.reply {
		agent, err := c.ReplyTarget(entry)
		if err == nil {
			address := present.Qualified(agent.Host, agent.ID)
			return func() Event {
				ctx, cancel := context.WithTimeout(context.Background(), previewTimeout)
				defer cancel()
				page, err := c.deps.Daemon.History(ctx, api.HistoryParams{Agent: address})
				problem := page.Problem
				if err != nil {
					problem = err.Error()
				}
				if problem == "" {
					return PreviewLoaded{key: key, Preview: Preview{Agent: address, Reply: present.Conversation(page.Turns, time.Now())}}
				}
				// A slow record can have used up the time it had.
				ctx, cancel = context.WithTimeout(context.Background(), previewTimeout)
				defer cancel()
				read, err := c.deps.Daemon.Read(ctx, api.ReadParams{Agent: address, LastReply: true})
				return PreviewLoaded{key: key, Preview: Preview{Agent: address, Reply: read.Reply, Problem: problem, Err: err}}
			}
		}
		noAgent = err
	}
	if entry.Pane != "" {
		// The window's preview shows its active pane, which may not be the
		// agent's: read the agent's own screen.
		if agent, err := c.ReplyTarget(entry); err == nil {
			address := present.Qualified(agent.Host, agent.ID)
			return func() Event {
				ctx, cancel := context.WithTimeout(context.Background(), previewTimeout)
				defer cancel()
				read, err := c.deps.Daemon.Read(ctx, api.ReadParams{Agent: address, Colors: true})
				return PreviewLoaded{key: key, Preview: Preview{Screen: read.Screen, Err: err}}
			}
		}
	}
	session := entry.Session
	address := session.ShortID
	if address == "" {
		address = session.ID
	}
	params := api.SessionPreviewParams{Host: session.Host, Session: address, Window: key.entry.Window}
	return func() Event {
		ctx, cancel := context.WithTimeout(context.Background(), previewTimeout)
		defer cancel()
		result, err := c.deps.Daemon.Preview(ctx, params)
		return PreviewLoaded{key: key, Preview: Preview{Screen: result.Screen, NoAgent: noAgent, Err: err}}
	}
}

// ReadReply reads the last reply of the agent a reply to entry goes to.
func (c *Core) ReadReply(entry Entry) (Task, error) {
	agent, err := c.ReplyTarget(entry)
	if err != nil {
		return nil, err
	}
	address := present.Qualified(agent.Host, agent.ID)
	return func() Event {
		ctx, cancel := context.WithTimeout(context.Background(), previewTimeout)
		defer cancel()
		read, err := c.deps.Daemon.Read(ctx, api.ReadParams{Agent: address, LastReply: true})
		return ReplyRead{Reply: read.Reply, Err: err}
	}, nil
}

// PreviewOf is entry's latest read, the way the preview shows it now; false
// before the first.
func (c *Core) PreviewOf(entry Entry) (Preview, bool) {
	preview, ok := c.previews[previewKey{entry: entry.Key(), shortID: entry.Session.ShortID, reply: c.previewReply}]
	return preview, ok
}

func (c *Core) recordPreview(event PreviewLoaded) {
	if !c.previewing[event.key] {
		return
	}
	delete(c.previewing, event.key)
	c.previews[event.key] = event.Preview
}

// prunePreviews forgets the reads of Sessions no longer listed.
func (c *Core) prunePreviews() {
	listed := make(map[api.SessionRef]string, len(c.rows))
	for _, row := range c.rows {
		listed[row.Ref()] = row.ShortID
	}
	for key := range c.previewing {
		if id, ok := listed[key.entry.Ref]; !ok || id != key.shortID {
			delete(c.previewing, key)
		}
	}
	for key := range c.previews {
		if id, ok := listed[key.entry.Ref]; !ok || id != key.shortID {
			delete(c.previews, key)
		}
	}
	for ref := range c.unfolded {
		if _, ok := listed[ref]; !ok {
			delete(c.unfolded, ref)
		}
	}
}
