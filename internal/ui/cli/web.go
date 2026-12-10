package cli

import (
	"context"
	"flag"
	"fmt"
	"net"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/napisani/muxsy/api"
)

// browserLabel is the pairing a browser gets, as muxsy host pairings lists it.
const browserLabel = "browser"

// WebLink is what muxsy web --json prints: the page's addresses, each with a
// one-time pairing code of its own in its fragment, which the browser never
// sends on; the codes expire together.
type WebLink struct {
	Links   []PageLink `json:"links"`
	Expires time.Time  `json:"expires"`
}

// PageLink is one address of the page and how a browser reaches it:
// "tailnet", "loopback" (only this computer), or "lan", a local network's
// address, where the code and the browser's token cross it unencrypted.
type PageLink struct {
	URL   string `json:"url"`
	Reach string `json:"reach"`
}

// reachText introduces a link, by how a browser reaches it.
var reachText = map[pageKind]string{
	lanPage:      "On your local network (plain HTTP: the code and the browser's token cross it unencrypted):",
	tailnetPage:  "Over Tailscale:",
	loopbackPage: "On this computer only:",
}

// linkGap keeps one link's code well apart from the next, so a phone held up
// to one cannot catch the other.
const linkGap = "\n\n\n\n"

// runWeb prints the browser client's addresses with a pairing code for them,
// each a phone can reach as a QR code when the output is a terminal:
//
//	muxsy web [--json] [UI]
func bindWeb(set *flag.FlagSet) handler {
	asJSON := set.Bool("json", false, "print the links as JSON")
	return func(env Env, args []string) int {
		if set.Parse(args) != nil || set.NArg() > 1 {
			_, _ = fmt.Fprintln(env.Stderr, "usage: muxsy web [--json] [UI]")
			return 2
		}
		ctx, cancel := context.WithTimeout(context.Background(), connectTimeout)
		defer cancel()
		link, pages, err := webLink(ctx, env, set.Arg(0))
		if err != nil {
			_, _ = fmt.Fprintln(env.Stderr, err)
			return 1
		}
		if *asJSON {
			printJSON(env, link)
			return 0
		}
		_, _ = fmt.Fprintf(env.Stdout, "Open muxsy in a browser, once, before %s.\n", link.Expires.Local().Format(time.Kitchen))
		codes := terminal(env.Stdout)
		for index, page := range link.Links {
			if index > 0 {
				_, _ = fmt.Fprint(env.Stdout, linkGap)
			}
			_, _ = fmt.Fprintf(env.Stdout, "\n%s\n  %s\n", reachText[pages[index]], page.URL)
			if codes && pages[index] != loopbackPage {
				if block, err := qrBlock(page.URL); err == nil {
					_, _ = fmt.Fprintf(env.Stdout, "\n%s", block)
				}
			}
		}
		if len(link.Links) == 1 && pages[0] == loopbackPage {
			_, _ = fmt.Fprintln(env.Stdout, "\nTo open it from a phone, give this host's entry in init.lua's hosts a listen on every address with a fixed port, such as listen = \"0.0.0.0:7323\", and restart the daemon.")
		}
		return 0
	}
}

func webLink(ctx context.Context, env Env, name string) (WebLink, []pageKind, error) {
	client, err := env.Connect(ctx)
	if err != nil {
		return WebLink{}, nil, err
	}
	defer func() { _ = client.Close() }()
	hello, err := env.Hello(ctx)
	if err != nil {
		return WebLink{}, nil, err
	}
	if hello.Capabilities != nil && !hello.Capabilities.Web {
		return WebLink{}, nil, fmt.Errorf("web is disabled on %s; set capabilities.web = true and restart the daemon", hello.Host)
	}
	if hello.Listen == "" {
		return WebLink{}, nil, fmt.Errorf("the daemon on %s has no network listener for a browser to reach", hello.Host)
	}
	path, err := webAppPath(hello.WebApps, name)
	if err != nil {
		return WebLink{}, nil, err
	}
	host, port, err := net.SplitHostPort(hello.Listen)
	if err != nil {
		return WebLink{}, nil, fmt.Errorf("read the daemon's address %q: %w", hello.Listen, err)
	}
	pages := pageHosts(net.ParseIP(host), interfaceIPs(), namers{local: localNamer(ctx), tailnet: tailnetNamer(ctx)})
	var link WebLink
	kinds := make([]pageKind, 0, len(pages))
	for _, page := range pages {
		// A code pairs once, and the browser keeps a pairing per address, so
		// each link carries its own.
		var code api.PairCode
		if err := client.Call(ctx, api.MethodPairCreate, api.PairCreateParams{Label: browserLabel, Kind: api.PairBrowser}, &code); err != nil {
			return WebLink{}, nil, err
		}
		address := url.URL{Scheme: "http", Host: net.JoinHostPort(page.host, port), Path: path, Fragment: "pair=" + code.Code}
		link.Links = append(link.Links, PageLink{URL: address.String(), Reach: page.kind.String()})
		link.Expires = code.Expires
		kinds = append(kinds, page.kind)
	}
	return link, kinds, nil
}

func webAppPath(apps []api.WebApp, name string) (string, error) {
	if len(apps) == 0 {
		return "", fmt.Errorf("this daemon hosts no web UI; configure web.default_web_ui or web.apps in init.lua and restart")
	}
	if name == "" && len(apps) == 1 {
		return apps[0].Path, nil
	}
	names := make([]string, 0, len(apps))
	for _, app := range apps {
		if app.Name == name || (name == "" && app.Path == "/") {
			return app.Path, nil
		}
		names = append(names, app.Name)
	}
	choices := strings.Join(names, ", ")
	if name != "" {
		return "", fmt.Errorf("no web UI named %q; available: %s", name, choices)
	}
	return "", fmt.Errorf("choose a UI with muxsy web UI; available: %s", choices)
}

// pageKind is how a browser reaches a page host.
type pageKind int

const (
	tailnetPage pageKind = iota
	loopbackPage
	lanPage
)

func (k pageKind) String() string {
	switch k {
	case loopbackPage:
		return "loopback"
	case lanPage:
		return "lan"
	}
	return "tailnet"
}

type pageHost struct {
	host string
	kind pageKind
}

// tailnet is the shared address space Tailscale gives its devices.
var tailnet = net.IPNet{IP: net.IPv4(100, 64, 0, 0), Mask: net.CIDRMask(10, 32)}

// namers name the computer for a link: on the local network by its .local
// name where that resolves to one of the given addresses, and on a tailnet
// by its Tailscale name, each else by the address itself.
type namers struct {
	local   func([]net.IP) string
	tailnet func(net.IP) string
}

// pageHosts are the hosts worth putting in a link to a listener on listen. A
// listener on every address is offered on the local network, over each
// tailnet address, and on loopback; one on a single address, there.
func pageHosts(listen net.IP, interfaces []net.IP, names namers) []pageHost {
	if listen == nil || listen.IsUnspecified() {
		var hosts []pageHost
		if lan := lanIPs(interfaces); len(lan) > 0 {
			hosts = append(hosts, pageHost{host: names.local(lan), kind: lanPage})
		}
		for _, ip := range interfaces {
			if tailnet.Contains(ip) {
				hosts = append(hosts, pageHost{host: names.tailnet(ip), kind: tailnetPage})
			}
		}
		return append(hosts, pageHost{host: "127.0.0.1", kind: loopbackPage})
	}
	switch {
	case listen.IsLoopback():
		return []pageHost{{host: listen.String(), kind: loopbackPage}}
	case tailnet.Contains(listen):
		return []pageHost{{host: names.tailnet(listen), kind: tailnetPage}}
	}
	return []pageHost{{host: names.local([]net.IP{listen}), kind: lanPage}}
}

// containers is the private range Docker and similar give their bridges,
// which another device on the network cannot reach.
var containers = net.IPNet{IP: net.IPv4(172, 16, 0, 0), Mask: net.CIDRMask(12, 32)}

// lanIPs are the private addresses among interfaces, a container bridge's
// last.
func lanIPs(interfaces []net.IP) []net.IP {
	var first, last []net.IP
	for _, ip := range interfaces {
		switch {
		case !ip.IsPrivate() || tailnet.Contains(ip):
		case containers.Contains(ip):
			last = append(last, ip)
		default:
			first = append(first, ip)
		}
	}
	return append(first, last...)
}

// interfaceIPs are this computer's IPv4 addresses.
func interfaceIPs() []net.IP {
	addresses, err := net.InterfaceAddrs()
	if err != nil {
		return nil
	}
	var found []net.IP
	for _, address := range addresses {
		if network, ok := address.(*net.IPNet); ok && network.IP.To4() != nil {
			found = append(found, network.IP.To4())
		}
	}
	return found
}

// localNamer names this computer by its .local name, which Bonjour or Avahi
// answers for, when that resolves to one of addresses; else by the first.
func localNamer(ctx context.Context) func([]net.IP) string {
	return func(addresses []net.IP) string {
		fallback := addresses[0].String()
		hostname, err := os.Hostname()
		if err != nil {
			return fallback
		}
		name := strings.ToLower(hostname)
		if !strings.HasSuffix(name, ".local") {
			short, _, _ := strings.Cut(name, ".")
			name = short + ".local"
		}
		lookup, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		resolved, err := net.DefaultResolver.LookupHost(lookup, name)
		if err != nil {
			return fallback
		}
		for _, found := range resolved {
			if slices.ContainsFunc(addresses, func(ip net.IP) bool { return ip.Equal(net.ParseIP(found)) }) {
				return name
			}
		}
		return fallback
	}
}

// tailnetNamer names a tailnet address by its MagicDNS name, which
// Tailscale's resolver answers for, else by the address itself.
func tailnetNamer(ctx context.Context) func(net.IP) string {
	return func(ip net.IP) string {
		names, err := net.DefaultResolver.LookupAddr(ctx, ip.String())
		for _, name := range names {
			if err == nil && strings.HasSuffix(name, ".ts.net.") {
				return strings.TrimSuffix(name, ".")
			}
		}
		return ip.String()
	}
}
