package web_test

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mxschmitt/playwright-go"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/e2e/browser"
	"github.com/napisani/muxsy/e2e/sandbox"
	"github.com/napisani/muxsy/native/start"
)

// The native apps open this page with who they are in its address, and act on
// the messages it sends back. native/start reads the same ones.
func TestThePageTellsTheAppThatOpenedItWhatOnlyAnAppCanDo(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	spawnWaiting(t, s, "asker", "pick a file [question]", api.AgentAwaitingInput)
	page := browser.Open(t, s, browser.Desktop, "#/settings")
	page.ExpectGone("Switch host")

	script := `window.told = []; window.muxsyNative = { postMessage: (message) => window.told.push(message) };`
	if err := page.Playwright().AddInitScript(playwright.Script{Content: &script}); err != nil {
		t.Fatal(err)
	}
	told := func(want string) {
		t.Helper()
		s.Eventually(10*time.Second, func() (bool, string) {
			raw, _ := json.Marshal(page.Eval("() => window.told", nil))
			var messages []string
			_ = json.Unmarshal(raw, &messages)
			return slices.Contains(messages, want), "the app was told " + strings.Join(messages, ", ")
		})
	}
	page.Goto("#native=macos&bridge=secret")
	page.Reload()
	told(`muxsy:{"type":"badge","count":1,"token":"secret"}`)
	if address := page.Playwright().URL(); strings.Contains(address, "secret") {
		t.Fatalf("the token stayed in the address: %s", address)
	}

	page.Goto("#/settings")
	page.Click(playwright.AriaRoleButton, "Switch host")
	told(`muxsy:{"type":"home","token":"secret"}`)
	if result := s.Muxsy("host", "revoke", "browser"); result.Code != 0 {
		t.Fatal(result.Stderr)
	}
	page.Click(playwright.AriaRoleButton, "Choose a host")
	told(`muxsy:{"type":"home","reason":"revoked","token":"secret"}`)
}

// thisComputer is the sandbox's daemon, as the app finds it on its own computer.
type thisComputer struct {
	s     *sandbox.Sandbox
	link  *url.URL
	codes atomic.Int32
}

func (c *thisComputer) Page(context.Context) (start.Host, error) {
	page := *c.link
	page.Fragment = ""
	return start.Host{URL: page.String(), Name: "this-computer"}, nil
}

func (c *thisComputer) Code(ctx context.Context) (string, error) {
	c.codes.Add(1)
	var code api.PairCode
	err := c.s.Client().Call(ctx, api.MethodPairCreate, api.PairCreateParams{Label: "app", Kind: api.PairBrowser}, &code)
	return code.Code, err
}

// The start page is a script on the app's own origin, served by the Go code the
// apps run, and what it passes on is read by the daemon's page.
func TestTheStartPageOpensAndPairsWithThisComputer(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	page := browser.Open(t, s, browser.Desktop, "#/sessions")
	page.Expect("alpha")
	if result := s.Muxsy("host", "revoke", "browser"); result.Code != 0 {
		t.Fatal(result.Stderr)
	}
	link, err := url.Parse(page.Playwright().URL())
	if err != nil {
		t.Fatal(err)
	}
	local := &thisComputer{s: s, link: link}
	handler, err := start.Handler("macos", "secret", local)
	if err != nil {
		t.Fatal(err)
	}
	app := httptest.NewServer(handler)
	t.Cleanup(app.Close)
	open := func(reason string) {
		t.Helper()
		if _, err := page.Playwright().Goto(app.URL + "/" + reason); err != nil {
			t.Fatal(err)
		}
	}
	shown := func(codes int32) {
		t.Helper()
		page.Expect("alpha")
		if got := page.Eval("() => document.documentElement.dataset.native", nil); got != "macos" {
			t.Fatalf("the page takes its app for %v", got)
		}
		if got := local.codes.Load(); got != codes {
			t.Fatalf("%d pairing codes were minted, want %d", got, codes)
		}
	}

	open("")
	page.Expect("Nothing needs you")
	page.Goto("#/sessions")
	shown(1)
	open("?again")
	page.Expect("Nothing needs you")
	page.Goto("#/sessions")
	shown(1)

	// An app closed before it had paired pairs again without being asked to.
	open("?unpaired#unpaired")
	page.Expect("Nothing needs you")
	page.Goto("#/sessions")
	shown(2)

	open("?revoked#revoked")
	page.Expect("this-computer does not accept this app. Pair it again.")
	page.Click(playwright.AriaRoleButton, "Open this computer")
	page.Expect("Nothing needs you")
	page.Goto("#/sessions")
	shown(3)

	open("?choose#choose")
	page.Fill("Link or address", "ftp://this-computer")
	page.Click(playwright.AriaRoleButton, "Open")
	page.Expect("That is not a host.")
}

// A person adds a host by the link muxsy web prints or by its address, and one
// already paired needs only the address.
func TestTheStartPageAddsAHostByLinkOrAddress(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	page := browser.Open(t, s, browser.Phone, "#/sessions")
	page.Expect("alpha")
	link, err := url.Parse(page.Playwright().URL())
	if err != nil {
		t.Fatal(err)
	}
	if result := s.Muxsy("host", "revoke", "browser"); result.Code != 0 {
		t.Fatal(result.Stderr)
	}
	daemon := &thisComputer{s: s, link: link}
	handler, err := start.Handler("android", "secret", nil)
	if err != nil {
		t.Fatal(err)
	}
	app := httptest.NewServer(handler)
	t.Cleanup(app.Close)
	choose := func() {
		t.Helper()
		if _, err := page.Playwright().Goto(app.URL + "/?" + rand.Text() + "#choose"); err != nil {
			t.Fatal(err)
		}
		page.Expect("Link or address")
	}
	mint := func() string {
		t.Helper()
		code, err := daemon.Code(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		return code
	}

	choose()
	page.Fill("Link or address", link.Host)
	page.Click(playwright.AriaRoleButton, "Open")
	page.Expect("This app is not paired with")
	page.Fill("Pairing code", mint())
	page.Click(playwright.AriaRoleButton, "Open")
	page.Expect("Nothing needs you")

	choose()
	page.Fill("Link or address", link.Host)
	page.Click(playwright.AriaRoleButton, "Open")
	page.Expect("Nothing needs you")

	if result := s.Muxsy("host", "revoke", "app"); result.Code != 0 {
		t.Fatal(result.Stderr)
	}
	// What Android's activity answers a scan with.
	scanner := `window.muxsyNative = { postMessage: (message) => {
		if (message === "muxsy:scan") window.muxsyNative.onmessage({ data: "http://` + link.Host + `/#pair=` + mint() + `" });
	} };`
	if err := page.Playwright().AddInitScript(playwright.Script{Content: &scanner}); err != nil {
		t.Fatal(err)
	}
	choose()
	page.Click(playwright.AriaRoleButton, "Scan its code")
	page.Expect("Nothing needs you")
}
