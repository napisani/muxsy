package cli

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
)

func bindPlugins(set *flag.FlagSet) handler {
	return func(env Env, args []string) int {
		if set.Parse(args) != nil {
			return 2
		}
		if set.NArg() == 1 && set.Arg(0) == "types" {
			return withClient(env, orchestrateTimeout, func(ctx context.Context, c *apiclient.Client) error {
				doc, err := c.ReadDoc(ctx, api.DocsReadParams{Doc: "sdk", Declarations: true})
				if err != nil {
					return err
				}
				_, err = fmt.Fprint(env.Stdout, doc.Text)
				return err
			})
		}
		if set.Arg(0) == "call" {
			input := json.RawMessage(set.Arg(3))
			if set.NArg() < 3 || set.NArg() > 4 || set.NArg() == 4 && !json.Valid(input) {
				_, _ = fmt.Fprintln(env.Stderr, "usage: muxsy plugins call ID OPERATION [JSON]")
				return 2
			}
			if len(input) == 0 {
				input = nil
			}
			return withClient(env, 70*time.Second, func(ctx context.Context, c *apiclient.Client) error {
				answer, err := c.CallPlugin(ctx, api.PluginCallParams{Plugin: set.Arg(1), Operation: set.Arg(2), Params: input})
				if err != nil {
					return err
				}
				printJSON(env, answer.Result)
				return nil
			})
		}
		if set.NArg() == 3 && set.Arg(0) == "new" {
			return withClient(env, orchestrateTimeout, func(ctx context.Context, c *apiclient.Client) error {
				made, err := c.NewPlugin(ctx, api.PluginNewParams{ID: set.Arg(1), Title: set.Arg(2)})
				if err != nil {
					return err
				}
				printJSON(env, made)
				return nil
			})
		}
		if set.NArg() == 1 || set.NArg() > 3 {
			_, _ = fmt.Fprintln(env.Stderr, "usage: muxsy plugins [types | rollback|disable|enable ID [EXPECTED] | new ID TITLE | call ID OPERATION [JSON]]")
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
