package cli

import (
	"context"
	"flag"
	"fmt"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
)

func bindFeedback(set *flag.FlagSet) handler {
	return func(env Env, args []string) int {
		if set.Parse(args) != nil || set.NArg() == 0 {
			_, _ = fmt.Fprintln(env.Stderr, "usage: muxsy feedback TEXT|-")
			return 2
		}
		text, err := messageText(env, set.Args())
		if err != nil {
			return fail(env, err)
		}
		return withClient(env, orchestrateTimeout, func(ctx context.Context, client *apiclient.Client) error {
			if err := client.SubmitFeedback(ctx, api.FeedbackParams{Text: text}); err != nil {
				return err
			}
			_, err := fmt.Fprintln(env.Stdout, "Feedback recorded locally.")
			return err
		})
	}
}
