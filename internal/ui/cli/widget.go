package cli

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"io"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
)

func bindWidget(set *flag.FlagSet) handler {
	templates := set.Bool("templates", false, "List saved template IDs and titles instead of reading stdin.")
	read := set.Bool("read", false, "Print the Session's widgets instead of reading stdin.")
	id := set.String("id", "", "With --read, print this widget whole.")
	revision := set.Uint64("revision", 0, "With --read and --id, print the HTML an earlier revision had.")
	run := set.String("run", "", "With --read outside an agent, the live run whose Session to read.")
	return func(env Env, args []string) int {
		if set.Parse(args) != nil || set.NArg() != 0 || *templates && *read || !*read && (*id+*run != "" || *revision != 0) {
			return 2
		}
		var p api.WidgetOpenParams
		if !*templates && !*read {
			if env.Stdin == nil {
				return fail(env, errors.New("widget needs JSON on stdin"))
			}
			data, err := io.ReadAll(io.LimitReader(env.Stdin, api.MaxMessageBytes+1))
			if err != nil {
				return fail(env, err)
			}
			if len(data) > api.MaxMessageBytes || json.Unmarshal(data, &p) != nil {
				return fail(env, errors.New("invalid widget JSON on stdin"))
			}
		}
		return withClient(env, orchestrateTimeout, func(ctx context.Context, c *apiclient.Client) error {
			if *templates {
				list, err := c.WidgetTemplates(ctx)
				if err != nil {
					return err
				}
				return json.NewEncoder(env.Stdout).Encode(list)
			}
			if *read {
				list, err := c.ReadWidgets(ctx, api.WidgetReadParams{Run: *run, ID: *id, Revision: *revision})
				if err != nil {
					return err
				}
				return json.NewEncoder(env.Stdout).Encode(list)
			}
			ref, err := c.OpenWidget(ctx, p)
			if err != nil {
				return err
			}
			return json.NewEncoder(env.Stdout).Encode(ref)
		})
	}
}
