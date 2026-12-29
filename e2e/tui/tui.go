// Package tui drives a real terminal for end-to-end tests: tui-test's
// terminal engine running a tmux client of a sandbox's server, as a person's
// terminal would.
package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tuitest "github.com/microsoft/tui-test/bindings/go"
	"github.com/microsoft/tui-test/bindings/go/tuitesttest"

	"github.com/napisani/muxsy/e2e/sandbox"
)

// The terminal's size, a laptop's: tmux opens the picker's popup at half of
// it, as dotfiles binds it.
const (
	Cols = 200
	Rows = 50
)

// wait bounds every wait for the screen; the picker answers in milliseconds,
// but a daemon may be starting, on a machine with other work.
const wait = 20 * time.Second

const escapeGap = 200 * time.Millisecond

// Terminal is one terminal window with a tmux client in it.
type Terminal struct {
	t      testing.TB
	client *tuitest.Client
}

// Attach opens a terminal whose tmux client shows session on s's server, and
// returns once tmux reports the client attached.
func Attach(t testing.TB, s *sandbox.Sandbox, session string) *Terminal {
	t.Helper()
	return AttachSize(t, s, session, Cols, Rows)
}

// AttachSize is Attach with a terminal of cols by rows.
func AttachSize(t testing.TB, s *sandbox.Sandbox, session string, cols, rows uint16) *Terminal {
	t.Helper()
	env := make(map[string]string)
	for _, variable := range s.Env() {
		name, value, _ := strings.Cut(variable, "=")
		env[name] = value
	}
	client := tuitesttest.New(t, tuitesttest.Options{
		Program: filepath.Join(s.Bin, "tmux"),
		Args:    []string{"attach-session", "-t", "=" + session},
		Spawn:   tuitest.SpawnOptions{Cols: tuitest.Ptr(cols), Rows: tuitest.Ptr(rows), Env: env, Cwd: s.Home},
		Client:  tuitest.ClientOptions{Trace: &tuitest.TraceOptions{Mode: tuitest.TraceOnFailure, Directory: artifacts(t)}},
	})
	term := &Terminal{t: t, client: client}
	s.Eventually(wait, func() (bool, string) {
		shown := s.Tmux("list-clients", "-F", "#{client_session}")
		return shown == session, "the client shows " + shown + "\n" + term.Screen()
	})
	return term
}

// artifacts is where a failed test leaves its trace and recording:
// $MUXSY_E2E_ARTIFACTS, else e2e/artifacts, by test name.
func artifacts(t testing.TB) string {
	dir := os.Getenv("MUXSY_E2E_ARTIFACTS")
	if dir == "" {
		dir = filepath.Join(sandbox.ModuleRoot(), "e2e", "artifacts")
	}
	return filepath.Join(dir, strings.ReplaceAll(t.Name(), "/", "_"))
}

// Screen is the visible text.
func (term *Terminal) Screen() string {
	text, err := term.client.Text(tuitest.TextOptions{})
	if err != nil {
		return "(no screen: " + err.Error() + ")"
	}
	return tuitesttest.TerminalSnapshot(text)
}

// Screenshot writes the screen to path as a PNG, zoom times its natural size.
func (term *Terminal) Screenshot(path string, zoom float64) {
	term.t.Helper()
	if _, err := term.client.Screenshot(path, tuitest.ScreenshotOptions{Zoom: &zoom}); err != nil {
		term.t.Fatalf("screenshot %s: %v\n%s", path, err, term.Screen())
	}
}

// Expect waits until text is on the screen.
func (term *Terminal) Expect(text string) {
	term.t.Helper()
	if err := term.client.GetByText(text, tuitest.TextSelectorOptions{}).Any().Expect(tuitest.LocatorExpectOptions{Timeout: tuitest.Ptr(wait)}); err != nil {
		term.t.Fatalf("waiting for %q: %v\n%s", text, err, term.Screen())
	}
}

// ExpectForeground accepts either truecolor or its terminal palette index.
func (term *Terminal) ExpectForeground(text, rgb, indexed string) {
	term.t.Helper()
	match := term.client.GetByText(text, tuitest.TextSelectorOptions{})
	locator, err := match.GetByStyle(tuitest.TextStyle{Foreground: &rgb}, tuitest.StyleSelectorOptions{}).
		Or(match.GetByStyle(tuitest.TextStyle{Foreground: &indexed}, tuitest.StyleSelectorOptions{}))
	if err != nil {
		term.t.Fatal(err)
	}
	if err := locator.Any().Expect(tuitest.LocatorExpectOptions{Timeout: tuitest.Ptr(wait)}); err != nil {
		term.t.Fatalf("waiting for %q in %s or palette index %s: %v\n%s", text, rgb, indexed, err, term.Screen())
	}
}

// ExpectGone waits until text is off the screen.
func (term *Terminal) ExpectGone(text string) {
	term.t.Helper()
	if err := term.client.GetByText(text, tuitest.TextSelectorOptions{}).Any().Expect(tuitest.LocatorExpectOptions{Not: true, Timeout: tuitest.Ptr(wait)}); err != nil {
		term.t.Fatalf("waiting for %q to go: %v\n%s", text, err, term.Screen())
	}
}

// Press presses keys, such as "Enter" or "Ctrl+x", in turn.
func (term *Terminal) Press(keys ...string) {
	term.t.Helper()
	for _, key := range keys {
		if err := term.client.Press(key); err != nil {
			term.t.Fatalf("press %s: %v", key, err)
		}
		// Only time tells Escape and a key from Alt and that key, so a key
		// after Escape waits as long as a person would.
		if key == "Escape" {
			time.Sleep(escapeGap)
		}
	}
}

// Type types text as keystrokes.
func (term *Terminal) Type(text string) {
	term.t.Helper()
	if err := term.client.Type(text); err != nil {
		term.t.Fatalf("type %q: %v", text, err)
	}
}
