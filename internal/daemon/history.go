package daemon

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/delivery"
	"github.com/napisani/muxsy/internal/host"
)

const (
	historyTurns    = 10
	maxHistoryTurns = 50
	// maxTurnText bounds a prompt or an answer sent, and maxTurnSteps the
	// steps of one turn: the latest ones, which a person looks for. The latest
	// of those are sent whole until they come to maxStepsText, and the ones
	// before them as a line each.
	maxTurnText  = 64 << 10
	maxTurnSteps = 200
	maxStepsText = 32 << 10
	// maxTurnDetail bounds the inputs and outputs of one turn's steps.
	maxTurnDetail = 64 << 10
)

// history is a page of the agent's conversation, from its own record of it.
func (s *Server) history(ctx context.Context, params api.HistoryParams) (api.History, error) {
	agent, err := s.agent(params.Agent)
	if err != nil {
		return api.History{}, invalidParams(err)
	}
	if params.Limit == 0 {
		params.Limit = historyTurns
	}
	if params.Limit < 1 || params.Limit > maxHistoryTurns {
		return api.History{}, invalidParams(fmt.Errorf("limit is 1 to %d turns", maxHistoryTurns))
	}
	page := api.History{Agent: agent.ID, Turns: []api.Turn{}}
	kept, err := s.turns(ctx, agent, params)
	switch {
	case errors.Is(err, agents.ErrBadCursor):
		return api.History{}, invalidParams(err)
	case errors.Is(err, agents.ErrNoTranscript):
	case err != nil:
		page.Problem = err.Error()
		return page, nil
	}
	if len(kept.turns) == 0 && params.Before == "" {
		// An answer with no conversation around it is a record muxsy cannot
		// make out, as after an update that changed its format.
		if reply, err := s.lastReply(agent); err == nil && reply != "" {
			page.Problem = fmt.Sprintf("muxsy found no conversation in %s's own record", agent.Kind)
		}
		return page, nil
	}
	var sends []delivery.Send
	if s.deps.Deliverer != nil {
		sends = s.deps.Deliverer.Delivered(agent.ID)
	}
	page.Older = kept.older
	for _, turn := range kept.turns {
		sent := turn.sentBy(sends)
		if !params.Detail {
			sent.Steps = withoutDetail(sent.Steps)
		}
		page.Turns = append(page.Turns, sent)
	}
	if latest := len(page.Turns) - 1; latest >= 0 && params.Before == "" && page.Turns[latest].Outcome == "" {
		turn := &page.Turns[latest]
		turn.Running = agent.State == agents.Working || agent.State.Asking()
		if !turn.Running && turn.Answer == "" {
			// Its report can come before its record.
			turn.Answer, turn.Cut = cutText(agent.Reply)
		}
	}
	return page, nil
}

func openedWidget(step agents.Step) string {
	if step.Tool != "widget_open" && !strings.HasSuffix(step.Tool, "__widget_open") {
		return ""
	}
	var ref api.WidgetRef
	if json.Unmarshal([]byte(step.Output), &ref) != nil || ref.Revision != 1 || !widgetID.MatchString(ref.ID) {
		return ""
	}
	return ref.ID
}

// withoutDetail is steps without their inputs and outputs. It copies them:
// the page they came from is kept for the next reader.
func withoutDetail(steps []api.TurnStep) []api.TurnStep {
	plain := slices.Clone(steps)
	for index := range plain {
		plain[index].Call, plain[index].Input, plain[index].Output = "", nil, ""
	}
	return plain
}

// historyFromPeer names the agents in it as this host does: a sender on
// another host already has its host in front.
func historyFromPeer(peer host.Name, page *api.History) {
	page.Agent = qualify(peer, page.Agent)
	for index := range page.Turns {
		if turn := &page.Turns[index]; !strings.Contains(turn.From, "/") {
			turn.From = qualify(peer, turn.From)
		}
	}
}

func (s *Server) turns(ctx context.Context, agent agents.Agent, params api.HistoryParams) (keptPage, error) {
	program, ok := s.deps.Agents.Program(agent.ID)
	if !ok {
		return keptPage{}, fmt.Errorf("muxsy does not know %s's program %q", agent.ID, agent.Kind)
	}
	historian, ok := program.(agents.Historian)
	if !ok {
		return keptPage{}, fmt.Errorf("%s keeps no conversation on this machine", agent.Kind)
	}
	from := agents.HistorySource{Conversation: agents.Conversation{ID: agent.Session, Transcript: agent.Transcript}, Run: s.deps.Commands}
	key := historyKey{agent.Transcript, params.Before, params.Limit}
	version := historyVersion{starts: agent.Starts, settles: agent.Settles}
	if agent.Transcript == "" {
		if s.deps.Spawner == nil || s.deps.Commands == nil {
			return keptPage{}, agents.ErrNoTranscript
		}
		var err error
		if from.Command, err = s.deps.Spawner.Command(agent.Kind); err != nil {
			return keptPage{}, err
		}
		key.record = string(agent.Kind) + ":" + agent.Session
	} else if info, err := os.Stat(agent.Transcript); err == nil {
		version.size, version.modified = info.Size(), info.ModTime()
	}
	return s.histories.page(key, version, time.Now, func() ([]agents.Turn, error) {
		return historian.Turns(ctx, from, params.Before, params.Limit)
	})
}

// keptTurn is a turn as it is sent, but for who sent its prompt.
type keptTurn struct {
	api.Turn
	// typed begins the prompt as the agent recorded it, size bytes long, which
	// tells the send that typed it.
	typed string
	size  int
}

type keptPage struct {
	turns []keptTurn
	older string
}

// keep cuts turns to what is sent, so that no page holds on to a pasted log or
// the text of a file read whole.
func keep(turns []agents.Turn) keptPage {
	page := keptPage{turns: make([]keptTurn, 0, len(turns))}
	if len(turns) > 0 {
		page.older = turns[0].Cursor
	}
	for _, turn := range turns {
		origin := delivery.OriginOf(turn.Prompt)
		kept := keptTurn{size: len(turn.Prompt), Turn: api.Turn{
			ID: turn.ID, From: origin.From, Via: strings.Clone(origin.Via), Widget: strings.Clone(origin.Widget),
			StepCount: len(turn.Steps), Outcome: api.AgentOutcome(turn.Outcome), Began: turn.Began, Ended: turn.Ended,
		}}
		kept.From = strings.Clone(kept.From)
		var promptCut, answerCut bool
		kept.typed, _ = cutText(turn.Prompt)
		kept.Prompt, promptCut = cutText(origin.Message)
		kept.Answer, answerCut = cutText(turn.Answer)
		kept.Cut = promptCut || answerCut
		left, detail := maxStepsText, 0
		for _, step := range slices.Backward(turn.Steps[max(0, len(turn.Steps)-maxTurnSteps):]) {
			text := agents.StepText(step.Text)
			if left -= len(text); left < 0 {
				text = agents.OneLine(step.Text)
			}
			sent := api.TurnStep{Widget: openedWidget(step), Tool: strings.Clone(step.Tool), Text: strings.Clone(text)}
			if detail += len(step.Call) + len(step.Input) + len(step.Output); detail <= maxTurnDetail {
				sent.Call, sent.Input, sent.Output = strings.Clone(step.Call), step.Input, step.Output
			}
			kept.Steps = append(kept.Steps, sent)
		}
		slices.Reverse(kept.Steps)
		page.turns = append(page.turns, kept)
	}
	return page
}

// sentBy is the turn with what is known of its prompt from the send that typed
// it, while that is kept.
func (k keptTurn) sentBy(sends []delivery.Send) api.Turn {
	turn := k.Turn
	for _, send := range sends {
		text := strings.TrimSpace(send.Text)
		// The same words can be sent again; the one before the turn is its own.
		if len(text) != k.size || !strings.HasPrefix(text, k.typed) ||
			!turn.Began.IsZero() && send.Created.After(turn.Began.Add(time.Second)) {
			continue
		}
		var cut bool
		turn.Prompt, cut = cutText(strings.TrimSpace(cmp.Or(send.Message, send.Text)))
		turn.Cut = turn.Cut || cut
		turn.From, turn.Via, turn.Widget, turn.Automation = send.From, send.Via, send.Widget, send.Cause
		return turn
	}
	return turn
}

// cutText is a copy of text no longer than maxTurnText, and whether it was cut.
func cutText(text string) (string, bool) {
	if len(text) <= maxTurnText {
		return strings.Clone(text), false
	}
	end := maxTurnText
	for !utf8.RuneStart(text[end]) {
		end--
	}
	return strings.Clone(text[:end]), true
}

// historiesKept bounds the cache; past it, every entry goes.
const historiesKept = 16

// historyCache keeps the pages last read, so that polling an open conversation
// reads its record only once it changed, and several clients share one reading.
// The zero value is ready to use.
type historyCache struct {
	mu    sync.Mutex
	pages map[historyKey]*heldPage
}

type historyKey struct {
	record, before string
	limit          int
}

// historyVersion tells a record from the same one later. One that is no file
// has no size, and only its agent's turns.
type historyVersion struct {
	size            int64
	modified        time.Time
	starts, settles uint64
}

func (v historyVersion) sameTurn(other historyVersion) bool {
	return v.starts == other.starts && v.settles == other.settles
}

// heldPage is one page, locked while it is read.
type heldPage struct {
	mu      sync.Mutex
	version historyVersion
	read    time.Time
	took    time.Duration
	page    keptPage
}

func (c *historyCache) page(key historyKey, version historyVersion, now func() time.Time, read func() ([]agents.Turn, error)) (keptPage, error) {
	held := c.held(key)
	held.mu.Lock()
	defer held.mu.Unlock()
	began := now()
	unchanged := version.size > 0 && held.version == version
	// Reading a turn full of pictures, or asking a program, takes long, and
	// would come around again at every poll.
	recent := held.version.sameTurn(version) && began.Sub(held.read) < 10*held.took
	if !held.read.IsZero() && (unchanged || recent) {
		return held.page, nil
	}
	turns, err := read()
	if err != nil {
		return keptPage{}, err
	}
	held.version, held.read, held.page = version, now(), keep(turns)
	held.took = held.read.Sub(began)
	return held.page, nil
}

func (c *historyCache) held(key historyKey) *heldPage {
	c.mu.Lock()
	defer c.mu.Unlock()
	held, ok := c.pages[key]
	if !ok {
		if c.pages == nil || len(c.pages) >= historiesKept {
			c.pages = make(map[historyKey]*heldPage)
		}
		held = &heldPage{}
		c.pages[key] = held
	}
	return held
}
