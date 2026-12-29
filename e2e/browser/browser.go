// Package browser drives a real browser for end-to-end tests of the web page:
// Playwright's Chromium opening a sandbox daemon's page, paired as a person
// pairs one, through a link `muxsy web` prints.
package browser

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mxschmitt/playwright-go"

	"github.com/napisani/muxsy/api/apiclient"
	"github.com/napisani/muxsy/e2e/sandbox"
)

// Listen is the init.lua line that gives a sandbox's daemon the network
// listener its page is served on; a test's config starts with it.
const Listen = "capabilities = { web = true }\nweb = { default_web_ui = true }\nlisten = \"127.0.0.1:0\"\n"

// wait bounds every wait for the page; it answers in milliseconds, but a
// daemon may be starting or an agent working.
const wait = 15 * time.Second

// Size is a browser window's, in CSS pixels.
type Size struct {
	Width, Height int
	// Phone emulates a phone: touch, and a mobile browser's viewport.
	Phone bool
	// Scale is the device pixel ratio; zero is 1.
	Scale float64
}

var (
	Desktop = Size{Width: 1280, Height: 800}
	Phone   = Size{Width: 390, Height: 844, Phone: true}
)

// chromium is the browser every test opens a context of.
var chromium playwright.Browser

// Main installs Playwright's Chromium on first use, runs the tests with it
// as sandbox.Run runs them, and closes it. Call it from TestMain.
func Main(m *testing.M) {
	code, err := run(m)
	if err != nil {
		fmt.Fprintln(os.Stderr, "e2e:", err)
		code = 1
	}
	// TestMain's contract: the process exits with the tests' status.
	os.Exit(code)
}

func run(m *testing.M) (int, error) {
	build, target := "dist", "web"
	if os.Getenv("MUXSY_E2E_UNBUNDLED") == "1" {
		build, target = "unbundled", "test-web-plugins"
	}
	if _, err := os.Stat(filepath.Join(sandbox.ModuleRoot(), "internal", "webui", build, "index.html")); err != nil {
		return 0, fmt.Errorf("run make %s in pub/muxsy: %w", target, err)
	}
	options := &playwright.RunOptions{Browsers: []string{"chromium"}, OnlyInstallShell: true, Verbose: false}
	if err := playwright.Install(options); err != nil {
		return 0, fmt.Errorf("install Playwright's Chromium: %w", err)
	}
	pw, err := playwright.Run(options)
	if err != nil {
		return 0, err
	}
	defer func() { _ = pw.Stop() }()
	chromium, err = pw.Chromium.Launch(playwright.BrowserTypeLaunchOptions{Headless: playwright.Bool(true)})
	if err != nil {
		return 0, fmt.Errorf("launch Chromium: %w", err)
	}
	defer func() { _ = chromium.Close() }()
	return sandbox.Run(m)
}

// Page is one browser tab on a sandbox daemon's page.
type Page struct {
	t      testing.TB
	page   playwright.Page
	expect playwright.PlaywrightAssertions
	origin string
}

// Open pairs a new browser, with nothing kept from another test, with s's
// daemon through a link `muxsy web` prints, and opens route on its page, such
// as "#/sessions". The daemon must listen on the network: write Listen into
// its config before it starts. A failed test leaves a screenshot and a trace
// under e2e/artifacts.
func Open(t testing.TB, s *sandbox.Sandbox, size Size, route string) *Page {
	t.Helper()
	p := open(t, size, pairingLink(t, s))
	p.ExpectRoute("#/inbox")
	p.Goto(route)
	return p
}

// OpenApp opens a named web build through the link muxsy prints for it.
func OpenApp(t testing.TB, s *sandbox.Sandbox, size Size, name string) *Page {
	t.Helper()
	return open(t, size, pairingLink(t, s, name))
}

func open(t testing.TB, size Size, link string) *Page {
	t.Helper()
	context, err := chromium.NewContext(playwright.BrowserNewContextOptions{
		Viewport:          &playwright.Size{Width: size.Width, Height: size.Height},
		IsMobile:          playwright.Bool(size.Phone),
		HasTouch:          playwright.Bool(size.Phone),
		DeviceScaleFactor: scale(size),
	})
	if err != nil {
		t.Fatal(err)
	}
	if tracing {
		if err := context.Tracing().Start(playwright.TracingStartOptions{Screenshots: playwright.Bool(true), Snapshots: playwright.Bool(true)}); err != nil {
			t.Fatal(err)
		}
	}
	page, err := context.NewPage()
	if err != nil {
		t.Fatal(err)
	}
	p := &Page{t: t, page: page, expect: playwright.NewPlaywrightAssertions(float64(wait.Milliseconds())), origin: strings.SplitN(link, "#", 2)[0]}
	t.Cleanup(func() { p.close(context) })
	if _, err := page.Goto(link); err != nil {
		t.Fatal(err)
	}
	return p
}

// pairingLink is the loopback link `muxsy web` prints, with its code.
func pairingLink(t testing.TB, s *sandbox.Sandbox, args ...string) string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), wait)
	defer cancel()
	s.Client()
	hello, err := apiclient.FetchHello(ctx, s.Paths().Socket())
	if err != nil || hello.Port == 0 {
		t.Fatalf("the daemon has no network listener for its page (write browser.Listen into init.lua): hello=%+v err=%v", hello, err)
	}
	printed := s.Muxsy(append([]string{"web", "--json"}, args...)...)
	var links struct {
		Links []struct {
			URL string `json:"url"`
		} `json:"links"`
	}
	if printed.Code != 0 || json.Unmarshal([]byte(printed.Stdout), &links) != nil {
		t.Fatalf("muxsy web: %s%s", printed.Stdout, printed.Stderr)
	}
	for _, link := range links.Links {
		if strings.Contains(link.URL, "127.0.0.1") {
			return link.URL
		}
	}
	t.Fatalf("muxsy web printed no loopback link: %s", printed.Stdout)
	return ""
}

func (p *Page) close(context playwright.BrowserContext) {
	if p.t.Failed() {
		dir := artifacts(p.t)
		if err := os.MkdirAll(dir, 0o755); err == nil {
			_, _ = p.page.Screenshot(playwright.PageScreenshotOptions{Path: playwright.String(filepath.Join(dir, "page.png")), FullPage: playwright.Bool(true)})
			p.t.Logf("the page's screenshot is in %s; run it again with %s=1 for a trace", dir, traceVariable)
			if tracing {
				_ = context.Tracing().Stop(filepath.Join(dir, "trace.zip"))
				p.t.Logf("npx playwright show-trace %s", filepath.Join(dir, "trace.zip"))
			}
		}
	}
	_ = context.Close()
}

// traceVariable records every page's trace, kept when its test fails. It
// slows each page down, so a run asks for it.
const traceVariable = "MUXSY_E2E_TRACE"

var tracing = os.Getenv(traceVariable) != ""

// artifacts is where a failed test leaves its screenshot and trace:
// $MUXSY_E2E_ARTIFACTS, else e2e/artifacts, by test name.
func artifacts(t testing.TB) string {
	dir := os.Getenv("MUXSY_E2E_ARTIFACTS")
	if dir == "" {
		dir = filepath.Join(sandbox.ModuleRoot(), "e2e", "artifacts")
	}
	return filepath.Join(dir, strings.ReplaceAll(t.Name(), "/", "_"))
}

// Goto opens route, such as "#/sessions/local%2Fs1", on the page.
func (p *Page) Goto(route string) {
	p.t.Helper()
	if _, err := p.page.Evaluate("route => { location.hash = route }", route); err != nil {
		p.t.Fatal(err)
	}
	p.ExpectRoute(route)
}

// Reload loads the page again, as a person's reload does.
func (p *Page) Reload() {
	p.t.Helper()
	if _, err := p.page.Reload(); err != nil {
		p.t.Fatal(err)
	}
}

// Route is the page's address after its origin: the view and what is open.
func (p *Page) Route() string {
	return strings.TrimPrefix(p.page.URL(), p.origin)
}

// ExpectRoute waits until the page's route starts with prefix, such as
// "#/sessions/" for any open session.
func (p *Page) ExpectRoute(prefix string) {
	p.t.Helper()
	deadline := time.Now().Add(wait)
	for !strings.HasPrefix(strings.TrimPrefix(p.Route(), "/"), strings.TrimPrefix(prefix, "/")) {
		if time.Now().After(deadline) {
			p.t.Fatalf("the page is at %q, not %q", p.Route(), prefix)
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// Text is the first element whose text holds text.
func (p *Page) Text(text string) playwright.Locator { return p.page.GetByText(text).First() }

// Role is the element of role, such as "button", whose accessible name is
// name exactly.
func (p *Page) Role(role *playwright.AriaRole, name string) playwright.Locator {
	return p.page.GetByRole(*role, playwright.PageGetByRoleOptions{Name: name, Exact: playwright.Bool(true)}).First()
}

// Link is the first link whose text holds text, such as a session's row.
func (p *Page) Link(text string) playwright.Locator {
	return p.page.GetByRole(*playwright.AriaRoleLink).Filter(playwright.LocatorFilterOptions{HasText: text}).First()
}

// Playwright is the page itself, for a locator the helpers do not make.
func (p *Page) Playwright() playwright.Page { return p.page }

// Locator is the first element css selects.
func (p *Page) Locator(css string) playwright.Locator { return p.page.Locator(css).First() }

// Expect waits until an element holding text shows.
func (p *Page) Expect(text string) {
	p.t.Helper()
	p.ExpectVisible(p.Text(text), fmt.Sprintf("%q", text))
}

// ExpectGone waits until nothing holding text shows.
func (p *Page) ExpectGone(text string) {
	p.t.Helper()
	if err := p.expect.Locator(p.page.GetByText(text)).ToHaveCount(0); err != nil {
		p.t.Fatalf("waiting for %q to go: %v\n%s", text, err, p.Body())
	}
}

// ExpectVisible waits until locator shows; what names it in a failure.
func (p *Page) ExpectVisible(locator playwright.Locator, what string) {
	p.t.Helper()
	if err := p.expect.Locator(locator).ToBeVisible(); err != nil {
		p.t.Fatalf("waiting for %s: %v\n%s", what, err, p.Body())
	}
}

// ExpectIn waits until locator's text holds text.
func (p *Page) ExpectIn(locator playwright.Locator, text, what string) {
	p.t.Helper()
	if err := p.expect.Locator(locator).ToContainText(text); err != nil {
		p.t.Fatalf("waiting for %q in %s: %v\n%s", text, what, err, p.Body())
	}
}

// Click clicks the element of role named name.
func (p *Page) Click(role *playwright.AriaRole, name string) {
	p.t.Helper()
	if err := p.Role(role, name).Click(); err != nil {
		p.t.Fatalf("click %s %q: %v\n%s", *role, name, err, p.Body())
	}
}

// Fill types value into the field labelled label, in place of its text.
func (p *Page) Fill(label, value string) {
	p.t.Helper()
	if err := p.page.GetByLabel(label, playwright.PageGetByLabelOptions{Exact: playwright.Bool(true)}).First().Fill(value); err != nil {
		p.t.Fatalf("fill %q: %v\n%s", label, err, p.Body())
	}
}

// Choose picks the option labelled option in the select named label: by its
// role, since a label that wraps a select holds its options' text too.
func (p *Page) Choose(label, option string) {
	p.t.Helper()
	field := p.Role(playwright.AriaRoleCombobox, label)
	if _, err := field.SelectOption(playwright.SelectOptionValues{Labels: &[]string{option}}); err != nil {
		p.t.Fatalf("choose %q in %q: %v\n%s", option, label, err, p.Body())
	}
}

// Press presses keys, such as "Enter" or "ArrowDown", in turn, wherever focus is.
func (p *Page) Press(keys ...string) {
	p.t.Helper()
	for _, key := range keys {
		if err := p.page.Keyboard().Press(key); err != nil {
			p.t.Fatalf("press %s: %v", key, err)
		}
	}
}

// Type types text as keystrokes, wherever focus is.
func (p *Page) Type(text string) {
	p.t.Helper()
	if err := p.page.Keyboard().Type(text); err != nil {
		p.t.Fatalf("type %q: %v", text, err)
	}
}

// Body is the page's visible text, for a failure message.
func (p *Page) Body() string {
	text, err := p.page.Locator("body").InnerText()
	if err != nil {
		return "(no page text: " + err.Error() + ")"
	}
	return "page text:\n" + text
}

// Eval runs a JavaScript function on the page and returns its result.
//
// CONTRACT: playwright-go's Evaluate takes and returns any.
func (p *Page) Eval(function string, argument any) any {
	p.t.Helper()
	result, err := p.page.Evaluate(function, argument)
	if err != nil {
		p.t.Fatalf("evaluate: %v", err)
	}
	return result
}

func scale(size Size) *float64 {
	if size.Scale == 0 {
		return nil
	}
	return &size.Scale
}
