// A standalone session picker using only Muxsy's public Go client.
package main

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
)

const ui = "example-tui"

// Remote switches get 30 seconds at the daemon to attach over SSH.
const switchTimeout = 35 * time.Second

type app struct {
	feed           *sessionFeed
	caller         api.Caller
	rows           []api.Session
	selected       int
	title          string
	status         string
	preview        string
	previewRequest uint64
	client         *apiclient.Client
	switching      bool
	switchStatus   string
}

type retry struct{}

type previewed struct {
	request uint64
	text    string
	err     error
}

type switched struct{ err error }

func main() {
	if err := run(); err != nil {
		_, _ = fmt.Fprintln(os.Stderr, err)
		// PANICS: Report failure to the shell rather than exiting successfully.
		os.Exit(1)
	}
}

func run() error {
	paths, err := apiclient.DefaultPaths()
	if err != nil {
		return err
	}
	if err := paths.Prepare(); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	feed := &sessionFeed{ctx: ctx, socket: paths.Socket()}
	model := app{feed: feed, caller: api.CallerFrom(os.Getenv), title: "Sessions", status: "Connecting to Muxsy…"}
	_, err = tea.NewProgram(model, tea.WithContext(ctx)).Run()
	return err
}

func (m app) Init() tea.Cmd { return m.feed.next }

func (m app) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := message.(type) {
	case sessions:
		m.updateSessions(msg)
		return m, m.feed.next
	case disconnected:
		m.client = nil
		m.clearPreview()
		m.status = "Disconnected; retrying. " + plain(msg.err.Error(), false)
		return m, tea.Tick(time.Second, func(time.Time) tea.Msg { return retry{} })
	case retry:
		return m, m.feed.next
	case previewed:
		if msg.request == m.previewRequest {
			if msg.err != nil {
				m.status = plain(msg.err.Error(), false)
			} else {
				m.preview = plain(msg.text, true)
			}
		}
	case switched:
		if msg.err == nil {
			return m, tea.Quit
		}
		m.switching = false
		var daemonError *api.Error
		if errors.As(msg.err, &daemonError) {
			m.switchStatus = plain(daemonError.Error(), false)
		} else {
			m.switchStatus = "Switch outcome unknown. Check the terminal before trying again. " + plain(msg.err.Error(), false)
		}
	case tea.KeyPressMsg:
		return m.key(msg.String())
	}
	return m, nil
}

func (m *app) updateSessions(msg sessions) {
	var selected api.SessionRef
	if len(m.rows) > 0 {
		selected = m.rows[m.selected].Ref()
	}
	m.rows = msg.list.Visible()
	slices.SortFunc(m.rows, func(a, b api.Session) int { return cmp.Compare(address(a), address(b)) })
	m.selected = max(0, slices.IndexFunc(m.rows, func(row api.Session) bool { return row.Ref() == selected }))
	if m.client != msg.client || len(m.rows) == 0 || m.rows[m.selected].Ref() != selected {
		m.clearPreview()
	}
	if m.client != msg.client {
		m.title, m.status = plain(msg.title, false), "Connected"
	}
	m.client = msg.client
}

func (m app) key(key string) (app, tea.Cmd) {
	if key == "q" || key == "ctrl+c" {
		return m, tea.Quit
	}
	if len(m.rows) == 0 {
		return m, nil
	}
	selection := m.selected
	switch key {
	case "up", "k":
		m.selected = max(0, selection-1)
	case "down", "j":
		m.selected = min(len(m.rows)-1, selection+1)
	case "p":
		if m.client != nil {
			m.previewRequest++
			return m, m.previewSession(m.rows[selection])
		}
	case "enter":
		if m.client != nil && !m.switching {
			if m.caller == (api.Caller{}) {
				m.status = "Run inside a multiplexer pane to switch sessions."
				return m, nil
			}
			session := m.rows[selection]
			m.switching = true
			m.switchStatus = "Switching to " + plain(address(session), false) + "…"
			return m, m.switchSession(session)
		}
	}
	if selection != m.selected {
		m.clearPreview()
	}
	return m, nil
}

func (m *app) clearPreview() {
	m.previewRequest++
	m.preview = ""
}

func (m app) previewSession(session api.Session) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.feed.ctx, 5*time.Second)
		defer cancel()
		result, err := m.client.PreviewSession(ctx, api.SessionPreviewParams{Host: session.Host, Session: session.ID})
		return previewed{request: m.previewRequest, text: result.Screen, err: err}
	}
}

func (m app) switchSession(session api.Session) tea.Cmd {
	return func() tea.Msg {
		ctx, cancel := context.WithTimeout(m.feed.ctx, switchTimeout)
		defer cancel()
		return switched{err: m.client.SwitchSession(ctx, api.SessionSwitchParams{
			Host: session.Host, Session: session.ID, ShortID: session.ShortID, Name: session.Name, Caller: m.caller,
		})}
	}
}

func (m app) View() tea.View {
	var out strings.Builder
	fmt.Fprintf(&out, "%s\n%s\n", m.title, m.status)
	if m.switchStatus != "" {
		fmt.Fprintln(&out, m.switchStatus)
	}
	fmt.Fprintln(&out)
	if len(m.rows) == 0 {
		fmt.Fprintln(&out, "No sessions to show.")
	}
	start := max(0, m.selected-6)
	for index := start; index < min(len(m.rows), start+8); index++ {
		marker := "  "
		if index == m.selected {
			marker = "> "
		}
		row := m.rows[index]
		label := plain(address(row), false)
		if row.Freshness != api.Live {
			label += " (offline)"
		}
		fmt.Fprintln(&out, marker+label)
	}
	if m.preview != "" {
		fmt.Fprintln(&out, "\nPreview")
		lines := strings.Split(m.preview, "\n")
		for _, line := range lines[:min(len(lines), 8)] {
			fmt.Fprintln(&out, line)
		}
	}
	fmt.Fprint(&out, "\n↑/↓ Select   p Preview   Enter Switch   q Quit")
	view := tea.NewView(out.String())
	view.AltScreen = true
	return view
}

func address(session api.Session) string {
	if session.Host == "" || session.Host == api.LocalHost {
		return session.Name
	}
	return session.Host + "/" + session.Name
}

// Pane output is data, not instructions for the example's terminal.
func plain(text string, multiline bool) string {
	return strings.Map(func(r rune) rune {
		if multiline && (r == '\n' || r == '\t') {
			return r
		}
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, ansi.Strip(text))
}
