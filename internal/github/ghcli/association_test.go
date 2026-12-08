package ghcli

import "testing"

func TestForkBranchLookupDisambiguatesSameHeadName(t *testing.T) {
	runner := &fakeRunner{outputs: [][]byte{[]byte(`[{"number":1,"state":"OPEN","headRepositoryOwner":{"login":"other"}},{"number":2,"state":"OPEN","headRepositoryOwner":{"login":"contributor"}}]`), []byte(`[]`)}}
	pr, err := New(runner).FindPullRequest("owner/project", "contributor:feature")
	if err != nil || !pr.Found || pr.Number != 2 {
		t.Fatalf("pr=%+v err=%v", pr, err)
	}
	if runner.outputCalls[0].args[5] != "feature" {
		t.Fatalf("args=%v", runner.outputCalls[0].args)
	}
}

func TestUnqualifiedAmbiguousBranchDoesNotGuessPR(t *testing.T) {
	runner := &fakeRunner{outputs: [][]byte{[]byte(`[{"number":1,"state":"OPEN"},{"number":2,"state":"OPEN"}]`)}}
	pr, err := New(runner).FindPullRequest("owner/project", "feature")
	if err == nil || pr.Found {
		t.Fatalf("pr=%+v err=%v", pr, err)
	}
}
