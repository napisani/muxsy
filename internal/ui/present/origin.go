package present

import (
	"maps"
	"slices"
	"strings"

	"github.com/napisani/muxsy/api"
)

// Origin is who started an agent and its labels, in words, as every client
// shows them: "by g4 · job=x, role=worker", or nothing for an agent a person
// started with no labels, which is most of them and needs no line.
func Origin(initiator *api.Initiator, labels map[string]string) string {
	var parts []string
	if initiator != nil && initiator.Kind != api.InitiatorPerson {
		who := initiator.ID
		if who == "" {
			who = initiator.Kind
		}
		if who != "" {
			parts = append(parts, "by "+Printable(who))
		}
	}
	if len(labels) > 0 {
		pairs := make([]string, 0, len(labels))
		for _, key := range slices.Sorted(maps.Keys(labels)) {
			pairs = append(pairs, Printable(key+"="+labels[key]))
		}
		parts = append(parts, strings.Join(pairs, ", "))
	}
	return strings.Join(parts, " · ")
}
