package cli

import (
	"context"
	"flag"
	"fmt"
	"io"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
)

func bindDocs(set *flag.FlagSet) handler {
	section := set.String("section", "", "Print only the named section.")
	return func(env Env, args []string) int {
		if set.Parse(args) != nil || set.NArg() > 1 || *section != "" && set.NArg() == 0 {
			_, _ = fmt.Fprintln(env.Stderr, "usage: muxsy docs [ID]")
			return 2
		}
		return withClient(env, orchestrateTimeout, func(ctx context.Context, c *apiclient.Client) error {
			if set.NArg() == 1 {
				doc, err := c.ReadDoc(ctx, api.DocsReadParams{Doc: set.Arg(0), Section: *section})
				if err != nil {
					return err
				}
				_, err = io.WriteString(env.Stdout, doc.Text)
				return err
			}
			list, err := c.Docs(ctx)
			if err != nil {
				return err
			}
			for _, doc := range list.Docs {
				if _, err := fmt.Fprintf(env.Stdout, "%s  %s\n    %s\n", doc.ID, doc.Title, doc.Summary); err != nil {
					return err
				}
			}
			return nil
		})
	}
}
