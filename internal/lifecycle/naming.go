package lifecycle

import (
	"context"
	"strconv"
	"strings"
	"sync"

	"github.com/napisani/muxsy/internal/mux"
)

// Names hands out free Session names on one multiplexer, one at a time: every
// creator that wants a free name on a host claims it here, so two cannot
// pick the same one.
type Names struct {
	// slot holds the one claim; a waiting claim gives up with its context.
	slot    chan struct{}
	backend mux.Backend
}

func NewNames(backend mux.Backend) *Names {
	return &Names{slot: make(chan struct{}, 1), backend: backend}
}

// Claim is name as the multiplexer stores a Session's, or with the first "-N"
// suffix no Session has, hidden ones included. It stays claimed until release,
// which the caller calls once the Session exists or will not be made; later
// calls do nothing. Waiting for another claim ends with ctx.
func (n *Names) Claim(ctx context.Context, name string) (string, func(), error) {
	select {
	case n.slot <- struct{}{}:
	case <-ctx.Done():
		return "", func() {}, ctx.Err()
	}
	var once sync.Once
	release := func() { once.Do(func() { <-n.slot }) }
	read, err := n.backend.Snapshot(ctx)
	if err != nil {
		release()
		return "", func() {}, err
	}
	taken := make(map[string]bool)
	for _, session := range read.Sessions {
		taken[session.Name] = true
	}
	name = storedName(name)
	candidate := name
	for number := 2; taken[candidate]; number++ {
		candidate = name + "-" + strconv.Itoa(number)
	}
	return candidate, release, nil
}

// storedName is name as tmux keeps it: it reads "." and ":" in a target as
// separators, so it replaces them, and "a.b" would collide as "a_b".
func storedName(name string) string {
	return strings.NewReplacer(".", "_", ":", "_").Replace(name)
}
