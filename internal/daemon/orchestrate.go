package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/delivery"
	"github.com/napisani/muxsy/internal/audit"
	"github.com/napisani/muxsy/internal/host"
	"github.com/napisani/muxsy/internal/mux"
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

	mu sync.Mutex
	// Readers see the last committed ledger even while the next save blocks.
	ledger atomic.Pointer[delivery.Ledger]
}

// NewStoreBook resumes from the saved ledger. tracker may be nil.
func NewStoreBook(ctx context.Context, deliveries store.Deliveries, tracker *agents.Tracker) (*StoreBook, error) {
	ledger, err := deliveries.Load(ctx)
	if err != nil {
		return nil, err
	}
	book := &StoreBook{store: deliveries, agents: tracker}
	book.ledger.Store(&ledger)
	return book, nil
}

func (b *StoreBook) Ledger() delivery.Ledger {
	current := b.ledger.Load()
	return delivery.Ledger{Sends: maps.Clone(current.Sends), Next: current.Next}
}

// Update has no context to take, since the engine calls it from its own
// loops, so the save is bounded by storeTimeout.
func (b *StoreBook) Update(change func(*delivery.Ledger) error) error {
	b.mu.Lock()
	defer b.mu.Unlock()
	next := b.Ledger()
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
	b.ledger.Store(&next)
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

// prepareSend refuses an empty message, and names its sender as only this
// host can: the calling agent, else the sender a peer's daemon names.
func (s *Server) prepareSend(ctx context.Context, params *api.SendParams) error {
	if strings.TrimSpace(params.Text) == "" {
		return &api.Error{Code: api.CodeInvalidParams, Message: "the message is empty"}
	}
	if len(params.Via) > 120 {
		return &api.Error{Code: api.CodeInvalidParams, Message: "via is a short name, up to 120 bytes"}
	}
	params.From = wireSender(s.callerOf(ctx, senderOf(params.From)).sender())
	if params.From != nil {
		// Both say what a person used; an agent's message names the agent.
		params.Widget, params.Via = "", ""
	}
	return nil
}

func (s *Server) send(ctx context.Context, params api.SendParams) (api.Send, error) {
	sender := senderOf(params.From)
	if !s.canSend() {
		return api.Send{}, api.Disabled("agent messaging")
	}
	if s.deps.Deliverer == nil {
		return api.Send{}, &api.Error{Code: api.CodeUnsupported, Message: "this daemon delivers no messages"}
	}
	if isIdentity(params.Agent) {
		entry, found, err := s.continuity.find(ctx, s.local(params.Agent))
		if err != nil {
			return api.Send{}, err
		}
		if found {
			return s.sendToIdentity(ctx, entry, params, sender)
		}
	}
	agent, err := s.agent(params.Agent)
	if err != nil {
		return api.Send{}, invalidParams(err)
	}
	sent, err := s.enqueue(ctx, agent, params, sender)
	return wireSend(sent), err
}

// sendToIdentity sends to the run that has entry's conversation open, or,
// with Wake, resumes the conversation with the message as its first prompt.
func (s *Server) sendToIdentity(ctx context.Context, entry store.AgentEntry, params api.SendParams, sender *delivery.Sender) (api.Send, error) {
	if sender != nil && sender.Identity == entry.Short {
		return api.Send{}, &api.Error{Code: api.CodeInvalidParams, Message: "an agent cannot send to itself"}
	}
	prompt := params.Text
	if sender != nil {
		prompt = delivery.Envelope(*sender, prompt, time.Now())
	} else if params.Widget != "" && params.Wake {
		pin, found := s.pinned(ctx, params.Widget)
		if !found || pin.Identity != entry.Short {
			return api.Send{}, invalidParams(errors.New("only a pinned widget can wake its own agent"))
		}
		prompt = delivery.FromWidget(prompt, pin.Title, pin.ID)
	}
	id, _, err := s.continuity.reach(ctx, entry, resumeStart{Prompt: prompt}, params.Wake, func(agent agents.Agent) (string, error) {
		sent, err := s.enqueue(ctx, agent, params, sender)
		return sent.ID, err
	})
	if err != nil {
		return api.Send{}, err
	}
	sent, ok := s.deps.Deliverer.Get(id)
	if !ok {
		return api.Send{}, fmt.Errorf("%s resumed, but its first message %s is gone", entry.Short, id)
	}
	return wireSend(sent), nil
}

// enqueue queues params' text for agent, in an envelope naming sender when
// an agent sends it, or with the widget a person sent it from.
func (s *Server) enqueue(ctx context.Context, agent agents.Agent, params api.SendParams, sender *delivery.Sender) (delivery.Send, error) {
	send := delivery.Send{Agent: agent.ID, Pane: agent.Pane, Kind: agent.Kind, Text: params.Text, Via: params.Via, Widget: params.Widget}
	switch {
	case sender != nil:
		if sender.ID == agent.ID {
			return delivery.Send{}, &api.Error{Code: api.CodeInvalidParams, Message: "an agent cannot send to itself"}
		}
		send.Text, send.Message, send.From = delivery.Envelope(*sender, params.Text, time.Now()), params.Text, sender.ID
	case params.Widget != "":
		title, err := s.widgetTitle(ctx, params.Widget, string(agent.Pane))
		if err != nil {
			return delivery.Send{}, err
		}
		send.Text, send.Message, send.Via = delivery.FromWidget(params.Text, title, params.Widget), params.Text, title
	}
	if sender != nil && sender.Kind == "plugin" {
		send.From, send.Via = "", sender.ID
		// Do not tell a plugin about the end of a turn it started here.
		if sender.Host == string(s.deps.Self) {
			send.Cause = sender.ID
		}
	}
	sent, err := s.deps.Deliverer.Enqueue(send)
	if err == nil && s.callerOf(ctx, sender).person() {
		s.seenAgent(agent.ID, time.Time{})
	}
	return sent, err
}

// local is address without this host's name in front.
func (s *Server) local(address string) string {
	if prefix, rest, ok := strings.Cut(address, "/"); ok && (host.Name(prefix) == host.Local || host.Name(prefix) == s.deps.Self) {
		return rest
	}
	return address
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

func (s *Server) queue(_ context.Context, params api.QueueParams) (api.Queue, error) {
	if s.deps.Deliverer == nil {
		return api.Queue{}, &api.Error{Code: api.CodeUnsupported, Message: "this daemon delivers no messages"}
	}
	id := params.Agent
	agent, err := s.agent(id)
	if err == nil {
		id = agent.ID
	}
	sends := []api.Send{}
	for _, send := range s.deps.Deliverer.Queue(id) {
		sends = append(sends, wireSend(send))
	}
	// An agent that is gone still has the messages it never took.
	if err != nil && len(sends) == 0 {
		return api.Queue{}, invalidParams(err)
	}
	return api.Queue{Sends: sends}, nil
}

// prepareUnsend refuses anyone but a person, where the call arrives, before
// it is forwarded: an agent must not cancel what its user asked of another.
func (s *Server) prepareUnsend(ctx context.Context, params *api.UnsendParams) error {
	c := s.callerOf(ctx, senderOf(params.From))
	if c.sender() != nil || c.byDaemon {
		return &api.Error{Code: api.CodeAgentCaller, Message: "only a person removes a queued message"}
	}
	return nil
}

func (s *Server) unsend(_ context.Context, params api.UnsendParams) (api.Send, error) {
	if !s.canSend() {
		return api.Send{}, api.Disabled("agent messaging")
	}
	if s.deps.Deliverer == nil {
		return api.Send{}, &api.Error{Code: api.CodeUnsupported, Message: "this daemon delivers no messages"}
	}
	sent, err := s.deps.Deliverer.Remove(params.Send)
	if err != nil {
		return api.Send{}, invalidParams(err)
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
	if agent.SavedReply != "" {
		return agent.SavedReply, nil
	}
	return noReplyYet(s.replies.reply(agent.Transcript, agent.State == agents.Working, time.Now(), program.LastReply))
}

func (s *Server) auditQuery(ctx context.Context, filter audit.Filter) ([]api.AuditEntry, error) {
	if s.deps.Audit == nil {
		return nil, nil
	}
	c := s.callerOf(ctx, nil)
	filter.ExcludeFeedback = c.paired || c.isAgent || c.byDaemon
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
	if c := s.callerOf(ctx, senderOf(fields.From)); c.isAgent {
		entry.Agent, entry.Kind, entry.Pane = c.agent.ID, string(c.agent.Kind), string(c.agent.Pane)
	} else if from := c.named; from != nil {
		entry.Agent, entry.Kind = from.ID, from.Kind
	} else if c.plugin != "" {
		entry.Agent, entry.Kind = c.plugin, "plugin"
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
	if method == api.MethodAutomationReport {
		// Use only the daemon's receipt; the worker's free text is not audit data.
		entry.Target, entry.Detail = "", ""
		if report, ok := result.(api.AutomationReport); ok {
			entry.Target, entry.Detail = report.Send, report.State
		}
	}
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
