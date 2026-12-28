package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/mux"
)

// An input waits for the screen to settle before answering, so the hash it
// returns is the screen the next input must find: one standing still for
// inputQuiet, read every inputPoll, waited on for at most inputSettle.
const (
	inputPoll   = 25 * time.Millisecond
	inputQuiet  = 100 * time.Millisecond
	inputSettle = time.Second
)

// prepareInput refuses an agent's call where it arrives, before it is
// forwarded: a person answers another agent's dialogs (ADR 0020). A command
// muxsy runs for a hook or an automation is no person either.
func (s *Server) prepareInput(ctx context.Context, params *api.InputParams) error {
	c := s.callerOf(ctx, senderOf(params.From))
	if sender := c.sender(); sender != nil {
		return &api.Error{Code: api.CodeAgentCaller, Message: fmt.Sprintf(
			"%s is an agent; only a person answers another agent's dialogs: tell your user which agent waits", sender.ID)}
	}
	if c.byDaemon {
		return &api.Error{Code: api.CodeAgentCaller, Message: "muxsy runs this command for a hook or an automation; only a person answers an agent's dialogs"}
	}
	switch {
	case params.ScreenHash == "":
		return &api.Error{Code: api.CodeInvalidParams, Message: "screen_hash is required: the one agent.read gave"}
	case (len(params.Keys) == 0) == (params.Text == ""):
		return &api.Error{Code: api.CodeInvalidParams, Message: "give keys or text, not both"}
	case strings.IndexFunc(params.Text, func(r rune) bool { return !unicode.IsPrint(r) }) >= 0:
		// A line feed in text would press Enter after the one screen check.
		return &api.Error{Code: api.CodeInvalidParams, Message: "text is typed as it is, so it holds no newline or control character; press keys for those"}
	}
	for _, key := range params.Keys {
		if !named(key) && !literal(key) {
			return &api.Error{Code: api.CodeInvalidParams, Message: fmt.Sprintf("%q is not a key agent.input presses: one of %v, or one printable character", key, api.InputKeys)}
		}
	}
	return nil
}

func named(key string) bool { return slices.Contains(api.InputKeys, key) }

func literal(key string) bool {
	r, size := utf8.DecodeRuneInString(key)
	return size == len(key) && r != utf8.RuneError && unicode.IsPrint(r)
}

// inputDetail is what the audit log keeps of an input: named keys, and of
// characters and text only how many, since a person may type a secret.
func inputDetail(params api.InputParams, result api.InputResult) string {
	pressed := make([]string, len(params.Keys))
	for index, key := range params.Keys {
		pressed[index] = "*"
		if named(key) {
			pressed[index] = key
		}
	}
	detail := "keys " + strings.Join(pressed, " ")
	if params.Text != "" {
		detail = fmt.Sprintf("text of %d characters", utf8.RuneCountInString(params.Text))
	}
	if result.Agent != "" && !result.Changed {
		detail += " (the screen did not change)"
	}
	return detail
}

// input presses keys or types text into a waiting agent's pane, when its
// screen is still the one the caller saw, and answers with the screen once
// it settles.
func (s *Server) input(ctx context.Context, params api.InputParams) (api.InputResult, error) {
	if s.deps.Capabilities != nil && !s.deps.Capabilities.AgentAnswer {
		return api.InputResult{}, api.Disabled("answering agents")
	}
	agent, err := s.agent(params.Agent)
	if err != nil {
		return api.InputResult{}, invalidParams(err)
	}
	if !agent.State.Asking() {
		return api.InputResult{}, &api.Error{Code: api.CodeNotWaiting, Message: fmt.Sprintf(
			"%s is %s and waits on nothing; agent.send messages it between turns", agent.ID, agent.State)}
	}
	engaged := time.Now()
	unlock := s.inputs.lock(agent.Pane)
	defer unlock()
	current, found := s.deps.Agents.Get(agent.ID)
	if !found || current.Pane != agent.Pane || current.PID != agent.PID {
		return api.InputResult{}, &api.Error{Code: api.CodeNoAgent, Message: "the agent run changed before the input"}
	}
	before, err := s.deps.Backend.View(ctx, agent.Pane)
	if err != nil {
		return api.InputResult{}, err
	}
	if before.Hash() != params.ScreenHash {
		return api.InputResult{}, screenChanged(s.inputResult(agent.ID, before, false))
	}
	if before.InMode {
		return api.InputResult{}, invalidParams(fmt.Errorf("%s's pane is in copy mode, which would take the keys; leave it, or type in its terminal", agent.ID))
	}
	// Until it ends, the screen's changes are the input's, not the agent
	// moving on; a failed input keeps the screen last seen.
	s.deps.Agents.Typing(agent.ID)
	left := ""
	defer func() { s.deps.Agents.Typed(agent.ID, left) }()
	inputs := inputsOf(params.Keys)
	if params.Text != "" {
		inputs = []mux.Input{{Text: params.Text}}
	}
	wrote, err := s.writeIfShown(ctx, agent.Pane, before, inputs)
	if err != nil {
		return api.InputResult{}, err
	}
	if !wrote {
		now, err := s.deps.Backend.View(ctx, agent.Pane)
		if err != nil {
			return api.InputResult{}, err
		}
		return api.InputResult{}, screenChanged(s.inputResult(agent.ID, now, false))
	}
	after, err := s.settle(ctx, agent.Pane)
	if err != nil {
		return api.InputResult{}, err
	}
	left = after.Hash()
	changed := left != before.Hash()
	// A screen-followed agent reports no answer: read it now, or a wait that
	// follows sees the question until the next poll. Keys it ignored answered
	// nothing.
	if text, ok := s.screen(agent.Pane); ok && changed {
		s.deps.Agents.ReadNow(agent.ID, text)
		s.Refresh()
	}
	// Only a person reaches here (prepareInput). They saw the agent as it was
	// when they answered: a turn it ends while the screen settles stays unread.
	s.seenAgent(agent.ID, engaged)
	return s.inputResult(agent.ID, after, changed), nil
}

// press presses keys in order: runs of named keys together, and each
// inputsOf groups keys into runs of named keys, pressed together, and
// single characters, typed as they are.
func inputsOf(keys []string) []mux.Input {
	var inputs []mux.Input
	for len(keys) > 0 {
		run := 0
		for run < len(keys) && named(keys[run]) {
			run++
		}
		if run == 0 {
			inputs, keys = append(inputs, mux.Input{Text: keys[0]}), keys[1:]
			continue
		}
		inputs, keys = append(inputs, mux.Input{Keys: keys[:run]}), keys[run:]
	}
	return inputs
}

// writeIfShown writes inputs to pane only while it shows seen, in one step
// of a multiplexer that can; another writes them as they come.
func (s *Server) writeIfShown(ctx context.Context, pane mux.PaneID, seen mux.View, inputs []mux.Input) (bool, error) {
	if guarded, err := mux.GuardedOf(s.deps.Backend); err == nil {
		return guarded.WriteIfShown(ctx, pane, seen, inputs)
	}
	for _, input := range inputs {
		var err error
		if len(input.Keys) > 0 {
			err = s.deps.Backend.Keys(ctx, pane, input.Keys)
		} else {
			err = s.deps.Backend.Type(ctx, pane, input.Text)
		}
		if err != nil {
			return true, err
		}
	}
	return true, nil
}

// settle reads pane until its screen stands still for inputQuiet, or
// inputSettle passes, and returns the last read.
func (s *Server) settle(ctx context.Context, pane mux.PaneID) (mux.View, error) {
	deadline := time.Now().Add(inputSettle)
	var last mux.View
	var since time.Time
	for {
		view, err := s.deps.Backend.View(ctx, pane)
		if err != nil {
			return mux.View{}, err
		}
		now := time.Now()
		if since.IsZero() || view.Hash() != last.Hash() {
			last, since = view, now
		}
		if now.Sub(since) >= inputQuiet || now.After(deadline) {
			return last, nil
		}
		select {
		case <-ctx.Done():
			return last, nil
		case <-time.After(inputPoll):
		}
	}
}

func (s *Server) inputResult(id string, view mux.View, changed bool) api.InputResult {
	agent, _ := s.deps.Agents.Get(id)
	return api.InputResult{Agent: id, Screen: view.Styled, ScreenHash: view.Hash(), Changed: changed, State: api.AgentState(agent.State)}
}

// screenChanged refuses an input whose screen moved on, carrying the screen
// now so the caller can look again.
func screenChanged(now api.InputResult) error {
	refusal := &api.Error{Code: api.CodeScreenChanged, Message: fmt.Sprintf("%s's screen changed since you read it; look again", now.Agent)}
	if data, err := json.Marshal(now); err == nil {
		refusal.Data = data
	}
	return refusal
}
