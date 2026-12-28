package kinds_test

import (
	"regexp"
	"testing"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/agents/kinds"
)

func TestAdaptersLeaveMultiplexerDiscoveryToMuxsy(t *testing.T) {
	t.Parallel()
	for _, name := range api.CallerVariables {
		variable := regexp.MustCompile(`\b` + regexp.QuoteMeta(name) + `\b`)
		for kind, program := range kinds.All() {
			if variable.Match(program.Adapter()) {
				t.Errorf("%s adapter knows about %s; use Muxsy's reporting context instead", kind, name)
			}
		}
	}
}
