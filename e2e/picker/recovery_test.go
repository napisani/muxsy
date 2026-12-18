package picker_test

import (
	"testing"
	"time"

	"github.com/napisani/muxsy/api"
)

func TestCreateRecoversAnUnsentPrompt(t *testing.T) {
	t.Parallel()
	s, term, _ := repoWorld(t)
	cfg, repair := s.FailLaunch("pi")
	s.WriteConfig("repos = { roots = { \"~/code\" } }\n" + cfg)
	s.Eventually(10*time.Second, func() (bool, string) {
		kinds, err := s.Client().AgentKinds(t.Context(), api.AgentKindsParams{})
		return err == nil && kinds.Default == "pi", "waiting for Pi"
	})
	pick(term)
	openForm(term)
	chooseApp(term)
	term.Press("Tab", "Tab", "Tab", "Tab")
	term.Type("try once")
	term.Press("Enter")
	closed(s, term)
	waitShown(s, "app")
	term.Expect("Extension failed")
	term.Expect("Pane is dead")
	repair()
	pick(term)
	term.Type("app")
	term.Press("Escape")
	term.Expect("exited before reporting ready")
	term.Type("u")
	term.Expect("Retry and send unsent prompt")
	term.Press("Down", "Enter")
	term.Expect("prompt queued")
	term.Type("q")
	closed(s, term)
	waitShown(s, "app")
	term.Expect("ok: try once")
}
