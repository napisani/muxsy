package daemon

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/delivery"
	"github.com/napisani/muxsy/internal/pace"
	"github.com/napisani/muxsy/internal/store"
)

const (
	// waitHold is the longest one wait call holds before answering pending,
	// so a call never outlives its timeout and a restart loses little.
	waitHold = 25 * time.Second
	// waitDefault and waitLongest bound a wait's whole run.
	waitDefault = 10 * time.Minute
	waitLongest = 24 * time.Hour
	// waitKept is how long a decided wait, or one never asked again after
	// its deadline, keeps its answer.
	waitKept = 10 * time.Minute
)

var waitPoll = pace.Of(200 * time.Millisecond)

// waitSends and waitAgents are what a wait reads of the sends and agents,
// so its lifecycle tests without a Server.
type (
	waitSends interface {
		Get(id string) (delivery.Send, bool)
	}
	waitAgents interface {
		Get(id string) (agents.Agent, bool)
	}
)

// waiter answers waits on a send's turn or an agent's. It keeps each wait in
// the store, so its deadline holds across calls and restarts, and gives an
// answer only once it is saved as the wait's first, so asking again, after
// a lost reply or a restart, gives the same one.
type waiter struct {
	store  store.Waits
	sends  waitSends
	agents waitAgents
	// agentID resolves an address a caller names an agent by to its id.
	agentID func(address string) (string, error)
	logger  *slog.Logger
	now     func() time.Time
	// poll paces the checks of a held call; hold bounds how long it holds.
	poll time.Duration
	hold time.Duration
}

// waiter is the Server's, over its sends, agents and store.
func (s *Server) waiter() waiter {
	return waiter{
		store: s.deps.WaitStore, sends: s.deps.Deliverer, agents: s.deps.Agents,
		agentID: func(address string) (string, error) {
			agent, err := s.agent(address)
			return agent.ID, err
		},
		logger: s.deps.Logger, now: time.Now, poll: waitPoll, hold: waitHold,
	}
}

func (s *Server) wait(ctx context.Context, params api.WaitParams) (api.WaitResult, error) {
	if s.deps.Deliverer == nil || s.deps.Agents == nil {
		return api.WaitResult{}, &api.Error{Code: api.CodeUnsupported, Message: "this daemon tracks no agents"}
	}
	return s.waiter().wait(ctx, params)
}

// wait answers the wait params names, or a new one: at once with its id
// unless it is already decided, so its caller can resume it, deadline and
// all, if the daemon restarts; a resumed one holds up to hold for its
// answer, then answers pending.
func (w waiter) wait(ctx context.Context, params api.WaitParams) (api.WaitResult, error) {
	record, err := w.record(ctx, params)
	if err != nil {
		return api.WaitResult{}, err
	}
	hold := w.now().Add(w.hold)
	if params.WaitID == "" {
		hold = w.now()
	}
	for {
		if record.Answer != nil {
			return answered(record.ID, *record.Answer)
		}
		answer, err := w.outcome(record)
		now := w.now()
		if err == nil && answer.Result == "" && !now.Before(record.Deadline) {
			answer.Result = api.WaitTimedOut
		}
		if err != nil || answer.Result != "" {
			answer.At = now
			if err != nil {
				failure := invalidParams(err)
				answer = store.Answer{Error: failure.Message, Code: failure.Code, At: now}
			}
			return w.decide(ctx, record.ID, answer)
		}
		if !now.Before(hold) {
			answer.Result = api.WaitPending
			return answered(record.ID, answer)
		}
		select {
		case <-ctx.Done():
			return api.WaitResult{}, ctx.Err()
		case <-time.After(w.poll):
		}
	}
}

// decide saves answer as the wait's, unless an earlier one stands, and gives
// the one that does. An answer that could not be saved might differ when
// asked again, so it is not given: the wait answers pending, to be asked
// again.
func (w waiter) decide(ctx context.Context, id string, answer store.Answer) (api.WaitResult, error) {
	standing, err := w.store.Decide(ctx, id, answer)
	if errors.Is(err, store.ErrNotFound) {
		return api.WaitResult{}, noWait(id)
	}
	if err != nil {
		w.logger.Warn("daemon.wait", "wait", id, "err", err.Error())
		return api.WaitResult{WaitID: id, Result: api.WaitPending, Agent: answer.Agent, State: answer.State, Reason: answer.Reason}, nil
	}
	return answered(id, standing)
}

// record resumes the wait params names, or saves a new one.
func (w waiter) record(ctx context.Context, params api.WaitParams) (store.Wait, error) {
	if params.WaitID != "" {
		record, ok, err := w.store.Get(ctx, params.WaitID)
		if err != nil {
			return store.Wait{}, err
		}
		if !ok {
			return store.Wait{}, noWait(params.WaitID)
		}
		return record, nil
	}
	record := store.Wait{Send: params.Send, Turn: params.Turn}
	switch {
	case params.Send != "":
		if _, ok := w.sends.Get(params.Send); !ok {
			return store.Wait{}, &api.Error{Code: api.CodeInvalidParams, Message: fmt.Sprintf("no send %q", params.Send)}
		}
	case params.Agent != "" && params.Turn != "":
		id, err := w.agentID(params.Agent)
		if err != nil {
			return store.Wait{}, invalidParams(err)
		}
		record.Agent = id
	default:
		return store.Wait{}, &api.Error{Code: api.CodeInvalidParams, Message: "a wait needs a send, or an agent and one of its turn ids"}
	}
	timeout := waitDefault
	if params.TimeoutSeconds != nil {
		if *params.TimeoutSeconds < 0 {
			return store.Wait{}, &api.Error{Code: api.CodeInvalidParams, Message: "a wait's timeout cannot be negative"}
		}
		timeout = time.Duration(*params.TimeoutSeconds * float64(time.Second))
	}
	now := w.now()
	record.Deadline = now.Add(min(timeout, waitLongest))
	id, err := w.store.Add(ctx, record, now, waitKept)
	record.ID = id
	return record, err
}

func noWait(id string) *api.Error {
	return &api.Error{Code: api.CodeInvalidParams, Message: fmt.Sprintf("no wait %q; a wait keeps its answer for 10 minutes", id)}
}

func answered(id string, answer store.Answer) (api.WaitResult, error) {
	if answer.Error != "" {
		code := answer.Code
		if code == 0 {
			code = api.CodeInvalidParams
		}
		return api.WaitResult{}, &api.Error{Code: code, Message: answer.Error}
	}
	return api.WaitResult{WaitID: id, Result: answer.Result, Agent: answer.Agent, State: answer.State, Reason: answer.Reason}, nil
}

// outcome is how a wait stands: an answer, or empty while it runs.
func (w waiter) outcome(record store.Wait) (store.Answer, error) {
	if record.Send != "" {
		sent, ok := w.sends.Get(record.Send)
		if !ok {
			return store.Answer{}, fmt.Errorf("send %s is gone", record.Send)
		}
		switch {
		case sent.State == delivery.Dropped, sent.State == delivery.Removed:
			return store.Answer{Result: api.WaitExited, Agent: sent.Agent, State: string(sent.State), Reason: sent.Reason}, nil
		case sent.State == delivery.Indeterminate:
			// Any later turn could be someone else's, so none answers it.
			return store.Answer{}, &api.Error{Code: api.CodeIndeterminate, Message: fmt.Sprintf("send %s is indeterminate (%s): it may not have reached the agent, so no turn is known to be its", sent.ID, sent.Reason)}
		case !sent.State.Done():
			return store.Answer{Agent: sent.Agent, State: string(sent.State), Reason: sent.Reason}, nil
		}
		agent, ok := w.agents.Get(sent.Agent)
		answer := store.Answer{Agent: sent.Agent, State: string(agent.State)}
		switch {
		case !ok || agent.State == agents.Exited:
			answer.Result, answer.State = api.WaitExited, string(agents.Exited)
		// A turn ending since the send was typed ends the send's turn,
		// even if the next has begun; coming up ready ends none.
		case agent.TurnsEnded > sent.TurnsEnded, agent.State == agents.Settled && agent.Settles > sent.Settles:
			answer.Result = api.WaitReached
		case agent.State.Asking():
			answer.Result = api.WaitNeedsInput
		}
		return answer, nil
	}
	agent, ok := w.agents.Get(record.Agent)
	answer := store.Answer{Agent: record.Agent, State: string(agent.State)}
	switch {
	case !ok || agent.State == agents.Exited:
		answer.Result, answer.State = api.WaitExited, string(agents.Exited)
	case slices.Contains(agent.Ended, record.Turn):
		answer.Result = api.WaitReached
	case agent.State.Asking():
		answer.Result = api.WaitNeedsInput
	}
	return answer, nil
}
