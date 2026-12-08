package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"time"

	"github.com/napisani/muxsy/api"
)

// runPair mints a pairing code, or lists or revokes pairings:
//
//	muxsy host pair NAME [--json] | muxsy host pairings [--json] | muxsy host revoke ID|NAME
func runPair(env Env, args []string) int {
	ctx, cancel := context.WithTimeout(context.Background(), connectTimeout)
	defer cancel()
	client, err := env.Connect(ctx)
	if err != nil {
		_, _ = fmt.Fprintln(env.Stderr, err)
		return 1
	}
	defer func() { _ = client.Close() }()
	asJSON := slices.Contains(args, "--json")
	args = slices.DeleteFunc(slices.Clone(args), func(arg string) bool { return arg == "--json" })
	var answer any
	switch {
	case len(args) == 2 && args[0] == "pair":
		var code api.PairCode
		err = client.Call(ctx, api.MethodPairCreate, api.PairCreateParams{Label: args[1], Kind: api.PairPeer}, &code)
		answer = code
		if err == nil && !asJSON {
			_, _ = fmt.Fprintf(env.Stdout, "pairing code for %s, valid until %s:\n%s\n", args[1], code.Expires.Local().Format(time.Kitchen), code.Code)
		}
	case len(args) == 1 && args[0] == "pairings":
		var listed []api.Pairing
		err = client.Call(ctx, api.MethodPairList, nil, &listed)
		answer = listed
		if err == nil && !asJSON {
			for _, pairing := range listed {
				_, _ = fmt.Fprintf(env.Stdout, "%s\t%s\t%s\t%s\n", pairing.ID, pairing.Label, pairing.Kind, pairing.Created.Local().Format(time.DateTime))
			}
		}
	case len(args) == 2 && args[0] == "revoke":
		var revoked api.Pairing
		err = client.Call(ctx, api.MethodPairRevoke, api.PairRevokeParams{Pairing: args[1]}, &revoked)
		answer = revoked
		if err == nil && !asJSON {
			_, _ = fmt.Fprintf(env.Stdout, "revoked %s\n", revoked.ID)
		}
	default:
		env.Usage()
		return 2
	}
	if err != nil {
		_, _ = fmt.Fprintln(env.Stderr, err)
		return 1
	}
	if asJSON {
		_ = json.NewEncoder(env.Stdout).Encode(answer)
	}
	return 0
}
