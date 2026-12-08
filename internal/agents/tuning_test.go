package agents

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/napisani/muxsy/internal/command"
	"github.com/napisani/muxsy/internal/mux"
)

// untuned is a program muxsy cannot tune.
type untuned struct{}

func (untuned) Report(*Agent, Event)             {}
func (untuned) Composer(mux.View) Composer       { return Composer{} }
func (untuned) LastReply(string) (string, error) { return "", nil }
func (untuned) Adapter() []byte                  { return nil }

// tuned takes low and high, and lists models through its program.
type tuned struct {
	untuned
	listed *int
}

func (tuned) Efforts() []Effort { return []Effort{"low", "high"} }
func (tuned) TuneArgs(tuning Tuning) []string {
	return []string{"--model", tuning.Model, "--effort", string(tuning.Effort)}
}
func (t tuned) Models(context.Context, command.Runner, []string) ([]Model, error) {
	*t.listed++
	return []Model{{ID: "big", Efforts: []Effort{"high", "ultra"}}, {ID: "small"}}, nil
}

func TestAProgramWithoutATunerTakesNoModelOrEffort(t *testing.T) {
	if args, err := TuneArgs("bare", untuned{}, Tuning{}, nil); err != nil || args != nil {
		t.Fatalf("no tuning: args=%v err=%v", args, err)
	}
	if _, err := TuneArgs("bare", untuned{}, Tuning{Model: "m"}, nil); !errors.Is(err, ErrCannotTune) {
		t.Fatal("a program without a Tuner took a model")
	}
}

// A listed model's efforts decide; otherwise the agent's do, and a model
// none lists is the agent's to judge.
func TestAnEffortIsCheckedAgainstTheModelElseTheAgent(t *testing.T) {
	program := tuned{listed: new(int)}
	models, _ := program.Models(context.Background(), nil, nil)
	for _, test := range []struct {
		tuning  Tuning
		refused bool
	}{
		{Tuning{Model: "big", Effort: "ultra"}, false},
		{Tuning{Model: "big", Effort: "low"}, true},
		{Tuning{Model: "small", Effort: "low"}, false},
		{Tuning{Model: "small", Effort: "ultra"}, true},
		{Tuning{Model: "unlisted", Effort: "high"}, false},
	} {
		if _, err := TuneArgs("t", program, test.tuning, models); errors.Is(err, ErrCannotTune) != test.refused {
			t.Errorf("%+v: err=%v", test.tuning, err)
		}
	}
}

// A kind's models are listed once, kept six hours, then listed again the
// first time they are needed.
func TestTheCatalogListsLazilyAndAgainOnceStale(t *testing.T) {
	now := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	catalog := NewModelCatalog(nil, func() time.Time { return now })
	program := tuned{listed: new(int)}
	if kept := catalog.Kept("t"); kept != nil {
		t.Fatalf("kept before any listing: %v", kept)
	}
	for range 3 {
		if models, at, err := catalog.Models(context.Background(), "t", program, []string{"t"}); err != nil || len(models) != 2 || !at.Equal(now) {
			t.Fatalf("models=%v at=%v err=%v", models, at, err)
		}
	}
	now = now.Add(ModelCatalogTTL - time.Minute)
	_, _, _ = catalog.Models(context.Background(), "t", program, []string{"t"})
	if *program.listed != 1 {
		t.Fatalf("listed %d times while fresh", *program.listed)
	}
	now = now.Add(2 * time.Minute)
	// A stale list judges no spawn: the agent does, until the next need lists again.
	if kept := catalog.Kept("t"); kept != nil {
		t.Fatalf("a stale list was kept: %v", kept)
	}
	if _, at, _ := catalog.Models(context.Background(), "t", program, []string{"t"}); *program.listed != 2 || !at.Equal(now) {
		t.Fatalf("listed %d times once stale; at=%v", *program.listed, at)
	}
	if len(catalog.Kept("t")) != 2 {
		t.Fatal("nothing kept")
	}
}

// hung never answers until its listing's context ends.
type hung struct{ tuned }

func (hung) Models(ctx context.Context, _ command.Runner, _ []string) ([]Model, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

// One caller waiting on another's listing gives up with its own context.
func TestAWaiterGivesUpWithItsContext(t *testing.T) {
	catalog := NewModelCatalog(nil, time.Now)
	listing, stop := context.WithCancel(context.Background())
	defer stop()
	go func() { _, _, _ = catalog.Models(listing, "t", hung{}, []string{"t"}) }()
	time.Sleep(20 * time.Millisecond)
	waiting, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if _, _, err := catalog.Models(waiting, "t", hung{}, []string{"t"}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("err=%v", err)
	}
}
