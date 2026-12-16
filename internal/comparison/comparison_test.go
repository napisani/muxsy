package comparison

import (
	"context"
	"strings"
	"testing"

	"github.com/napisani/muxsy/internal/vcs"
)

type checkout struct {
	current vcs.Baseline
	read    vcs.Range
}

func (c *checkout) Root(context.Context, string) (string, error) {
	return c.current.Root, nil
}

func (c *checkout) Current(context.Context, string) (vcs.Baseline, error) {
	return c.current, nil
}

func (c *checkout) Diff(_ context.Context, versions vcs.Range, _ vcs.DiffQuery) (vcs.Diff, error) {
	c.read = versions
	return vcs.Diff{}, nil
}

func TestOpenBindsTheCheckoutAndItsOpaqueVersion(t *testing.T) {
	first := vcs.Baseline{Root: "/linked", Version: "change:17"}
	source := &checkout{current: first}
	review, err := OpenWorktree(t.Context(), source, "/linked/src")
	if err != nil {
		t.Fatal(err)
	}
	source.current = vcs.Baseline{Root: "/other", Version: "change:18"}
	if _, err := review.Read(t.Context(), vcs.DiffQuery{}); err != nil {
		t.Fatal(err)
	}
	if review.Root() != first.Root || source.read != (vcs.Range{Base: first, Live: true}) {
		t.Fatalf("review drifted: %q, %+v", review.Root(), source.read)
	}
	source.current.Version = ""
	if _, err := OpenWorktree(t.Context(), source, "/other"); err == nil {
		t.Fatal("missing revision treated as an empty baseline")
	}
}

func TestPinnedReviewRequiresBothVersionsAndNeverLooksUpCurrent(t *testing.T) {
	base := vcs.Baseline{Root: "/work", Version: "change:10"}
	source := &checkout{}
	if _, err := OpenPinned(source, base, ""); err == nil {
		t.Fatal("missing target selected the checkout")
	}
	review, err := OpenPinned(source, base, "change:20")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := review.Read(t.Context(), vcs.DiffQuery{}); err != nil {
		t.Fatal(err)
	}
	if source.read != (vcs.Range{Base: base, After: "change:20"}) {
		t.Fatalf("pinned versions: %+v", source.read)
	}
}

func TestQueryUsesSmartCaseAndBoundsSearch(t *testing.T) {
	for pattern, match := range map[string]bool{"abc": true, "Abc": false, "ABC": true} {
		q, err := Query("", pattern, false)
		if err != nil || q.Contains.MatchString("ABC") != match {
			t.Fatalf("%q: %+v, %v", pattern, q, err)
		}
	}
	for _, invalid := range []string{"(", strings.Repeat("a", 513)} {
		if _, err := Query("", invalid, false); err == nil {
			t.Fatalf("accepted %q", invalid)
		}
	}
	if _, err := Query("file", "pattern", true); err == nil {
		t.Fatal("full context accepted a content search")
	}
}
