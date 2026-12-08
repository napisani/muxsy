package muxtest_test

import (
	"testing"

	"github.com/napisani/muxsy/internal/mux"
	"github.com/napisani/muxsy/internal/mux/muxtest"
)

func TestTheTestBackendKeepsTheMultiplexerContract(t *testing.T) {
	muxtest.Contract(t, func(*testing.T) mux.Backend {
		backend := muxtest.New()
		backend.Supports.Terminals = true
		return backend
	})
}
