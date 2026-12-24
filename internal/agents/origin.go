package agents

import (
	"errors"
	"fmt"
	"maps"
	"regexp"
)

// InitiatorKind says what started a run.
type InitiatorKind string

const (
	ByPerson     InitiatorKind = "person"
	ByAgent      InitiatorKind = "agent"
	ByAutomation InitiatorKind = "automation"
	// ByPeer is a call another host forwarded without naming an agent.
	ByPeer InitiatorKind = "peer"
)

// Initiator is who started a run: a person, an agent by its identity (or its
// run before it has one), an automation by its address, or a peer host.
// The zero Initiator is a run muxsy did not start, such as one typed into a
// shell.
type Initiator struct {
	Kind InitiatorKind `json:"kind,omitempty"`
	ID   string        `json:"id,omitempty"`
}

// Labels are a person's or an orchestrator's key=value tags on an agent.
type Labels map[string]string

// MaxLabels bounds the labels one agent carries.
const MaxLabels = 16

var labelKey = regexp.MustCompile(`^[a-z][a-z0-9_.-]{0,31}$`)

// ErrLabel is a label muxsy refuses.
var ErrLabel = errors.New("invalid label")

// Validate refuses a key that is not lower-case letters, digits, '_', '.' or
// '-' starting with a letter, a value longer than 64 bytes or holding a
// control character, and more than MaxLabels labels.
func (l Labels) Validate() error {
	if len(l) > MaxLabels {
		return fmt.Errorf("%w: %d labels, at most %d", ErrLabel, len(l), MaxLabels)
	}
	for key, value := range l {
		if !labelKey.MatchString(key) {
			return fmt.Errorf("%w: key %q must start with a-z and hold only a-z, 0-9, '_', '.' or '-', at most 32", ErrLabel, key)
		}
		if len(value) > 64 {
			return fmt.Errorf("%w: %s's value is longer than 64 bytes", ErrLabel, key)
		}
		for _, r := range value {
			if r < 0x20 || r == 0x7f {
				return fmt.Errorf("%w: %s's value holds a control character", ErrLabel, key)
			}
		}
	}
	return nil
}

// With is l with own's labels added, own winning on the same key: an
// initiator's labels under its child's own.
func (l Labels) With(own Labels) Labels {
	if len(l) == 0 && len(own) == 0 {
		return nil
	}
	merged := maps.Clone(l)
	if merged == nil {
		merged = Labels{}
	}
	maps.Copy(merged, own)
	return merged
}
