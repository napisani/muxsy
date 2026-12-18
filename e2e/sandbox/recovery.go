package sandbox

import (
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/napisani/muxsy/api"
)

// FailedLaunch waits for the pane's exit and the delivery worker's decision,
// which may arrive on different refreshes.
func (s *Sandbox) FailedLaunch(name string, want api.LaunchFailure) api.RecoverParams {
	s.t.Helper()
	var p api.RecoverParams
	client := s.Client()
	s.Eventually(15*time.Second, func() (bool, string) {
		list, err := client.ListSessions(s.t.Context())
		if err != nil {
			return false, err.Error()
		}
		for _, session := range list.All {
			if session.Name != name {
				continue
			}
			for _, window := range session.Windows {
				for _, pane := range window.Panes {
					f := pane.Failure
					if f == nil {
						continue
					}
					if !pane.Dead || !f.Retry || f.Resend != want.Resend || f.Startup != want.Startup {
						return false, fmt.Sprintf("pane %s: %+v", pane.ID, f)
					}
					p = api.RecoverParams{Session: session.ShortID, Pane: pane.ID, Run: f.Run, Action: "retry", Resend: want.Resend}
					return true, ""
				}
			}
		}
		return false, "no failed launch in " + name
	})
	return p
}

// FailLaunch replaces the agent command until the test repairs it. The
// process never reports, just like an extension that fails during import.
func (s *Sandbox) FailLaunch(kind string) (string, func()) {
	marker := filepath.Join(s.Home, "launch-broken")
	if err := os.WriteFile(marker, nil, 0600); err != nil {
		s.t.Fatal(err)
	}
	config := fmt.Sprintf(`default_agent = %q
agents = { [%q] = { command = { "sh", "-c", [[if test -e "$HOME/launch-broken"; then echo "Extension failed" >&2; exit 17; fi; exec "$0" "$@"]], %q } } }
`, kind, kind, kind)
	return config, func() {
		if err := os.Remove(marker); err != nil {
			s.t.Fatal(err)
		}
	}
}
