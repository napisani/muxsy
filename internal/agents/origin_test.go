package agents_test

import (
	"errors"
	"maps"
	"strings"
	"testing"

	"github.com/napisani/muxsy/internal/agents"
)

func TestAChildsLabelsWinOverItsInitiatorsOnTheSameKey(t *testing.T) {
	initiator := agents.Labels{"job": "x", "role": "lead"}
	got := initiator.With(agents.Labels{"role": "worker", "model": "opus"})
	want := agents.Labels{"job": "x", "role": "worker", "model": "opus"}
	if !maps.Equal(got, want) {
		t.Fatalf("labels=%v, want %v", got, want)
	}
	if initiator["role"] != "lead" {
		t.Fatalf("the initiator's labels changed: %v", initiator)
	}
	if got := agents.Labels(nil).With(nil); got != nil {
		t.Fatalf("no labels became %v", got)
	}
}

func TestLabelsMuxsyRefuses(t *testing.T) {
	if err := (agents.Labels{"job": "explore-7", "team.name": "a b"}).Validate(); err != nil {
		t.Fatalf("good labels refused: %v", err)
	}
	many := agents.Labels{}
	for _, key := range strings.Split("a b c d e f g h i j k l m n o p q", " ") {
		many[key] = "v"
	}
	for name, labels := range map[string]agents.Labels{
		"an upper-case key":     {"Job": "x"},
		"a key with a space":    {"my job": "x"},
		"an empty key":          {"": "x"},
		"a key over 32":         {strings.Repeat("k", 33): "x"},
		"a value over 64 bytes": {"job": strings.Repeat("v", 65)},
		"a control character":   {"job": "x\ny"},
		"more than sixteen":     many,
	} {
		if err := labels.Validate(); !errors.Is(err, agents.ErrLabel) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
