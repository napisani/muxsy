package main

import (
	"os"
	"strings"
	"testing"

	"github.com/napisani/muxsy/internal/automations/program"
	"github.com/napisani/muxsy/internal/ui/mcp"
)

// What agents and people read about a program names every function it can
// call; the list is written by hand in each.
func TestEveryProgramFunctionIsDocumented(t *testing.T) {
	documents := map[string]string{"the MCP automation_add description": mcp.AutomationAddDescription}
	text, err := os.ReadFile("../../docs/configuration.md")
	if err != nil {
		t.Fatal(err)
	}
	documents["docs/configuration.md"] = string(text)
	for _, name := range program.Names() {
		for document, text := range documents {
			if !strings.Contains(text, "muxsy."+name) {
				t.Errorf("%s does not name muxsy.%s", document, name)
			}
		}
	}
}
