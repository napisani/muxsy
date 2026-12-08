package relay

import (
	"testing"

	"github.com/napisani/muxsy/api"
)

func TestAPeersAttentionIsShownOnlyAsFarAsThisBuildKnowsIt(t *testing.T) {
	known := &api.Attention{Status: api.AttentionUnread, Reason: api.ReasonFinished, Pinned: true}
	if got := linkedAttention(known); got == nil || got.Status != api.AttentionUnread || got.Reason != api.ReasonFinished || !got.Pinned {
		t.Fatalf("a known attention: %+v", got)
	}
	if got := linkedAttention(nil); got != nil {
		t.Fatalf("an older peer's agent has none: %+v", got)
	}
	if got := linkedAttention(&api.Attention{Status: "escalated"}); got != nil {
		t.Fatalf("a status this build does not know reached a client: %+v", got)
	}
	newer := &api.Attention{Status: api.AttentionIdle, Reason: "stalled"}
	got := linkedAttention(newer)
	if got == nil || got.Status != api.AttentionIdle || got.Reason != "" {
		t.Fatalf("a reason this build does not know: %+v", got)
	}
	if newer.Reason != "stalled" {
		t.Fatal("the peer's own mirror was changed")
	}
}
