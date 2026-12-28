package main

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/config"
	"github.com/napisani/muxsy/internal/host"
	"github.com/napisani/muxsy/internal/ui/cli"
	"github.com/napisani/muxsy/internal/ui/present"
)

func runMesh(env environment, args []string) int {
	if len(args) > 0 {
		set := flag.NewFlagSet("muxsy mesh "+args[0], flag.ContinueOnError)
		set.SetOutput(env.stderr)
		switch args[0] {
		case "status":
			return runMeshStatus(env, set, args[1:])
		case "exchange-ssh":
			return runMeshExchange(env, set, args[1:])
		}
	}
	usage(env.stderr)
	return 2
}

func runMeshStatus(env environment, set *flag.FlagSet, args []string) int {
	asJSON := cli.MeshStatusFlag(set)
	if set.Parse(args) != nil || set.NArg() > 1 {
		usage(env.stderr)
		return 2
	}
	peers, err := selectedMeshPeers(env, set.Arg(0))
	if err != nil {
		return meshError(env, err)
	}
	checks := make([]api.MeshPeer, 0, len(peers))
	missing := false
	for _, peer := range peers {
		check := checkMeshPeer(context.Background(), peer)
		if _, ready := meshDestination(check, host.SSHReady); !ready {
			missing = true
		}
		checks = append(checks, check)
	}
	if *asJSON {
		encoder := json.NewEncoder(env.stdout)
		encoder.SetIndent("", "  ")
		if err := encoder.Encode(checks); err != nil {
			return meshError(env, err)
		}
	} else {
		printMeshStatus(env, checks)
	}
	if missing {
		return 1
	}
	return 0
}

func selectedMeshPeers(env environment, name string) ([]host.Config, error) {
	settings, err := config.Load(env.configPath, config.Deps{
		Host: env.self, Logger: env.logger, Events: configEvents(), Settings: configSettings(),
	})
	if err != nil {
		return nil, err
	}
	var hosts []host.Config
	if settings != nil {
		hosts, _ = host.Setting.Get(settings)
	}
	return selectPeers(hosts, env.self, name)
}

func selectPeers(hosts []host.Config, self host.Name, name string) ([]host.Config, error) {
	peers, err := host.Peers(hosts, self)
	if name == "" || err != nil {
		return peers, err
	}
	for _, peer := range peers {
		if string(peer.Name) == name {
			return []host.Config{peer}, nil
		}
	}
	return nil, fmt.Errorf("%q is not a configured peer on this machine", name)
}

func meshStatus(ctx context.Context, settings *config.Live, self host.Name, params api.MeshStatusParams) (api.MeshStatus, error) {
	configs, _ := host.Setting.Get(settings)
	peers, err := selectPeers(configs, self, params.Host)
	if err != nil {
		return api.MeshStatus{}, err
	}
	status := api.MeshStatus{Peers: make([]api.MeshPeer, 0, len(peers))}
	for _, peer := range peers {
		status.Peers = append(status.Peers, checkMeshPeer(ctx, peer))
		if err := ctx.Err(); err != nil {
			return api.MeshStatus{}, err
		}
	}
	return status, nil
}

func checkMeshPeer(ctx context.Context, peer host.Config) api.MeshPeer {
	routes := peer.Destinations()
	check := api.MeshPeer{Host: string(peer.Name), Routes: make([]api.MeshRoute, len(routes))}
	for i, route := range routes {
		check.Routes[i] = api.MeshRoute{Destination: route, Status: string(host.ProbeSSH(ctx, route))}
	}
	return check
}

func meshDestination(p api.MeshPeer, status host.SSHStatus) (string, bool) {
	for _, route := range p.Routes {
		if route.Status == string(status) {
			return route.Destination, true
		}
	}
	return "", false
}

func printMeshStatus(env environment, peers []api.MeshPeer) {
	if len(peers) == 0 {
		fmt.Fprintln(env.stdout, "No peers configured for this machine.")
	}
	for _, peer := range peers {
		fmt.Fprintln(env.stdout, peer.Host)
		for _, route := range peer.Routes {
			fmt.Fprintf(env.stdout, "  %s: %s\n", present.Line(route.Destination), route.Status)
		}
	}
}

func runMeshExchange(env environment, set *flag.FlagSet, args []string) int {
	opts := cli.MeshExchangeFlags(set)
	if set.Parse(args) != nil || !meshExchangeTargets(*opts, set.Args()) {
		usage(env.stderr)
		return 2
	}
	if !meshTerminal(env.stdin) {
		return meshError(env, errors.New("mesh exchange-ssh needs an interactive terminal to approve SSH access"))
	}
	return exchangeMeshKeys(env, bufio.NewReader(env.stdin), set.Arg(0), *opts)
}

func meshTerminal(file *os.File) bool {
	if file == nil {
		return false
	}
	info, err := file.Stat()
	return err == nil && info.Mode()&os.ModeCharDevice != 0
}

func meshError(env environment, err error) int {
	fmt.Fprintln(env.stderr, err)
	return 1
}

func meshExchangeTargets(opts cli.MeshExchangeOptions, args []string) bool {
	if opts.TrustFrom != "" && opts.Fingerprint != "" {
		return false
	}
	if (opts.TrustFrom != "" || opts.Fingerprint != "") && opts.Destination == "" {
		return false
	}
	if opts.All {
		return len(args) == 0 && opts.Destination == ""
	}
	return len(args) == 1 && args[0] != ""
}

func exchangeMeshKeys(env environment, input *bufio.Reader, name string, opts cli.MeshExchangeOptions) int {
	if err := host.ValidatePeerKeyFile(opts.PeerKey); err != nil {
		return meshError(env, err)
	}
	peers, err := selectedMeshPeers(env, name)
	if err != nil {
		return meshError(env, err)
	}
	if len(peers) == 0 {
		printMeshStatus(env, nil)
		return 0
	}
	if opts.PublicKey == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return meshError(env, err)
		}
		opts.PublicKey = filepath.Join(home, ".ssh", "id_ed25519.pub")
	}
	ctx := context.Background()
	key, err := host.LocalPublicKey(ctx, opts.PublicKey)
	if err != nil {
		return meshError(env, err)
	}
	status := 0
	for _, peer := range peers {
		if err := exchangeMeshPeer(ctx, env, input, peer, key, opts); err != nil {
			status = meshError(env, fmt.Errorf("%s: %w", peer.Name, err))
			if errors.Is(err, errMeshApproval) {
				break
			}
		}
	}
	return status
}

func exchangeMeshPeer(ctx context.Context, env environment, input *bufio.Reader, peer host.Config, key host.PublicKey, opts cli.MeshExchangeOptions) error {
	via, err := meshExchangeRoute(ctx, env, input, peer, opts)
	if err != nil {
		return err
	}
	fmt.Fprintf(env.stdout, "Install this machine's key %s on %s via %s? [y/N] ", key.Fingerprint, peer.Name, present.Line(via))
	approved, err := approveMeshKey(input)
	if err != nil {
		return err
	}
	if !approved {
		fmt.Fprintln(env.stdout, "Login-key exchange skipped; no login keys changed.")
		return nil
	}
	if err := key.AuthorizeOnPeer(via, env.stdout, env.stderr); err != nil {
		return fmt.Errorf("could not authorize the key on %s: %w", via, err)
	}
	if host.ProbeSSH(ctx, via) != host.SSHReady {
		return errors.New("outbound key written, but public-key login could not be verified; check your OpenSSH identity")
	}
	other, err := host.PeerPublicKey(ctx, via, opts.PeerKey)
	if err != nil {
		return fmt.Errorf("outbound login works; reverse key not installed: %w", err)
	}
	fmt.Fprintf(env.stdout, "Authorize %s's key %s to log in here? [y/N] ", peer.Name, other.Fingerprint)
	approved, err = approveMeshKey(input)
	if err != nil {
		return fmt.Errorf("outbound login works; reverse key not installed: %w", err)
	}
	if !approved {
		return errors.New("outbound login works; reverse key not installed (declined)")
	}
	out, err := other.AuthorizeLocally(ctx)
	if err != nil {
		return fmt.Errorf("outbound login works; reverse key not installed: %w", err)
	}
	fmt.Fprint(env.stdout, string(out))
	fmt.Fprintln(env.stdout, "Reverse key authorized locally; reverse network reachability and login were not tested.")
	return nil
}

func meshExchangeRoute(ctx context.Context, env environment, input *bufio.Reader, peer host.Config, opts cli.MeshExchangeOptions) (string, error) {
	if opts.Destination != "" {
		return meshNamedRoute(ctx, env, input, peer, opts)
	}
	check := checkMeshPeer(ctx, peer)
	printMeshStatus(env, []api.MeshPeer{check})
	for _, status := range []host.SSHStatus{host.SSHReady, host.SSHNeedsLogin} {
		if via, ok := meshDestination(check, status); ok {
			return via, nil
		}
	}
	return "", errors.New("no trusted SSH destination is reachable; for a new host key, specify --destination and either --trust-from or --host-key")
}

func meshNamedRoute(ctx context.Context, env environment, input *bufio.Reader, peer host.Config, opts cli.MeshExchangeOptions) (string, error) {
	via := opts.Destination
	if !slices.Contains(peer.Destinations(), via) {
		return "", fmt.Errorf("%s is not a configured SSH destination for %s", present.Line(via), peer.Name)
	}
	if opts.TrustFrom != "" || opts.Fingerprint != "" {
		if err := enrollMeshHostKey(ctx, env, input, opts); err != nil {
			return "", err
		}
	}
	status := host.ProbeSSH(ctx, via)
	if status != host.SSHReady && status != host.SSHNeedsLogin {
		return "", fmt.Errorf("%s: %s", present.Line(via), status)
	}
	return via, nil
}

func enrollMeshHostKey(ctx context.Context, env environment, input *bufio.Reader, opts cli.MeshExchangeOptions) error {
	trust, err := host.VerifyHostTrust(ctx, opts.Destination, opts.TrustFrom, opts.Fingerprint)
	if err != nil {
		return err
	}
	fmt.Fprintf(env.stdout, "Save the verified host key %s for %s in ~/.ssh/known_hosts? [y/N] ", trust.Fingerprint, trust.Name)
	approved, err := approveMeshKey(input)
	if err != nil {
		return err
	}
	if !approved {
		return errors.New("host key not saved (declined); no login keys changed")
	}
	if err := trust.Add(ctx); err != nil {
		return fmt.Errorf("could not save the host key: %w", err)
	}
	fmt.Fprintln(env.stdout, "Host key saved in ~/.ssh/known_hosts.")
	return nil
}

var errMeshApproval = errors.New("confirmation input closed; did not approve the key")

func approveMeshKey(input *bufio.Reader) (bool, error) {
	line, err := input.ReadSlice('\n')
	if err != nil {
		return false, errMeshApproval
	}
	answer := strings.ToLower(strings.TrimSpace(string(line)))
	return answer == "y" || answer == "yes", nil
}
