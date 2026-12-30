package webui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// scaffold is a new plugin's starting files: one view under More that reads
// the Session it is opened in. ID and TITLE are filled in.
var scaffold = map[string]string{
	"plugin.json": `{"id":"ID","sdk":1,"entry":"index.ts","backend":"backend.lua"}
`,
	"index.ts": `import type { Plugin } from "@muxsy/sdk";
import { View } from "./View.tsx";

export default {
  id: "ID",
  sdk: 1,
  view: { title: "TITLE", render: View },
} satisfies Plugin;
`,
	"View.tsx": `import { hostOf, useDaemon, type ViewProps } from "@muxsy/sdk";
import styles from "./view.module.css";

/** Opened from More in a Session. */
export function View({ session }: ViewProps) {
  const { list } = useDaemon();
  const panes = new Set(session.windows.flatMap((window) => window.panes.map((pane) => pane.id)));
  const agents =
    list?.agents.filter((agent) => hostOf(agent.host) === session.host && panes.has(agent.pane)) ?? [];

  return (
    <section className={styles.view}>
      <h2>TITLE</h2>
      <p>
        {session.name} has {agents.length} {agents.length === 1 ? "agent" : "agents"}.
      </p>
    </section>
  );
}
`,
	"view.module.css": `.view {
  display: flex;
  flex-direction: column;
  gap: var(--space-4);
  padding: var(--space-6) var(--gutter);
}

.view h2 {
  color: var(--color-text-strong);
  font-size: var(--text-lg);
}
`,
	"backend.lua": `local plugin = ...

plugin.operation("status", { output = { type = "object" } }, function()
  return { id = plugin.id, sessions = #plugin.muxsy.sessions("local") }
end)
`,
	"README.md": `# TITLE

Open TITLE under More for the agents in this Session. The status operation counts this host's Sessions.
`,
}

// NewPlugin writes a new plugin's starting files into src and answers its
// directory and their names. It refuses an ID that is taken or malformed.
func NewPlugin(src, id, title string) (string, []string, error) {
	title = strings.TrimSpace(title)
	if !pluginName.MatchString(id) || !strings.Contains(id, ".") {
		return "", nil, errors.New("a plugin id is lowercase words joined by dots, such as acme.deploys")
	}
	if title == "" || len(title) > 60 || strings.ContainsAny(title, "\"\\<>{}\n") {
		return "", nil, errors.New("a title is up to 60 characters without quotes, brackets or braces")
	}
	dir := filepath.Join(src, id)
	if err := os.Mkdir(dir, 0o700); err != nil {
		if errors.Is(err, os.ErrExist) {
			return "", nil, fmt.Errorf("a plugin named %s is already in %s", id, src)
		}
		return "", nil, err
	}
	names := make([]string, 0, len(scaffold))
	for name, body := range scaffold {
		body = strings.ReplaceAll(strings.ReplaceAll(body, "ID", id), "TITLE", title)
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o600); err != nil {
			return "", nil, err
		}
		names = append(names, name)
	}
	slices.Sort(names)
	return dir, names, nil
}
