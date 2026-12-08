package daemon_test

import (
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/napisani/muxsy/e2e/sandbox"
)

func TestClientConfigReturnsOpaqueBlocksAndKeepsTheLastGoodReload(t *testing.T) {
	s := sandbox.New(t)
	const initial = `ui_config = {
  ["other-ui"] = {
    theme = { colors = { "amber", "black" }, transparent = false },
    keymaps = { quit = "q" },
    empty = {},
    empty_list = empty_array(),
  },
}`
	s.WriteConfig(initial)
	s.NewSession("alpha")
	client := s.Client()
	ctx := t.Context()
	read := func(ui string) string {
		t.Helper()
		body, err := client.UIConfig(ctx, ui)
		if err != nil {
			t.Fatal(err)
		}
		return string(body)
	}
	const want = `{"empty":{},"empty_list":[],"keymaps":{"quit":"q"},"theme":{"colors":["amber","black"],"transparent":false}}`
	if got := read("other-ui"); got != want || read("unconfigured") != "{}" {
		t.Fatalf("unexpected client configuration: %s", got)
	}
	if err := client.UISet(ctx, "other-ui", "theme", "remembered"); err != nil {
		t.Fatal(err)
	}
	if got := read("other-ui"); got != want {
		t.Fatalf("remembering UI state changed its Lua configuration: %s", got)
	}

	s.WriteConfig(`ui_config = { ["other-ui"] = { theme = "new" } }`)
	s.Eventually(12*time.Second, func() (bool, string) {
		got, err := client.UIConfig(ctx, "other-ui")
		return err == nil && string(got) == `{"theme":"new"}`, fmt.Sprintf("config=%s err=%v", got, err)
	})

	s.WriteConfig(`local cycle = {}; cycle.self = cycle; ui_config = { ["other-ui"] = cycle }`)
	s.Eventually(12*time.Second, func() (bool, string) {
		list, err := client.ListSessions(ctx)
		warnings := strings.Join(list.Warnings, " ")
		return err == nil && strings.Contains(warnings, "ui_config") && strings.Contains(warnings, "deeply nested"), warnings
	})
	if got := read("other-ui"); got != `{"theme":"new"}` {
		t.Fatalf("invalid reload replaced last good UI config: %s", got)
	}
}
