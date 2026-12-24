package cli

import (
	"context"
	"flag"
	"fmt"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
)

func bindPlugins(set *flag.FlagSet) handler {
	return func(env Env, args []string) int {
		if set.Parse(args) != nil || set.NArg() == 1 || set.NArg() > 3 {
			_, _ = fmt.Fprintln(env.Stderr, "usage: muxsy plugins [rollback|disable|enable ID [EXPECTED]]")
			return 2
		}
		return withClient(env, orchestrateTimeout, func(ctx context.Context, c *apiclient.Client) error {
			var status api.PluginStatus
			if err := c.Call(ctx, api.MethodWebPlugins, api.PluginParams{}, &status); err != nil {
				return err
			}
			if set.NArg() != 0 {
				p := api.PluginParams{Action: set.Arg(0), ID: set.Arg(1), Expected: set.Arg(2)}
				if set.NArg() == 2 {
					for _, plugin := range status.Plugins {
						if plugin.ID == p.ID {
							p.Expected = plugin.Active
						}
					}
				}
				if err := c.Call(ctx, api.MethodWebPlugins, p, &status); err != nil {
					return err
				}
			}
			printJSON(env, status)
			return nil
		})
	}
}
