package antigravity_test

import (
	"slices"
	"testing"

	"github.com/napisani/muxsy/internal/agents/antigravity"
)

func TestHookCommandsHonorEnableAndHandlerType(t *testing.T) {
	t.Parallel()
	for _, sample := range []struct {
		name, settings string
		want           []string
	}{
		{"enabled", `{"muxsy":{"enabled":true,"Stop":[{"type":"command","command":"notify"}]},"other":{"enabled":false}}`, []string{"notify"}},
		{"disabled", `{"muxsy":{"enabled":false,"Stop":[{"command":"notify"}]}}`, nil},
		{"non-command", `{"muxsy":{"Stop":[{"type":"http","command":"notify"}]}}`, nil},
	} {
		t.Run(sample.name, func(t *testing.T) {
			commands, err := antigravity.HookCommands([]byte(sample.settings))
			if err != nil || !slices.Equal(commands["Stop"], sample.want) {
				t.Fatalf("commands=%v err=%v", commands, err)
			}
		})
	}
}
