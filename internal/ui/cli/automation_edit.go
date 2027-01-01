package cli

import (
	"context"
	"flag"
	"fmt"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
)

func bindAutomationUpdate(set *flag.FlagSet) handler {
	revision := set.String("revision", "", "required current runtime revision")
	expect := set.String("expect", "", "expected result, empty to clear")
	prompt := set.String("prompt", "", "replacement prompt")
	run := set.String("run", "", "replacement Lua body from file or -")
	asJSON := set.Bool("json", false, "print the automation as JSON")
	return func(env Env, args []string) int {
		if set.Parse(args) != nil || set.NArg() != 1 || *revision == "" {
			_, _ = fmt.Fprintln(env.Stderr, "usage: muxsy automation update --revision REV [--expect TEXT] [--prompt TEXT | --run FILE|-] [HOST/]NAME")
			return 2
		}
		var change api.AutomationChanges
		set.Visit(func(f *flag.Flag) {
			switch f.Name {
			case "expect":
				change.Expect = expect
			case "prompt":
				change.Prompt = prompt
			}
		})
		if *run != "" {
			body, err := programText(env, *run)
			if err != nil {
				return fail(env, err)
			}
			change.Run = &body
		}
		return withClient(env, connectTimeout+callTimeout, func(ctx context.Context, c *apiclient.Client) error {
			a, err := c.AutomationUpdate(ctx, api.AutomationUpdateParams{Automation: set.Arg(0), ExpectedRevision: *revision, Changes: change})
			if err != nil {
				return err
			}
			if *asJSON {
				printJSON(env, a)
			} else {
				_, _ = fmt.Fprintln(env.Stdout, "Updated for future runs: "+describeAutomation(a))
			}
			return nil
		})
	}
}

func bindAutomationReport(set *flag.FlagSet) handler {
	state := set.String("state", "", "done or blocked")
	ref := set.String("ref", "", "short evidence reference, not credentials")
	asJSON := set.Bool("json", false, "print the report as JSON")
	return func(env Env, args []string) int {
		if set.Parse(args) != nil || set.NArg() != 1 || *state == "" {
			_, _ = fmt.Fprintln(env.Stderr, "usage: muxsy automation report --state done|blocked [--ref REF] SUMMARY")
			return 2
		}
		return withClient(env, connectTimeout+callTimeout, func(ctx context.Context, c *apiclient.Client) error {
			report, err := c.AutomationReport(ctx, api.AutomationReportParams{State: *state, Summary: set.Arg(0), Ref: *ref})
			if err != nil {
				return err
			}
			if *asJSON {
				printJSON(env, report)
			} else {
				_, _ = fmt.Fprintln(env.Stdout, "Reported "+report.State)
			}
			return nil
		})
	}
}
