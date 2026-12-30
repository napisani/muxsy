package start

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
)

// What keeps this computer's page from opening, in words the start page shows.
var (
	ErrNotRunning = errors.New("muxsy is not running on this computer. Run muxsy to start it")
	ErrNoPage     = errors.New("this computer's daemon serves no page at its root. In init.lua, set default_web_ui = true in web, then restart the daemon")
	ErrWebOff     = errors.New("web access is off on this computer. In init.lua, set web = true in capabilities, then restart the daemon")
)

// pairingLabel names the app's pairing in muxsy host pairings.
const pairingLabel = "app"

// Daemon is the one on this computer, reached through its private socket.
type Daemon struct{ paths apiclient.Paths }

// FindDaemon is this user's daemon, which need not be running yet.
func FindDaemon() (*Daemon, error) {
	paths, err := apiclient.DefaultPaths()
	if err != nil {
		return nil, err
	}
	return &Daemon{paths: paths}, nil
}

// Page is where this computer opens the daemon's page.
func (d *Daemon) Page(ctx context.Context) (Host, error) {
	hello, err := apiclient.FetchHello(ctx, d.paths.Socket())
	if errors.Is(err, apiclient.ErrNoDaemon) {
		return Host{}, ErrNotRunning
	}
	if err != nil {
		return Host{}, err
	}
	if hello.Capabilities != nil && !hello.Capabilities.Web {
		return Host{}, ErrWebOff
	}
	path := pagePath(hello.WebApps)
	if path == "" {
		return Host{}, ErrNoPage
	}
	host, port, err := net.SplitHostPort(hello.Listen)
	if err != nil {
		return Host{}, fmt.Errorf("read the daemon's address %q: %w", hello.Listen, err)
	}
	if ip := net.ParseIP(host); ip == nil || ip.IsUnspecified() {
		host = "127.0.0.1"
	}
	page := url.URL{Scheme: "http", Host: net.JoinHostPort(host, port), Path: path}
	return Host{URL: page.String(), Name: hello.Host}, nil
}

// Code mints a code that pairs the app as a browser.
func (d *Daemon) Code(ctx context.Context) (string, error) {
	client, err := apiclient.Dial(ctx, d.paths.Socket())
	if err != nil {
		return "", err
	}
	defer client.Close()
	var code api.PairCode
	err = client.Call(ctx, api.MethodPairCreate, api.PairCreateParams{Label: pairingLabel, Kind: api.PairBrowser}, &code)
	return code.Code, err
}

// pagePath is the bundled page's, or the only one there is.
func pagePath(apps []api.WebApp) string {
	for _, app := range apps {
		if app.Path == "/" || len(apps) == 1 {
			return app.Path
		}
	}
	return ""
}
