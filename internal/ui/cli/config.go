package cli

import (
	"context"
	"flag"
	"fmt"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
)

func configCommand(method string, pathOnly bool) func(*flag.FlagSet) handler {
	return plain(exactly(0, func(env Env, _ []string) int {
		status, err := call(env, connectTimeout, func(ctx context.Context, client *apiclient.Client) (api.ConfigStatus, error) {
			var status api.ConfigStatus
			err := client.Call(ctx, method, nil, &status)
			return status, err
		})
		if err != nil {
			return fail(env, err)
		}
		switch {
		case pathOnly:
			_, _ = fmt.Fprintln(env.Stdout, status.Source)
		case method == api.MethodConfigValidate:
			_, _ = fmt.Fprintln(env.Stdout, "Configuration valid")
		case method == api.MethodConfigReload:
			_, _ = fmt.Fprintln(env.Stdout, "Configuration loaded:", status.Source)
		default:
			printJSON(env, status)
		}
		return 0
	}))
}
