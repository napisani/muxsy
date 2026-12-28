package daemon

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/agents/delivery"
)

type blockedSave struct {
	started chan struct{}
	release chan struct{}
}

func (b blockedSave) Load(context.Context) (delivery.Ledger, error) {
	return delivery.Ledger{Next: 1}, nil
}

func (b blockedSave) Save(context.Context, delivery.Ledger, *agents.Snapshot) error {
	close(b.started)
	<-b.release
	return errors.New("save failed")
}

func TestLedgerReadersSeeOnlyCommittedSendsDuringASave(t *testing.T) {
	store := blockedSave{started: make(chan struct{}), release: make(chan struct{})}
	book, err := NewStoreBook(t.Context(), store, nil)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		done <- book.Update(func(l *delivery.Ledger) error {
			l.Next++
			l.Sends["m2"] = delivery.Send{ID: "m2"}
			return nil
		})
	}()
	<-store.started
	read := make(chan delivery.Ledger, 1)
	go func() { read <- book.Ledger() }()
	select {
	case got := <-read:
		if got.Next != 1 || len(got.Sends) != 0 {
			t.Errorf("uncommitted ledger: %+v", got)
		}
	case <-time.After(time.Second):
		t.Error("reader waited for persistence")
	}
	close(store.release)
	if err := <-done; err == nil || book.Ledger().Next != 1 {
		t.Fatal("failed save advanced the ledger")
	}
}
