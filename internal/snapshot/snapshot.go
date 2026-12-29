// Package snapshot owns the daemon's interpretation of this host's
// sessions at one instant.
package snapshot

import (
	"log/slog"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/napisani/muxsy/internal/category"
	"github.com/napisani/muxsy/internal/forge"
	"github.com/napisani/muxsy/internal/hook"
	"github.com/napisani/muxsy/internal/host"
	"github.com/napisani/muxsy/internal/metadata"
	"github.com/napisani/muxsy/internal/mux"
)

// Freshness says how current a Session's row is.
type Freshness uint8

const (
	// Live rows are this host's, or come over a live link to their Host.
	Live Freshness = iota
	// Stored is a linked Host not reached yet.
	Stored
	// Stale rows are a Host's last known, while its link is down.
	Stale
)

type Session struct {
	Host host.Name `json:"host"`
	// Instance is the multiplexer server holding the Session.
	Instance mux.InstanceID `json:"instance,omitempty"`
	// ShortID is the id the Session's daemon minted; with the Host it is the
	// Session's address.
	ShortID      string          `json:"short_id,omitempty"`
	ID           string          `json:"id"`
	Name         string          `json:"name"`
	LastAttached string          `json:"last_attached"`
	Category     string          `json:"category,omitempty"`
	Alert        string          `json:"alert,omitempty"`
	Metadata     metadata.Result `json:"metadata"`
	Freshness    Freshness       `json:"freshness"`
	// Labels are the person's tags on the session.
	Labels map[string]string `json:"labels,omitempty"`
	// Hidden is set when a session.listing hook leaves the Session unlisted.
	Hidden bool `json:"hidden,omitempty"`
	// ScannedAt is when a remote row's Host last answered; zero for local rows.
	ScannedAt time.Time `json:"scanned_at"`
	// Windows are in multiplexer order.
	Windows []Window `json:"windows,omitempty"`
}

// Window is one window of a Session.
type Window struct {
	ID    string `json:"id"`
	Index int    `json:"index"`
	Name  string `json:"name"`
	// Active is true for the window its Session shows.
	Active bool   `json:"active"`
	Panes  []Pane `json:"panes"`
	// Size is zero when the multiplexer reports none; Layout is how the
	// panes are split.
	Size   mux.Size   `json:"size"`
	Layout mux.Layout `json:"layout"`
}

// Pane is one pane of a Window.
type Pane struct {
	ID      string    `json:"id"`
	Active  bool      `json:"active,omitempty"`
	Dead    bool      `json:"dead,omitempty"`
	Dir     string    `json:"dir,omitempty"`
	Program string    `json:"program,omitempty"`
	Rect    *mux.Rect `json:"rect,omitempty"`
}

func (s Session) Ref() host.Ref { return host.Ref{Host: s.Host, ID: s.ID} }

// HostState is the state of the link to a remote Host.
type HostState struct {
	Name      host.Name `json:"name"`
	Freshness Freshness `json:"freshness"`
	ScannedAt time.Time `json:"scanned_at"`
	// Err is the reason this launch's refresh failed.
	Err string `json:"error,omitempty"`
}

type Snapshot struct {
	// Visible is All without the Hidden Sessions; it is not sent, since All
	// carries the same rows.
	Visible    []Session   `json:"-"`
	All        []Session   `json:"all"`
	Categories []string    `json:"categories"`
	HostStates []HostState `json:"host_states"`
}

// TopologySource reads the multiplexer of one Host.
type TopologySource interface {
	Topology() (mux.Topology, error)
}

// Settings are what muxsy keeps of one session beyond the multiplexer.
type Settings struct {
	// ShortID is the id the daemon minted for the session.
	ShortID  string
	Category string
	Alert    string
	// Project, Review and Work are the cached lookups, as stored.
	Project, Review, Work string
	Labels                map[string]string
}

// Reading is a Host's multiplexer as it stands, with the settings kept for
// its sessions.
type Reading struct {
	Topology mux.Topology
	// Settings are by session id.
	Settings map[mux.SessionID]Settings
	// Categories are init.lua's, empty for the defaults.
	Categories []string
}

// Source reads one Host: its multiplexer and the settings kept for it.
type Source interface {
	Read() (Reading, error)
}

// Loader interprets this host's sessions.
type Loader struct {
	local  Source
	logger *slog.Logger
	hooks  hook.Runner

	mu           sync.Mutex
	localReading Reading
	// localStarted numbers each Load; localApplied is the newest whose
	// reading is in localReading.
	localStarted, localApplied uint64
}

// NewLocalLoader serves this host's Sessions.
func NewLocalLoader(local Source, logger *slog.Logger) *Loader {
	return &Loader{local: local, logger: logger}
}

// Listing is the Event that decides which Sessions are listed: a hook that
// returns false hides one, which stays in Snapshot.All. Every rebuild runs it
// over every Session, and the picker waits, so its bounds are short; a
// Session no hook answered in time is listed, since hiding Sessions by
// accident would leave an empty picker with no clue why.
var Listing = hook.NewEvent(hook.Spec{Name: "session.listing", Answer: hook.Veto, Timeout: 250 * time.Millisecond, Budget: 500 * time.Millisecond}, Session.listing)

// ListingFields are what a session.listing hook's ev holds.
type ListingFields struct {
	Host    string               `lua:"host"`
	Session ListingSessionFields `lua:"session"`
}

// ListingSessionFields describe the listed session.
type ListingSessionFields struct {
	ID       string `lua:"id"`
	Name     string `lua:"name"`
	Category string `lua:"category"`
	Alert    string `lua:"alert"`
	Project  string `lua:"project"`
}

func (s Session) listing() ListingFields {
	return ListingFields{Host: string(s.Host), Session: ListingSessionFields{
		ID: s.ID, Name: s.Name, Category: s.Category, Alert: s.Alert, Project: s.Metadata.Project,
	}}
}

// SetHooks runs the session.listing hooks of hooks on each rebuild. Unset,
// every Session is listed. Call it before the first load.
func (loader *Loader) SetHooks(hooks hook.Runner) { loader.hooks = hooks }

// Build interprets a reading already made by the caller. It runs no command.
func (loader *Loader) Build(reading Reading) (Snapshot, error) {
	loader.mu.Lock()
	defer loader.mu.Unlock()
	loader.localReading = reading
	return loader.build()
}

// Load reads the Host and rebuilds. Loads may overlap; a read that a
// later-started load has already superseded keeps the newer reading.
func (loader *Loader) Load() (Snapshot, error) {
	loader.mu.Lock()
	loader.localStarted++
	started := loader.localStarted
	loader.mu.Unlock()
	reading, err := loader.local.Read()
	if err != nil {
		return Snapshot{}, err
	}
	loader.mu.Lock()
	defer loader.mu.Unlock()
	if started > loader.localApplied {
		loader.localReading, loader.localApplied = reading, started
	}
	return loader.build()
}

func (loader *Loader) build() (Snapshot, error) {
	categorySet, err := category.New(loader.localReading.Categories)
	if err != nil {
		return Snapshot{}, err
	}
	categories := categorySet.Names()
	all := sessions(loader.localReading)
	SortByRecency(all)
	for index, result := range Listing.Fire(loader.hooks, all...) {
		all[index].Hidden = result.Veto != ""
		for _, warning := range result.Warnings {
			loader.logger.Warn("config.session_listing", "session", all[index].Name, "err", warning)
		}
	}
	return Snapshot{Visible: Visible(all), All: all, Categories: categories}, nil
}

// Visible is the Sessions of all that are not Hidden, in order.
func Visible(all []Session) []Session {
	visible := make([]Session, 0, len(all))
	for _, session := range all {
		if !session.Hidden {
			visible = append(visible, session)
		}
	}
	return visible
}

// Build interprets a reading alone, without stored remote rows.
func Build(reading Reading) (Snapshot, error) {
	return NewLocalLoader(nil, slog.New(slog.DiscardHandler)).Build(reading)
}

func sessions(reading Reading) []Session {
	result := make([]Session, 0, len(reading.Topology.Sessions))
	for _, found := range reading.Topology.Sessions {
		result = append(result, newSession(reading.Topology.Instance, found, reading.Settings[found.ID]))
	}
	return result
}

// PrintableReview is found with its text as Printable leaves it.
func PrintableReview(found forge.Review) forge.Review {
	found.Label, found.Noun = Printable(found.Label), Printable(found.Noun)
	found.Title, found.Base = Printable(found.Title), Printable(found.Base)
	found.Failing = slices.Clone(found.Failing)
	for index, name := range found.Failing {
		found.Failing[index] = Printable(name)
	}
	if found.Stack != nil {
		stack := *found.Stack
		stack.Below.Label, stack.Above.Label = Printable(stack.Below.Label), Printable(stack.Above.Label)
		found.Stack = &stack
	}
	return found
}

func newSession(instance mux.InstanceID, found mux.Session, settings Settings) Session {
	// Another host's daemon may have cached the lookups, so their text is
	// cleaned before it reaches a terminal.
	cached := metadata.Hydrate(settings.Project, settings.Review, settings.Work)
	cached.Project, cached.Line = Printable(cached.Project), Printable(cached.Line)
	cached.Review, cached.Work.Base = PrintableReview(cached.Review), Printable(cached.Work.Base)
	session := Session{
		Host: host.Local, Instance: instance, ShortID: settings.ShortID, ID: string(found.ID), Name: found.Name,
		Category: settings.Category, Alert: settings.Alert, Metadata: cached, Freshness: Live, Labels: settings.Labels,
	}
	if !found.LastAttached.IsZero() {
		session.LastAttached = strconv.FormatInt(found.LastAttached.Unix(), 10)
	}
	for _, window := range found.Windows {
		listed := Window{ID: string(window.ID), Index: window.Index, Name: window.Name, Active: window.Active, Size: window.Size, Layout: window.Layout()}
		for _, pane := range window.Panes {
			listed.Panes = append(listed.Panes, Pane{ID: string(pane.ID), Active: pane.Active, Dead: pane.Dead, Dir: pane.Dir, Program: pane.Program, Rect: pane.Rect})
		}
		session.Windows = append(session.Windows, listed)
	}
	return session
}

// Printable removes control characters, so text set on another Host cannot
// send escape sequences to the local terminal.
func Printable(text string) string {
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f || (r >= 0x80 && r <= 0x9f) {
			return -1
		}
		return r
	}, text)
}

// SortByRecency orders Sessions most recently attached first.
func SortByRecency(result []Session) {
	sort.SliceStable(result, func(i, j int) bool {
		left, leftOK := attached(result[i].LastAttached)
		right, rightOK := attached(result[j].LastAttached)
		if leftOK != rightOK {
			return leftOK
		}
		return left > right
	})
}

func attached(value string) (int64, bool) {
	if value == "" {
		return 0, false
	}
	timestamp, err := strconv.ParseInt(value, 10, 64)
	return timestamp, err == nil
}
