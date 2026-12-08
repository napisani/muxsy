package restore_test

import (
	"strings"
	"testing"

	"github.com/napisani/muxsy/e2e/sandbox"
)

func TestDisabledRestoreSnapshotsLeaveExistingLayoutsAlone(t *testing.T) {
	t.Parallel()
	s := sandbox.New(t)
	s.WriteConfig(polling)
	s.NewSession("keep")
	muxsy(t, s, "session", "list")
	saves(t, s, "keep to be saved", func(layout snap) bool {
		_, found := session(layout, "keep")
		return found
	})
	s.StopDaemon()

	s.WriteConfig(polling + `capabilities = { restore_snapshots = false }`)
	s.NewSession("not-saved")
	if result := s.Muxsy("restore", "--dry-run"); result.Code == 0 || !strings.Contains(result.Stderr, "restore snapshots are disabled") {
		t.Fatalf("disabled restore: %+v", result)
	}
	if result := s.Muxsy("restore", "--discard"); result.Code == 0 || !strings.Contains(result.Stderr, "restore snapshots are disabled") {
		t.Fatalf("disabled discard: %+v", result)
	}
	s.StopDaemon()
	current, exists := snapshot(t, s, "current")
	if !exists || len(current.Sessions) != 1 || current.Sessions[0].Name != "keep" {
		t.Fatalf("disabled snapshots changed the saved layout: %+v", current)
	}
}
