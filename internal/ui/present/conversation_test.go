package present

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
)

func TestATurnsWorkAndSenderAreSaidAsTheWebPageDoes(t *testing.T) {
	var fixture struct {
		Now   time.Time `json:"now"`
		Cases []struct {
			Turn api.Turn `json:"turn"`
			Said string   `json:"said"`
		} `json:"cases"`
		Senders []struct {
			Sent api.Turn `json:"sent"`
			Name string   `json:"name"`
		} `json:"senders"`
	}
	data, err := os.ReadFile("testdata/turns.json")
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, &fixture); err != nil {
		t.Fatal(err)
	}
	for _, test := range fixture.Cases {
		if got := WorkDone(test.Turn, fixture.Now); got != test.Said {
			t.Errorf("%+v: %q, want %q", test.Turn, got, test.Said)
		}
	}
	for _, test := range fixture.Senders {
		if got := SenderName(test.Sent); got != test.Name {
			t.Errorf("%+v: %q, want %q", test.Sent, got, test.Name)
		}
	}
}

func TestAConversationReadsAsOneText(t *testing.T) {
	got := Conversation([]api.Turn{
		{Prompt: "fix it\nplease", Answer: "Fixed.", StepCount: 2},
		{Prompt: "and that", From: "a7", Outcome: api.OutcomeAborted},
		{Prompt: "go on", Running: true},
	}, time.Time{})
	const want = "> fix it\n> please\n\n_Worked · 2 steps_\n\nFixed.\n\n> **Agent a7:** and that\n\n_Stopped before it finished._\n\n> go on\n\n_Working_"
	if got != want {
		t.Fatalf("got %q\nwant %q", got, want)
	}
}
