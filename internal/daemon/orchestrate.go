package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/delivery"
	"github.com/napisani/muxsy/internal/audit"
	"github.com/napisani/muxsy/internal/host"
	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/snapshot"
	"github.com/napisani/muxsy/internal/store"
)

// StoreBook keeps the delivery Ledger in the daemon's database, which saves
// every change before it returns. Each change also saves the agents'
// unsaved counts: a send records them as the baseline its turn is measured
// from, and a restart must not restore counts older than that. The ledger is
// also held in memory, which a change replaces once it is saved, so the
// engine reads it without the store.
type StoreBook struct {
	store  store.Deliveries
	agents *agents.Tracker

	mu     sync.Mutex
	ledger delivery.Ledger
}

// NewStoreBook resumes from the saved ledger. tracker may be nil.
func NewStoreBook(ctx context.Context, deliveries store.Deliveries, tracker *agents.Tracker) (*StoreBook, error) {
	ledger, err := deliveries.Load(ctx)
	if err != nil {
		return nil, err
	}
	return &StoreBook{store: deliveries, agents: tracker, ledger: ledger}, nil
}

func (b *StoreBook) Ledger() delivery.Ledger {
	b.mu.Lock()
	defer b.mu.Unlock()
	return delivery.Ledger{Sends: maps.Clone(b.ledger.Sends), Next: b.ledger.Next}
}

// Update has no context to take, since the engine calls it from its own
// loops, so the save is bounded by storeTimeout.
func (b *StoreBook) Update(change func(*delivery.Ledger) error) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	next := delivery.Ledger{Sends: maps.Clone(b.ledger.Sends), Next: b.ledger.Next}
	if next.Sends == nil {
		next.Sends = make(map[string]delivery.Send)
	}
	if err := change(&next); err != nil {
		return err
	}
	var saved *agents.Snapshot
	if b.agents != nil {
		if snapshot, changed := b.agents.Unsaved(); changed {
			saved = &snapshot
		}
	}
	ctx, cancel := storeContext()
	defer cancel()
	if err := b.store.Save(ctx, next, saved); err != nil {
		return err
	}
	b.ledger = next
	if saved != nil {
		b.agents.Saved(*saved)
	}
	return nil
}

// agent finds the agent target names on this host: its id, its pane, or a
// session holding exactly one agent.
func (s *Server) agent(target string) (agents.Agent, error) {
	if s.deps.Agents == nil {
		return agents.Agent{}, api.Disabled("agent tracking")
	}
	if prefix, rest, ok := strings.Cut(target, "/"); ok && (host.Name(prefix) == host.Local || host.Name(prefix) == s.deps.Self) {
		target = rest
	}
	if agent, ok := s.deps.Agents.Get(target); ok {
		return agent, nil
	}
	if agent, ok := s.deps.Agents.OnPane(mux.PaneID(target)); ok {
		return agent, nil
	}
	current, err := s.deps.Snapshots.Load()
	if err != nil {
		return agents.Agent{}, err
	}
	session, err := s.deps.Sessions.Resolve(target, current, s.deps.Self)
	if err != nil {
		return agents.Agent{}, fmt.Errorf("no agent or session %q", target)
	}
	var found []agents.Agent
	for _, window := range session.Windows {
		for _, pane := range window.Panes {
			if agent, ok := s.deps.Agents.OnPane(mux.PaneID(pane.ID)); ok && agent.State != agents.Exited {
				found = append(found, agent)
			}
		}
	}
	switch len(found) {
	case 0:
		return agents.Agent{}, &api.Error{Code: api.CodeNoAgent, Message: fmt.Sprintf("session %s has no agent", session.Name)}
	case 1:
		return found[0], nil
	}
	ids := make([]string, len(found))
	for index, agent := range found {
		ids[index] = agent.ID
	}
	return agents.Agent{}, fmt.Errorf("session %s has %d agents (%s); name one", session.Name, len(found), strings.Join(ids, ", "))
}

// callerAgent is the agent a call on the unix socket comes from: the nearest
// agent among the ancestors of the process that connected. The process, not
// anything the call says, decides, so an agent can neither pass for a person
// nor for another agent.
func (s *Server) callerAgent(ctx context.Context) (agents.Agent, bool) {
	ancestry, ok := ctx.Value(peerKey{}).([]int)
	if !ok || s.deps.Agents == nil {
		return agents.Agent{}, false
	}
	byPID := make(map[int]agents.Agent)
	for _, agent := range s.deps.Agents.Agents() {
		if agent.PID != 0 && agent.State != agents.Exited {
			byPID[agent.PID] = agent
		}
	}
	for _, pid := range ancestry {
		if agent, ok := byPID[pid]; ok {
			return agent, true
		}
	}
	return agents.Agent{}, false
}

// peerSender is the agent another host's daemon names as a call's sender; only
// a paired host's connection may name one.
func peerSender(ctx context.Context, from *delivery.Sender) *delivery.Sender {
	if ctx.Value(pairingKindKey{}) != api.PairPeer {
		return nil
	}
	return from
}

// sender is how a message's envelope names the agent behind a call, or nil
// for a person.
func (s *Server) sender(ctx context.Context, from *delivery.Sender) *delivery.Sender {
	agent, ok := s.callerAgent(ctx)
	if !ok {
		return peerSender(ctx, from)
	}
	sender := &delivery.Sender{ID: agent.ID, Kind: string(agent.Kind), Host: string(s.deps.Self)}
	if current, err := s.deps.Snapshots.Load(); err == nil {
		for _, session := range current.All {
			for _, window := range session.Windows {
				if slices.ContainsFunc(window.Panes, func(pane snapshot.Pane) bool { return mux.PaneID(pane.ID) == agent.Pane }) {
					sender.Session = session.Name
				}
			}
		}
	}
	return sender
}

// prepareSend refuses an empty message, and names its sender as only this
// host can: the calling agent, else the sender a peer's daemon names.
func (s *Server) prepareSend(ctx context.Context, params *api.SendParams) error {
	if strings.TrimSpace(params.Text) == "" {
		return &api.Error{Code: api.CodeInvalidParams, Message: "the message is empty"}
	}
	params.From = wireSender(s.sender(ctx, senderOf(params.From)))
	return nil
}

// sendToPeer names an agent of this host as the sender, qualified as the
// peer sees it; a sender this daemon learned from another host is not passed
// on.
func (s *Server) sendToPeer(_ host.Name, params *api.SendParams) {
	if params.From == nil || params.From.Host != string(s.deps.Self) {
		params.From = nil
		return
	}
	params.From.ID = string(s.deps.Self) + "/" + params.From.ID
}

func (s *Server) send(ctx context.Context, params api.SendParams) (api.Send, error) {
	sender := senderOf(params.From)
	if !s.canSend() {
		return api.Send{}, api.Disabled("agent messaging")
	}
	if s.deps.Deliverer == nil {
		return api.Send{}, &api.Error{Code: api.CodeUnsupported, Message: "this daemon delivers no messages"}
	}
	agent, err := s.agent(params.Agent)
	if err != nil {
		return api.Send{}, invalidParams(err)
	}
	text, from := params.Text, ""
	if sender != nil {
		if sender.ID == agent.ID {
			return api.Send{}, &api.Error{Code: api.CodeInvalidParams, Message: "an agent cannot send to itself"}
		}
		text, from = delivery.Envelope(*sender, text, time.Now()), sender.ID
	}
	sent, err := s.deps.Deliverer.Enqueue(delivery.Send{Agent: agent.ID, Pane: agent.Pane, Kind: agent.Kind, Text: text, From: from})
	if err == nil && s.byPerson(ctx, sender) {
		s.seenAgent(agent.ID, time.Time{})
	}
	return wireSend(sent), err
}

func (s *Server) sendStatus(_ context.Context, params api.SendStatusParams) (api.Send, error) {
	if s.deps.Deliverer == nil {
		return api.Send{}, &api.Error{Code: api.CodeUnsupported, Message: "this daemon delivers no messages"}
	}
	sent, ok := s.deps.Deliverer.Get(params.Send)
	if !ok {
		return api.Send{}, &api.Error{Code: api.CodeInvalidParams, Message: fmt.Sprintf("no send %q", params.Send)}
	}
	return wireSend(sent), nil
}

// waitTarget is the host a wait's own id, send or agent, whichever names it
// first, belongs to; every address is left as that host reads it.
func waitTarget(s *Server, params *api.WaitParams) (host.Name, error) {
	var peer host.Name
	for _, address := range []*string{&params.WaitID, &params.Send, &params.Agent} {
		if *address == "" {
			continue
		}
		on, local := s.split(*address)
		if peer == "" {
			peer = on
		}
		if on == peer {
			*address = local
		}
	}
	return peer, nil
}

func (s *Server) read(ctx context.Context, params api.ReadParams) (api.ReadResult, error) {
	agent, err := s.agent(params.Agent)
	if err != nil {
		return api.ReadResult{}, invalidParams(err)
	}
	if params.LastReply {
		reply, err := s.lastReply(agent)
		return api.ReadResult{Agent: agent.ID, Reply: reply}, err
	}
	// The screen and its hash come from one capture, so the hash names the
	// screen shown; scrollback needs a capture of its own.
	view, err := s.deps.Backend.View(ctx, agent.Pane)
	if err != nil {
		return api.ReadResult{}, err
	}
	read := api.ReadResult{Agent: agent.ID, Screen: strings.TrimRight(view.Screen, "\n") + "\n", ScreenHash: view.Hash()}
	switch {
	case params.Colors:
		read.Screen = view.Styled
	case params.Lines > 0:
		screen, err := s.deps.Backend.Capture(ctx, agent.Pane, params.Lines)
		read.Screen = strings.TrimRight(screen, "\n") + "\n"
		return read, err
	}
	return read, nil
}

// lastReply is the agent's latest answer: the one its hooks reported, else
// the last its transcript holds, empty before it has one.
func (s *Server) lastReply(agent agents.Agent) (string, error) {
	program, ok := s.deps.Agents.Program(agent.ID)
	if !ok {
		return "", fmt.Errorf("muxsy does not know %s's program %q", agent.ID, agent.Kind)
	}
	if agent.Reply != "" {
		return agent.Reply, nil
	}
	return noReplyYet(s.replies.reply(agent.Transcript, agent.State == agents.Working, time.Now(), program.LastReply))
}

func (s *Server) auditQuery(ctx context.Context, filter audit.Filter) ([]api.AuditEntry, error) {
	if s.deps.Audit == nil {
		return nil, nil
	}
	_, agent := s.callerAgent(ctx)
	filter.ExcludeFeedback = ctx.Value(pairingKey{}) != nil || agent || s.ranByDaemon(ctx)
	entries, err := s.deps.Audit.Query(ctx, filter)
	return wireAudit(entries), err
}

// auditFields are what an audit entry repeats of a call's params.
type auditFields struct {
	Agent   string          `json:"agent"`
	Send    string          `json:"send"`
	Session json.RawMessage `json:"session"`
	Name    string          `json:"name"`
	Text    string          `json:"text"`
	Setting string          `json:"setting"`
	Value   string          `json:"value"`
	Turn    string          `json:"turn"`
	WaitID  string          `json:"wait_id"`
	Label   string          `json:"label"`
	Pairing string          `json:"pairing"`
	// Worktree, Dir and Host name what a repo, worktree or spawn call acts
	// on, and where; Force and Line are a removal's risk.
	Worktree string `json:"worktree"`
	Dir      string `json:"dir"`
	Host     string `json:"host"`
	Force    bool   `json:"force"`
	Line     string `json:"line"`
	// From names an agent on another host whose daemon forwarded the call.
	From *api.Sender `json:"from"`
	// Automation is an automation's address, or the automation an add
	// defines.
	Automation json.RawMessage `json:"automation"`
}

// automationTarget is the automation a call names, and for an add what it
// would do, since removing it later takes its definition with it.
func (f auditFields) automationTarget() (target, detail string) {
	if json.Unmarshal(f.Automation, &target) == nil {
		return target, ""
	}
	var added api.AutomationSpec
	if json.Unmarshal(f.Automation, &added) != nil {
		return "", ""
	}
	detail = added.Prompt
	if added.Run != "" {
		detail = "run: " + added.Run
	}
	return added.Name, detail
}

// audit records method's call when an agent made it, here or on another
// host whose daemon forwarded it.
//
// CONTRACT: result is Server.call's answer, which encoding/json encodes.
func (s *Server) audit(ctx context.Context, method string, call route, params json.RawMessage, result any, callErr error) {
	if s.deps.Audit == nil {
		return
	}
	var fields auditFields
	_ = json.Unmarshal(params, &fields)
	entry := audit.Entry{Time: time.Now(), Action: method}
	if agent, ok := s.callerAgent(ctx); ok {
		entry.Agent, entry.Kind, entry.Pane = agent.ID, string(agent.Kind), string(agent.Pane)
	} else if from := peerSender(ctx, senderOf(fields.From)); from != nil {
		entry.Agent, entry.Kind = from.ID, from.Kind
	} else if !call.auditPeople {
		return
	}
	// A wait called again for the same answer is one action.
	if method == api.MethodWait && fields.WaitID != "" {
		if waited, ok := result.(api.WaitResult); !ok || waited.Result == api.WaitPending {
			return
		}
	}
	automation, definition := fields.automationTarget()
	for _, target := range []string{fields.Agent, fields.Send, fields.Name, fields.Worktree, fields.Label, fields.Pairing, strings.Trim(string(fields.Session), `"`), fields.Dir, automation} {
		if target != "" && target != "null" {
			entry.Target = target
			break
		}
	}
	switch {
	case fields.Text != "":
		entry.Detail = fields.Text
	case definition != "":
		entry.Detail = definition
	case fields.Setting != "":
		entry.Detail = fields.Setting + "=" + fields.Value
	case fields.Turn != "":
		entry.Detail = "turn " + fields.Turn
	}
	if call.detail != nil {
		entry.Detail = call.detail(params, result)
	}
	var risks []string
	if fields.Host != "" {
		risks = append(risks, "on "+fields.Host)
	}
	if fields.Force {
		risks = append(risks, "force")
	}
	if fields.Line != "" {
		risks = append(risks, "line "+fields.Line)
	}
	entry.Detail = strings.TrimSpace(strings.Join(append([]string{entry.Detail}, risks...), " "))
	if sent, ok := result.(api.Send); ok && sent.ID != "" {
		entry.Detail = sent.ID + ": " + entry.Detail
	}
	if waited, ok := result.(api.WaitResult); ok && waited.Result != "" {
		entry.Detail = strings.TrimSpace(entry.Detail + " " + waited.Result)
	}
	if callErr != nil {
		entry.Error = callErr.Error()
	}
	// An action is recorded even when its caller has gone, so the record
	// does not ride on the call's context.
	record, cancel := storeContext()
	defer cancel()
	if err := s.deps.Audit.Append(record, entry); err != nil {
		s.deps.Logger.Warn("daemon.audit", "err", err.Error())
	}
}
