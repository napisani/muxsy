package cli

import (
	"context"
	"flag"
	"fmt"
	"slices"
	"strings"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/ui/present"
)

// bindSessionList prints the listed Sessions, most recently attached first, or
// with --all every Session, including those session.listing hooks hide.
func bindSessionList(set *flag.FlagSet) handler {
	all := set.Bool("all", false, "include Sessions that session.listing hooks hide")
	chosen := filterFlag{}
	set.Var(chosen, "filter", "keep only Sessions with this facet `KEY=VALUE`, as host=supermicro or a label; repeat for another facet, or another value of one")
	return func(env Env, args []string) int {
		if set.Parse(args) != nil || set.NArg() != 0 {
			env.Usage()
			return 2
		}
		return runList(env, *all, present.Selection(chosen))
	}
}

// filterFlag collects repeated KEY=VALUE facet choices; KEY= chooses rows
// without the facet.
type filterFlag present.Selection

func (f filterFlag) String() string { return "" }

func (f filterFlag) Set(value string) error {
	key, chosen, ok := strings.Cut(value, "=")
	if !ok || key == "" {
		return fmt.Errorf("a filter is KEY=VALUE, not %q", value)
	}
	f[key] = append(f[key], chosen)
	return nil
}

func runList(env Env, all bool, selected present.Selection) int {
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
	facets, agents := present.NewFacets(list.Facets), present.IndexAgents(list.Agents)
	rows = slices.DeleteFunc(slices.Clone(rows), func(row api.Session) bool {
		return !facets.Matches(present.SessionFacets(row, agents), selected)
	})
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
