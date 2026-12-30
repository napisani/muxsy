// Package plugintest checks the runtime contract independently of the language.
package plugintest

import (
	"encoding/json"
	"errors"
	"testing"

	"github.com/napisani/muxsy/internal/plugins"
)

// Contract takes source that registers one echo operation returning
// {value: input.value, agent: caller.agent}, and publishes "closed" on disposal.
func Contract(t *testing.T, runtime plugins.Runtime, host plugins.Host, source string) {
	t.Helper()
	var signals []string
	host.Publish = func(signal string) { signals = append(signals, signal) }
	backend, err := runtime.Load(t.Context(), source, host)
	if err != nil {
		t.Fatal(err)
	}
	defer backend.Close()
	if ops := backend.Registered().Operations; len(ops) != 1 || ops[0].Name != "echo" || len(signals) != 0 {
		t.Fatalf("loading: operations %+v, signals %v", ops, signals)
	}
	caller := plugins.Caller{Kind: "agent", Agent: "a3"}
	if _, err := backend.Call(t.Context(), plugins.Tool, "echo", nil, caller); !errors.Is(err, plugins.ErrNoHandler) {
		t.Fatalf("an operation is not a tool: %v", err)
	}
	answer, err := backend.Call(t.Context(), plugins.Operation, "echo", json.RawMessage(`{"value":[1,2]}`), caller)
	var got struct {
		Agent string
		Value []int
	}
	if err != nil || json.Unmarshal(answer, &got) != nil || got.Agent != "a3" || len(got.Value) != 2 || got.Value[0] != 1 || got.Value[1] != 2 {
		t.Fatalf("call: %s, %v", answer, err)
	}
	if _, err := backend.Call(t.Context(), plugins.Dispose, "", nil, plugins.Caller{Kind: "event"}); err != nil || len(signals) != 1 || signals[0] != "closed" {
		t.Fatalf("dispose: %v, %v", signals, err)
	}
}
