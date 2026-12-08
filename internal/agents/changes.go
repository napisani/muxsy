package agents

import (
	"slices"
	"time"

	"github.com/napisani/muxsy/internal/hook"
	"github.com/napisani/muxsy/internal/host"
	"github.com/napisani/muxsy/internal/mux"
)

// ChangeKind is a moment in an agent's life that hooks and automations hear
// of.
type ChangeKind string

const (
	// SettledChange is an agent coming to rest after a turn, with its
	// outcome; coming up ready is not a turn's end.
	SettledChange ChangeKind = "settled"
	// AskedChange is an agent waiting on an approval, a question, or what
	// its screen shows.
	AskedChange ChangeKind = "asked"
	// ExitedChange is an agent whose process or pane is gone.
	ExitedChange ChangeKind = "exited"
)

// Change is an agent reaching one of those moments.
type Change struct {
	Kind  ChangeKind
	Agent Agent
}

// heard is what Changes last reported of an agent, and enough of it to name
// the agent once it is gone.
type heard struct {
	state   State
	settles uint64
	kind    Kind
	pane    mux.PaneID
	// blocked is the turn and rest an agent last blocked in, told once.
	blocked episode
}

// episode is where an agent stood in its turns when it blocked: its starts
// and rests; told tells it from the zero value.
type episode struct {
	starts, settles uint64
	told            bool
}

// Changes returns the moments agents reached since the last call, in id
// order. Agents read back at start count as already heard of, so a restart
// reports nothing they did before it.
func (t *Tracker) Changes() []Change {
	t.mu.Lock()
	defer t.mu.Unlock()
	var changes []Change
	for id, agent := range t.agents {
		before := t.heard[id]
		now := heard{state: agent.State, settles: agent.Settles, kind: agent.Kind, pane: agent.Pane, blocked: before.blocked}
		// The next turn may have begun before this look, so a turn's end is
		// told by the count of rests and the outcome kept for it.
		if now.settles > before.settles && agent.TurnOutcome != "" {
			ended := copyAgent(agent)
			ended.Outcome = agent.TurnOutcome
			changes = append(changes, Change{Kind: SettledChange, Agent: ended})
		}
		asked := agent.State.Asking() && (agent.State != before.state || now.settles != before.settles)
		if agent.State == Blocked {
			// A screen that moves under a dialog and stands still again
			// blocks the agent again; it asked once.
			at := episode{agent.Starts, agent.Settles, true}
			asked = asked && at != before.blocked
			now.blocked = at
		}
		if asked {
			changes = append(changes, Change{Kind: AskedChange, Agent: copyAgent(agent)})
		}
		if agent.State == Exited && before.state != Exited && before.state != "" {
			changes = append(changes, Change{Kind: ExitedChange, Agent: copyAgent(agent)})
		}
		t.heard[id] = now
	}
	for id, before := range t.heard {
		if _, ok := t.agents[id]; ok {
			continue
		}
		delete(t.heard, id)
		if before.state != Exited && before.state != "" {
			changes = append(changes, Change{Kind: ExitedChange, Agent: Agent{ID: id, Kind: before.kind, Pane: before.pane, State: Exited, Since: t.now()}})
		}
	}
	slices.SortStableFunc(changes, func(a, b Change) int { return compareIDs(a.Agent.ID, b.Agent.ID) })
	return changes
}

// Moment is a Change as hooks and automations hear of it: with the host and
// the multiplexer session the agent's pane is in, and the automation whose
// prompt started the turn, if one did.
type Moment struct {
	Change
	Host    host.Name
	Session string
	Cause   string
	At      time.Time
}

// MomentFields are what an agent event's hook receives as ev.
type MomentFields struct {
	Host    string `lua:"host"`
	Agent   string `lua:"agent"`
	Kind    string `lua:"kind"`
	Session string `lua:"session"`
	Pane    string `lua:"pane"`
	// Outcome is how a turn ended: ok, aborted or errored; empty otherwise.
	Outcome string `lua:"outcome"`
	// Cause names the automation whose prompt started the turn, or is empty.
	Cause string `lua:"cause"`
	// State is the agent's: for agent.asked, awaiting_approval,
	// awaiting_input or blocked.
	State string `lua:"state"`
}

// Outcome is how the turn ended, for a settled moment; empty otherwise.
func (m Moment) Outcome() string {
	if m.Kind == SettledChange {
		return string(m.Agent.Outcome)
	}
	return ""
}

func (m Moment) fields() MomentFields {
	return MomentFields{
		Host: string(m.Host), Agent: m.Agent.ID, Kind: string(m.Agent.Kind), Session: m.Session,
		Pane: string(m.Agent.Pane), Outcome: m.Outcome(), Cause: m.Cause, State: string(m.Agent.State),
	}
}

// The agent Events, each reporting a Moment after it happened.
var (
	SettledEvent = momentEvent("agent." + string(SettledChange))
	AskedEvent   = momentEvent("agent." + string(AskedChange))
	ExitedEvent  = momentEvent("agent." + string(ExitedChange))
)

// Events lists every agent Event, for the engine to accept.
var Events = []hook.Spec{SettledEvent.Spec, AskedEvent.Spec, ExitedEvent.Spec}

// momentTimeout bounds an agent event's hook: it may run a command.
const momentTimeout = 30 * time.Second

func momentEvent(name string) hook.Event[Moment, MomentFields] {
	return hook.NewEvent(hook.Spec{Name: name, Answer: hook.None, Timeout: momentTimeout}, Moment.fields)
}

// Event is the hook Event a Moment of this kind fires.
func (k ChangeKind) Event() hook.Event[Moment, MomentFields] {
	switch k {
	case AskedChange:
		return AskedEvent
	case ExitedChange:
		return ExitedEvent
	}
	return SettledEvent
}
