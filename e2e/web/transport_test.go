package web_test

import (
	"bytes"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/mxschmitt/playwright-go"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/e2e/browser"
)

func TestBrowserReadsAcrossNoiseRecords(t *testing.T) {
	t.Parallel()
	s, root := repoWorld(t, "")
	// Two 65,518-byte boundaries guarantee a split inside a four-byte rune,
	// regardless of the JSON prefix length.
	want := "start" + strings.Repeat("🚀", 34000) + "end"
	if err := os.WriteFile(filepath.Join(root, "records.txt"), []byte(want), 0600); err != nil {
		t.Fatal(err)
	}
	s.Tmux("new-session", "-d", "-s", "records", "-c", root)
	page := browser.Open(t, s, browser.Desktop, sessionRoute(t, s, "records"))
	page.Click(playwright.AriaRoleLink, "Files")
	page.Click(playwright.AriaRoleButton, "records.txt, Implementation")
	got, err := page.Role(playwright.AriaRoleRegion, "File contents").Locator("code").TextContent()
	if err != nil || got != want {
		t.Fatalf("multi-record file: got %d bytes, want %d: %v", len(got), len(want), err)
	}
}

// Playwright sees WebSocket payloads before the page's Noise decoder runs.
func TestBrowserKeepsCredentialsRPCAndTerminalOffTheWire(t *testing.T) {
	t.Parallel()
	s := world(t, "")
	page := browser.Open(t, s, browser.Desktop, sessionRoute(t, s, "alpha"))
	page.Expect("Live · select Type to use the pane")
	if result := s.Muxsy("host", "revoke", "browser"); result.Code != 0 {
		t.Fatal(result.Stderr)
	}
	page.Expect("pairing was revoked")
	var code api.PairCode
	if err := s.Client().Call(t.Context(), api.MethodPairCreate, api.PairCreateParams{Label: "browser", Kind: api.PairBrowser}, &code); err != nil {
		t.Fatal(err)
	}
	const marker = "muxsy-wire-private-text"
	var exposed atomic.Bool
	var sent, received atomic.Int32
	inspect := func(data []byte) {
		for _, secret := range []string{code.Code, `"token":`, `"ticket":`, "events.subscribe", "session.list", marker} {
			if bytes.Contains(data, []byte(secret)) {
				exposed.Store(true)
			}
		}
	}
	page.Playwright().OnRequest(func(r playwright.Request) {
		u, err := url.Parse(r.URL())
		if err != nil || r.Method() != "GET" || u.Path == api.PairPath || u.Path == api.TicketPath {
			exposed.Store(true)
		}
	})
	page.Playwright().OnWebSocket(func(ws playwright.WebSocket) {
		u, err := url.Parse(ws.URL())
		if err != nil || u.Path != api.NoisePath || u.RawQuery != "protocol="+api.Current.String() {
			exposed.Store(true)
		}
		ws.OnFrameSent(func(data []byte) { sent.Add(1); inspect(data) })
		ws.OnFrameReceived(func(data []byte) { received.Add(1); inspect(data) })
	})
	page.Fill("Pairing code", code.Code)
	page.Click(playwright.AriaRoleButton, "Pair this browser")
	page.Expect("Live · select Type to use the pane")
	terminal := page.Role(playwright.AriaRoleRegion, "alpha's terminal")
	if err := terminal.Click(); err != nil {
		t.Fatal(err)
	}
	page.Expect("Typing into the pane")
	if err := page.Playwright().Keyboard().InsertText("echo " + marker); err != nil {
		t.Fatal(err)
	}
	page.Press("Enter")
	page.ExpectIn(terminal, marker, "terminal echo")
	if sent.Load() < 10 || received.Load() < 10 || exposed.Load() {
		t.Fatalf("unexpected network traffic: sent=%d received=%d exposed=%t", sent.Load(), received.Load(), exposed.Load())
	}
}
