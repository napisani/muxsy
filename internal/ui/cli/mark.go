package cli

import (
	"context"
	"flag"
	"fmt"
	"strings"
	"time"

	"github.com/napisani/muxsy/api"
)

// markActions are the actions agent mark takes, as agent.mark names them.
var markActions = []api.MarkAction{api.MarkSeen, api.MarkSnooze, api.MarkUnsnooze, api.MarkSettle, api.MarkUnsettle, api.MarkPin, api.MarkUnpin}

// runMark sets what you mark on an agent, so an inbox shows what is left for
// you: `muxsy agent mark [--until WHEN] [--through TIME] AGENT ACTION`.
func bindMark(set *flag.FlagSet) handler {
	until := set.String("until", "", "for snooze: how long, such as 2h, or a time such as 2026-11-30T09:00:00Z")
	through := set.String("through", "", "for seen: the time you saw it up to, as RFC 3339; now by default")
	asJSON := set.Bool("json", false, "print the agent as JSON")
	return func(env Env, args []string) int {
		if set.Parse(args) != nil || set.NArg() != 2 {
			names := make([]string, len(markActions))
			for index, action := range markActions {
				names[index] = string(action)
			}
			_, _ = fmt.Fprintln(env.Stderr, "usage: muxsy agent mark [--until WHEN] [--through TIME] [--json] AGENT "+strings.Join(names, "|"))
			return 2
		}
		now := time.Now()
		params := api.MarkParams{Agent: set.Arg(0), Action: api.MarkAction(set.Arg(1))}
		var err error
		if params.Until, err = parseWhen(*until, now); err != nil {
			return fail(env, fmt.Errorf("--until: %w", err))
		}
		if params.Through, err = parseWhen(*through, now); err != nil {
			return fail(env, fmt.Errorf("--through: %w", err))
		}
		ctx, cancel := context.WithTimeout(context.Background(), orchestrateTimeout)
		defer cancel()
		client, err := env.Connect(ctx)
		if err != nil {
			return fail(env, err)
		}
		defer client.Close()
		result, err := client.Mark(ctx, params)
		if err != nil {
			return fail(env, err)
		}
		if *asJSON {
			printJSON(env, result.Agent)
			return 0
		}
		line := result.Agent.ID
		if attention := result.Agent.Attention; attention != nil {
			line += " " + string(attention.Status)
			if attention.Status == api.AttentionSnoozed {
				line += " until " + attention.SnoozedUntil.Local().Format(time.DateTime)
			}
			if attention.Pinned {
				line += " (pinned)"
			}
		}
		_, _ = fmt.Fprintln(env.Stdout, line)
		return 0
	}
}

// parseWhen reads a time given as a time after now, such as 2h, or as an
// RFC 3339 time; empty is the zero time.
func parseWhen(text string, now time.Time) (time.Time, error) {
	if text == "" {
		return time.Time{}, nil
	}
	if after, err := time.ParseDuration(text); err == nil {
		return now.Add(after), nil
	}
	at, err := time.Parse(time.RFC3339, text)
	if err != nil {
		return time.Time{}, fmt.Errorf("%q is neither a duration such as 2h nor an RFC 3339 time", text)
	}
	return at, nil
}
