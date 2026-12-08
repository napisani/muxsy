package cli_test

import (
	"strings"
	"testing"

	"github.com/rogpeppe/go-internal/testscript"

	"github.com/napisani/muxsy/e2e/sandbox"
)

func TestMain(m *testing.M) { sandbox.Main(m) }

// TestScripts runs each testdata script against the real muxsy, in a sandbox
// of its own: $MUXSY_CONFIG is its init.lua, and tmux its private server.
func TestScripts(t *testing.T) {
	testscript.Run(t, testscript.Params{
		Dir: "testdata",
		Setup: func(env *testscript.Env) error {
			s, err := sandbox.Open()
			if err != nil {
				return err
			}
			env.Defer(func() {
				if err := s.Close(); err != nil {
					env.T().Fatal(err)
				}
			})
			for _, variable := range s.Env() {
				name, value, _ := strings.Cut(variable, "=")
				env.Setenv(name, value)
			}
			return nil
		},
	})
}
