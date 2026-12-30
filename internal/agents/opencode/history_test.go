package opencode

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"strconv"
	"testing"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/agentstest"
)

// server answers `opencode api` from messages, newest first, as OpenCode
// 2.7.0 does: a cursor is refused beside an order.
type server struct {
	t        *testing.T
	messages []json.RawMessage
}

func (s server) Run(context.Context, string, ...string) ([]byte, error) {
	return nil, errors.New("an answer of any size was asked for")
}

func (s server) RunBounded(_ context.Context, _ int, name string, args ...string) ([]byte, error) {
	s.t.Helper()
	if name != "opencode" || len(args) != 4 || args[0] != "--standalone" || args[1] != "api" || args[2] != "GET" {
		s.t.Fatalf("ran %s %q", name, args)
	}
	asked, err := url.Parse(args[3])
	if err != nil || asked.Path != "/api/session/ses_a/message" {
		s.t.Fatalf("asked for %s", args[3])
	}
	query := asked.Query()
	from, _ := strconv.Atoi(query.Get("cursor"))
	if query.Has("cursor") == query.Has("order") {
		return nil, errors.New("HTTP 400 Bad Request")
	}
	limit, _ := strconv.Atoi(query.Get("limit"))
	end := min(from+limit, len(s.messages))
	return json.Marshal(map[string]any{"data": s.messages[from:end], "cursor": map[string]string{"next": strconv.Itoa(end)}})
}

func source(t *testing.T, messages []json.RawMessage) agents.HistorySource {
	return agents.HistorySource{Conversation: agents.Conversation{ID: "ses_a"}, Run: server{t, messages}, Command: Program{}.Command()}
}

func TestTurnsOfTheRecordedMessages(t *testing.T) {
	data, err := os.ReadFile("testdata/messages.json")
	if err != nil {
		t.Fatal(err)
	}
	var recorded struct{ Data []json.RawMessage }
	if err := json.Unmarshal(data, &recorded); err != nil {
		t.Fatal(err)
	}
	// The page starts inside a turn, whose prompt it does not hold.
	agentstest.Expect(t, agentstest.Turns(t, Program{}, source(t, recorded.Data)))
	prompt := json.RawMessage(`{"id":"msg_0","type":"user","time":{"created":1798591492006},"text":"TOOL again"}`)
	agentstest.Expect(t, agentstest.Turns(t, Program{}, source(t, append(recorded.Data, prompt))),
		"TOOL again [Let me look.; shell echo hi] pong **done** ok")
}

func TestALongConversationIsAskedForPageByPage(t *testing.T) {
	var messages []json.RawMessage
	add := func(format string, args ...any) {
		messages = append(messages, json.RawMessage(fmt.Sprintf(format, args...)))
	}
	const turns = 90
	for turn := turns; turn > 0; turn-- {
		add(`{"id":"i%d","type":"idle","outcome":"succeeded","time":{"created":%d}}`, turn, turn*1000+2)
		add(`{"id":"a%d","type":"assistant","time":{"created":%d,"completed":%d},"content":[{"type":"text","text":"answer %d"}]}`, turn, turn*1000+1, turn*1000+2, turn)
		add(`{"id":"u%d","type":"user","time":{"created":%d},"text":"ask %d"}`, turn, turn*1000, turn)
	}
	from := source(t, messages)
	for _, limit := range []int{1, 7, 50} {
		var got []string
		for before := ""; ; {
			page, err := Program{}.Turns(t.Context(), from, before, limit)
			if err != nil {
				t.Fatal(err)
			}
			for index := len(page) - 1; index >= 0; index-- {
				got = append(got, page[index].Prompt+": "+page[index].Answer)
			}
			if len(page) == 0 || page[0].Cursor == "" {
				break
			}
			before = page[0].Cursor
		}
		if len(got) != turns || got[0] != "ask 90: answer 90" || got[turns-1] != "ask 1: answer 1" {
			t.Fatalf("%d at a time: %d turns, %q … %q", limit, len(got), got[0], got[len(got)-1])
		}
	}
	for _, before := range []string{"x", "-1|", "101|"} {
		if _, err := (Program{}).Turns(t.Context(), from, before, 5); !errors.Is(err, agents.ErrBadCursor) {
			t.Errorf("%q: %v", before, err)
		}
	}
	from.ID = "ses_a/../../secret"
	if _, err := (Program{}).Turns(t.Context(), from, "", 5); !errors.Is(err, agents.ErrNoTranscript) {
		t.Errorf("an address that is no session: %v", err)
	}
}
