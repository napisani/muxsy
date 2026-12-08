// Package enrichtest has fakes shared by the tests of the Enrichers.
package enrichtest

import (
	"github.com/napisani/muxsy/internal/host"
	"github.com/napisani/muxsy/internal/metadata"
	"github.com/napisani/muxsy/internal/snapshot"
	"github.com/napisani/muxsy/internal/vcs"
)

// Host is a Session's Host holding its settings and Git state.
type Host struct {
	Options  map[metadata.Key]string
	SetErr   error
	Sets     []string
	Facts    vcs.State
	FactsOK  bool
	FactsErr error
	// FactsCalls counts how often the Git state was read.
	FactsCalls int
}

// NewHost is a Host with no options whose checkout has the given state.
func NewHost(facts vcs.State) *Host {
	return &Host{Options: make(map[metadata.Key]string), Facts: facts, FactsOK: true}
}

func (h *Host) SessionValue(_ string, key metadata.Key) (string, error) { return h.Options[key], nil }

func (h *Host) SetSessionValue(_ string, key metadata.Key, value string) error {
	h.Sets = append(h.Sets, string(key)+"="+value)
	if h.SetErr != nil {
		return h.SetErr
	}
	h.Options[key] = value
	return nil
}

func (h *Host) CheckoutState(string) (vcs.State, bool, error) {
	h.FactsCalls++
	if h.FactsErr != nil {
		return vcs.State{}, false, h.FactsErr
	}
	return h.Facts, h.FactsOK, nil
}

// Row is a Session on the local Host.
func Row(id string) snapshot.Session {
	return snapshot.Session{Host: host.Local, ID: id, Name: "s" + id}
}
