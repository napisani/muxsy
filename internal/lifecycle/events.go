package lifecycle

import (
	"time"

	"github.com/napisani/muxsy/internal/hook"
	"github.com/napisani/muxsy/internal/host"
)

// hookTimeout is a lifecycle hook's default bound: its commands may ssh to
// another host.
const hookTimeout = 30 * time.Second

// The lifecycle Events. The present-participle ones run before the operation
// and can veto it; the others report that it happened.
var (
	SessionCreating = lifecycleEvent("session.creating", hook.Veto)
	SessionCreated  = lifecycleEvent("session.created", hook.None)
	SessionRemoving = lifecycleEvent("session.removing", hook.Veto)
	SessionRemoved  = lifecycleEvent("session.removed", hook.None)
)

// Events lists every lifecycle Event, for the engine to accept.
var Events = []hook.Spec{SessionCreating.Spec, SessionCreated.Spec, SessionRemoving.Spec, SessionRemoved.Spec}

func lifecycleEvent(name string, answer hook.Answer) hook.Event[Subject, Fields] {
	return hook.NewEvent(hook.Spec{Name: name, Answer: answer, Timeout: hookTimeout}, Subject.fields)
}

// Subject tells a hook which Session an operation concerns. PanePaths are read
// before a Session dies, since afterwards nothing can list them. A Session that
// does not exist yet has no ID and no PanePaths.
type Subject struct {
	Host      host.Name
	ID        string
	Name      string
	PanePaths []string
}

// Fields are what a lifecycle hook's ev holds.
type Fields struct {
	Host    string        `lua:"host"`
	Session SessionFields `lua:"session"`
	// Paths are the working directory of each pane.
	Paths []string `lua:"paths"`
}

// SessionFields name a session to a hook.
type SessionFields struct {
	ID   string `lua:"id"`
	Name string `lua:"name"`
}

func (s Subject) fields() Fields {
	return Fields{Host: string(s.Host), Session: SessionFields{ID: s.ID, Name: s.Name}, Paths: s.PanePaths}
}
