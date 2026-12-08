package cli

import (
	"context"
	"fmt"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/ui/present"
)

// runList prints the listed Sessions, most recently attached first, or with
// --all every Session, including those session.listing hooks hide.
func runList(env Env, args []string) int {
	all := len(args) == 1 && args[0] == "--all"
	if len(args) > 1 || (len(args) == 1 && !all) {
		env.Usage()
		return 2
	}
	ctx, cancel := context.WithTimeout(context.Background(), connectTimeout)
	defer cancel()
	client, err := env.Connect(ctx)
	var list api.SessionList
	if err == nil {
		defer func() { _ = client.Close() }()
		list, err = client.ListSessions(ctx)
	}
	if err != nil {
		_, _ = fmt.Fprintln(env.Stderr, err)
		return 1
	}
	rows := list.Visible()
	if all {
		rows = list.All
	}
	present.ByRecency(rows)
	for _, line := range formatListRows(rows, list.Agents) {
		_, _ = fmt.Fprintln(env.Stdout, line)
	}
	return 0
}

// formatListRows is one line per Session: its agents' icons, if any has
// agents, then its name.
func formatListRows(rows []api.Session, agents []api.Agent) []string {
	statuses := make([]string, len(rows))
	hasStatus := false
	for index, row := range rows {
		statuses[index] = present.Status(row, agents)
		hasStatus = hasStatus || statuses[index] != ""
	}
	lines := make([]string, 0, len(rows))
	for index, row := range rows {
		prefix := ""
		if statuses[index] != "" {
			prefix = statuses[index] + " "
		} else if hasStatus {
			prefix = "   "
		}
		lines = append(lines, prefix+present.Qualified(row.Host, row.Name))
	}
	return lines
}

// runKill removes the session called name: "host/" and a name or
// short id for another host's, which its daemon then removes.
func runKill(env Env, name string) int {
	ctx, cancel := context.WithTimeout(context.Background(), api.LifecycleTimeout)
	defer cancel()
	client, err := env.Connect(ctx)
	var removed api.Removed
	if err == nil {
		defer func() { _ = client.Close() }()
		removed, err = client.RemoveNamed(ctx, name, env.Caller)
	}
	for _, warning := range removed.Warnings {
		_, _ = fmt.Fprintln(env.Stderr, "warning: "+warning)
	}
	if err != nil {
		_, _ = fmt.Fprintln(env.Stderr, err)
		return 1
	}
	return 0
}

// runSet changes one setting of a session through the daemon.
func runSet(env Env, address, setting, value string) int {
	ctx, cancel := context.WithTimeout(context.Background(), connectTimeout)
	defer cancel()
	client, err := env.Connect(ctx)
	if err == nil {
		defer func() { _ = client.Close() }()
		err = client.SetSession(ctx, api.SessionSetParams{Session: address, Setting: setting, Value: value})
	}
	if err != nil {
		_, _ = fmt.Fprintln(env.Stderr, err)
		return 1
	}
	return 0
}
