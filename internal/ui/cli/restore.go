package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"strings"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
	"github.com/napisani/muxsy/internal/ui/present"
)

func bindRestore(set *flag.FlagSet) handler {
	on := hostFlag(set)
	dry := set.Bool("dry-run", false, "say what would be restored, and change nothing")
	layoutOnly := set.Bool("layout-only", false, "rebuild the layout with shells; start no saved programs or agents")
	discard := set.Bool("discard", false, "remove the saved layout instead of restoring it")
	asJSON := set.Bool("json", false, "print what happened as JSON")
	return func(env Env, args []string) int {
		positional, err := parse(set, args)
		if err != nil || len(positional) > 0 || (*discard && (*dry || *asJSON || *layoutOnly)) {
			_, _ = fmt.Fprintln(env.Stderr, "usage: muxsy restore [--dry-run] [--layout-only] [--host HOST] [--json] | muxsy restore --discard [--host HOST]")
			return 2
		}
		if *discard {
			if _, err := call(env, api.LifecycleTimeout, func(ctx context.Context, client *apiclient.Client) (struct{}, error) {
				return struct{}{}, client.RestoreDiscard(ctx, api.RestoreDiscardParams{Host: *on})
			}); err != nil {
				return fail(env, err)
			}
			return 0
		}
		report, err := call(env, api.LifecycleTimeout, func(ctx context.Context, client *apiclient.Client) (api.RestoreReport, error) {
			return client.RestoreRun(ctx, api.RestoreRunParams{Host: *on, DryRun: *dry, LayoutOnly: *layoutOnly})
		})
		if errors.Is(err, api.ErrNoSnapshot) {
			return fail(env, errors.New("nothing to restore: no saved layout is pinned, which happens when the multiplexer restarts"))
		}
		if err != nil {
			return fail(env, err)
		}
		if *asJSON {
			printJSON(env, report)
		} else {
			printRestore(env, report, *dry)
		}
		if len(report.Failed) > 0 {
			return 1
		}
		return 0
	}
}

// printRestore says what a restore did, one line for each kind of outcome.
func printRestore(env Env, report api.RestoreReport, dry bool) {
	say := func(format string, args ...any) { _, _ = fmt.Fprintf(env.Stdout, format+"\n", args...) }
	verb := "restored"
	if dry {
		verb = "would restore"
		say("dry run: nothing was changed")
	}
	say("layout saved %s", report.Source.Local().Format(time.DateTime))
	if len(report.Restored) > 0 {
		say("%s: %s", verb, names(report.Restored))
	}
	if len(report.Skipped) > 0 {
		say("skipped, already live: %s", names(report.Skipped))
	}
	for _, started := range report.Started {
		line := fmt.Sprintf("started %s in %s", present.Printable(started.Program), present.Printable(started.Session))
		if started.Agent != "" {
			line += " as " + started.Agent
		}
		say("%s", line)
	}
	for _, fallback := range report.Fallbacks {
		say("left as a shell: %s in %s, %s: %s", present.Printable(fallback.Program), present.Printable(fallback.Session), present.Printable(fallback.Window), present.Printable(fallback.Reason))
	}
	for _, failure := range report.Failed {
		say("failed: %s: %s", present.Printable(failure.Session), present.Printable(failure.Error))
	}
	warn(env, report.Warnings)
}

func names(sessions []string) string {
	printable := make([]string, len(sessions))
	for index, name := range sessions {
		printable[index] = present.Printable(name)
	}
	return strings.Join(printable, ", ")
}
