package core_test

import (
	"testing"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/ui/picker/core"
	"github.com/napisani/muxsy/internal/ui/picker/core/coretest"
)

func TestARestartedAgentCanBeRepliedToAtOnce(t *testing.T) {
	session, agents := agentsIn(api.LocalHost, []string{"%1"}, "%1")
	replacement := agents[0]
	replacement.ID = "a999"
	fake := &coretest.Fake{Rows: []api.Session{session}, Running: []api.Agent{replacement}}
	c := openWith(fake, session, agents)
	task, err := c.RestartAgent(core.Entry{Session: session})
	if err != nil {
		t.Fatal(err)
	}
	// The old run is retired before its replacement is listed.
	c.Apply(core.SnapshotChanged{Current: api.SessionList{All: []api.Session{session}}})
	if !c.Apply(task()) || c.Busy() {
		t.Fatal("the restart did not finish")
	}
	if agent, err := c.ReplyTarget(core.Entry{Session: session}); err != nil || agent.ID != replacement.ID {
		t.Fatalf("reply target: %+v, %v", agent, err)
	}
}
