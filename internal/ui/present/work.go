package present

import (
	"fmt"
	"strings"

	"github.com/napisani/muxsy/api"
)

func counted(amount int, one string) string {
	if amount == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %ss", amount, one)
}

// OnlyHere is the work only a checkout has, as phrases.
func OnlyHere(work api.Work) []string {
	var facts []string
	if work.Uncommitted > 0 {
		facts = append(facts, counted(work.Uncommitted, "file")+" edited")
	}
	if work.Ahead > 0 {
		facts = append(facts, counted(work.Ahead, "commit")+" not pushed")
	}
	return facts
}

// MarkedWork is what a list row marks of the same: nothing while an agent is
// at work there, since it always has edits.
func MarkedWork(work api.Work, agents []api.Agent) []string {
	for _, agent := range agents {
		if agent.State == api.AgentWorking {
			return nil
		}
	}
	return OnlyHere(work)
}

// WorkFacts are a session's work against its base, and what its review needs,
// a line each.
func WorkFacts(found api.Metadata) []string {
	var facts []string
	work := OnlyHere(found.Work)
	if found.Work.Behind > 0 {
		work = append(work, counted(found.Work.Behind, "commit")+" behind "+Printable(found.Work.Base))
	}
	if len(work) > 0 {
		facts = append(facts, strings.Join(work, " · "))
	}
	var review []string
	if len(found.Review.Failing) > 0 {
		review = append(review, "Failing: "+Printable(strings.Join(found.Review.Failing, ", ")))
	}
	if found.Review.Comments > 0 {
		review = append(review, counted(found.Review.Comments, "open comment"))
	}
	if len(review) > 0 {
		facts = append(facts, strings.Join(review, " · "))
	}
	return facts
}
