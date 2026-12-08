package pi

import (
	"bytes"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/command"
)

// CheckSetup reads Pi's extensions for muxsy's, and its mcp.json for the
// MCP server. PI_CODING_AGENT_DIR moves both.
func (Program) CheckSetup(env agents.SetupEnv) []agents.Finding {
	dir := env.Dir("PI_CODING_AGENT_DIR", ".pi", "agent")
	path := filepath.Join(dir, "extensions", "muxsy-agent-state.ts")
	shown := env.Show(path)
	fix := command.Line("mkdir", "-p", "--", filepath.Dir(path)) + " && muxsy agent adapter pi > " + command.Quote(path)
	var extension agents.Finding
	installed, err := os.ReadFile(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		extension = agents.Finding{Severity: agents.Failure, Summary: fmt.Sprintf("no extension at %s, so muxsy cannot tell what Pi is doing", shown), Fix: fix}
	case err != nil:
		extension = agents.Finding{Severity: agents.Failure, Summary: fmt.Sprintf("cannot read %s: %v", shown, err), Fix: fix}
	case !bytes.Equal(installed, Program{}.Adapter()):
		extension = agents.Finding{Severity: agents.Warning, Summary: shown + " is another muxsy's extension", Fix: fix}
	default:
		extension = agents.Finding{Summary: "extension installed at " + shown}
	}
	mcp := filepath.Join(dir, "mcp.json")
	servers, err := agents.ReadMCPJSON(mcp, "mcpServers")
	return []agents.Finding{extension, agents.MCPFinding(env, servers, err, mcp, "pi mcp add muxsy -- muxsy agent mcp")}
}
