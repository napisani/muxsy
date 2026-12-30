package picker

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
	"github.com/napisani/muxsy/internal/ui/picker/core"
	"github.com/napisani/muxsy/internal/ui/present"
)

// UI is the name the picker keeps its settings under in the daemon.
const UI = "picker"

// connectTimeout bounds reaching the daemon, which may have to start first.
const connectTimeout = 15 * time.Second

// ErrUnavailable is a daemon the picker could not reach before it opened.
var ErrUnavailable = errors.New("the muxsy daemon is unavailable")

// Options are what Run needs from outside.
type Options struct {
	View string
	// Connect reaches the local daemon, starting one when none runs.
	Connect func(context.Context) (*apiclient.Client, error)
	Hello   func(context.Context) (api.Hello, error)
	// Caller is the terminal the picker was opened over.
	Caller  api.Caller
	Browser core.Opener
	Logger  *slog.Logger
	// Program runs the view until it closes.
	Program func(tea.Model) error
	// ExecDiff lends the picker terminal to the locally configured viewer.
	ExecDiff func([]string, api.SessionDiffContext, tea.ExecCallback) tea.Cmd
}

// Run opens the picker over the local daemon and returns once it closes.
func Run(options Options) error {
	ctx, cancel := context.WithTimeout(context.Background(), connectTimeout)
	defer cancel()
	client, err := options.Connect(ctx)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	defer func() { _ = client.Close() }()
	feed := &feed{connect: options.Connect, logger: options.Logger}
	preferences, err := feed.subscribe(ctx)
	if err != nil {
		return fmt.Errorf("%w: %w", ErrUnavailable, err)
	}
	list := feed.mirror.List()
	deps := core.Deps{Daemon: &daemonAPI{client: client, caller: options.Caller}, Browser: options.Browser, Logger: options.Logger}
	if options.Hello != nil {
		hello, err := options.Hello(ctx)
		if err != nil {
			options.Logger.Warn("picker.hello", "err", err)
		} else {
			deps.Self = hello.Host
		}
	}
	c := core.New(deps, list, preferences)
	model := New(c).withTheme(preferences[themePreference])
	model.diffCommand = diffCommandOf(preferences)
	model.comparisons = preferences[comparisonsPreference] == "true"
	model.execDiff = options.ExecDiff
	model.diffTarget = func(ctx context.Context, params api.SessionDiffParams) (api.SessionDiffContext, error) {
		var result api.SessionDiffContext
		conn, err := options.Connect(ctx)
		if err != nil {
			return result, err
		}
		defer func() { _ = conn.Close() }()
		if params.Comparison != "" && conn.Daemon.Before(api.Protocol{Major: 3, Minor: 29}) {
			return result, fmt.Errorf("upgrade the local daemon to protocol 3.29 for comparison handoff")
		}
		err = conn.Call(ctx, api.MethodSessionDiff, params, &result)
		return result, err
	}
	switch options.View {
	case "inbox":
		model, model.startup = model.openInbox()
	case "automations":
		model, model.startup = model.openAutomations()
	case "create":
		model, model.startup = model.openCreateForm()
	}
	if len(list.Warnings) > 0 {
		model = model.WithWarning(strings.Join(list.Warnings, "; "))
	}
	err = options.Program(model.WithUpdates(feed.next))
	if save := c.SaveTags(); save != nil {
		if saved, ok := save().(core.TagsSaved); ok && saved.Err != nil {
			options.Logger.Warn("picker.tags", "err", saved.Err.Error())
		}
	}
	return err
}

// daemonAPI is the picker's daemon over one connection. caller names the
// terminal the picker was opened over, so the daemon finds the client to move.
type daemonAPI struct {
	client *apiclient.Client
	mu     sync.Mutex
	caller api.Caller
}

func (d *daemonAPI) terminal() api.Caller {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.caller
}

func (d *daemonAPI) List(ctx context.Context) (api.SessionList, error) {
	return d.client.ListSessions(ctx)
}

func (d *daemonAPI) SwitchTo(ctx context.Context, session api.Session, window string) error {
	return d.client.SwitchSession(ctx, api.SessionSwitchParams{
		Session: session.ID, Host: session.Host, ShortID: session.ShortID, Name: session.Name, Window: window, Caller: d.terminal(),
	})
}

func (d *daemonAPI) Mark(ctx context.Context, params api.MarkParams) (api.MarkResult, error) {
	return d.client.Mark(ctx, params)
}

func (d *daemonAPI) Send(ctx context.Context, params api.SendParams) (api.Send, error) {
	return d.client.Send(ctx, params)
}

func (d *daemonAPI) SendStatus(ctx context.Context, send string) (api.Send, error) {
	return d.client.SendStatus(ctx, api.SendStatusParams{Send: send})
}

func (d *daemonAPI) History(ctx context.Context, params api.HistoryParams) (api.History, error) {
	return d.client.History(ctx, params)
}

func (d *daemonAPI) Read(ctx context.Context, params api.ReadParams) (api.ReadResult, error) {
	return d.client.Read(ctx, params)
}

func (d *daemonAPI) Input(ctx context.Context, params api.InputParams) (api.InputResult, error) {
	return d.client.Input(ctx, params)
}

func (d *daemonAPI) Preview(ctx context.Context, params api.SessionPreviewParams) (api.SessionPreview, error) {
	return d.client.PreviewSession(ctx, params)
}

// SetCategory addresses the Session by the short id its daemon minted, after
// its host's name for another host's.
func (d *daemonAPI) SetCategory(ctx context.Context, session api.Session, category string) error {
	address := present.Qualified(session.Host, session.ShortID)
	return d.client.SetSession(ctx, api.SessionSetParams{Session: address, Setting: api.SettingCategory, Value: category})
}

func (d *daemonAPI) SetLabel(ctx context.Context, session api.Session, label string) error {
	address := present.Qualified(session.Host, session.ShortID)
	return d.client.SetSession(ctx, api.SessionSetParams{Session: address, Setting: api.SettingLabel, Value: label})
}

func (d *daemonAPI) Create(ctx context.Context, params api.SessionCreateParams) (api.Created, error) {
	return d.client.CreateSession(ctx, params)
}

func (d *daemonAPI) OpenRepo(ctx context.Context, params api.RepoOpenParams) (api.RepoOpened, error) {
	return d.client.RepoOpen(ctx, params)
}

func (d *daemonAPI) CreateWorktree(ctx context.Context, params api.WorktreeCreateParams) (api.WorktreeCreated, error) {
	return d.client.WorktreeCreate(ctx, params)
}

func (d *daemonAPI) Spawn(ctx context.Context, params api.SpawnParams) (api.Spawned, error) {
	return d.client.Spawn(ctx, params)
}

func (d *daemonAPI) Fork(ctx context.Context, params api.ForkParams) (api.Spawned, error) {
	return d.client.Fork(ctx, params)
}

func (d *daemonAPI) RecoverPane(ctx context.Context, p api.RecoverParams) (api.Recovered, error) {
	return d.client.RecoverPane(ctx, p)
}

func (d *daemonAPI) Stopped(ctx context.Context, on string) (api.Stopped, error) {
	return d.client.Stopped(ctx, api.StoppedParams{Host: on})
}

func (d *daemonAPI) Resume(ctx context.Context, params api.ResumeParams) (api.Spawned, error) {
	return d.client.Resume(ctx, params)
}

func (d *daemonAPI) RestartAgent(ctx context.Context, params api.RestartParams) (api.Restarted, error) {
	return d.client.RestartAgent(ctx, params)
}

func (d *daemonAPI) Agents(ctx context.Context, on string) (api.AgentKinds, error) {
	return d.client.AgentKinds(ctx, api.AgentKindsParams{Host: on})
}

func (d *daemonAPI) Models(ctx context.Context, on, kind string) (api.AgentModels, error) {
	return d.client.AgentModels(ctx, api.AgentModelsParams{Host: on, Kind: kind})
}

func (d *daemonAPI) Skills(ctx context.Context, params api.AgentSkillsParams) (api.AgentSkills, error) {
	return d.client.AgentSkills(ctx, params)
}

func (d *daemonAPI) Repos(ctx context.Context, on string) ([]api.Repo, error) {
	repos, err := d.client.RepoList(ctx, api.RepoListParams{Host: on})
	return repos.Repos, err
}

func (d *daemonAPI) Remove(ctx context.Context, session api.Session) api.Removed {
	removed, err := d.client.RemoveSession(ctx, api.SessionRemoveParams{Session: session.Ref(), Name: session.Name, Caller: d.terminal()})
	if err != nil {
		return api.Removed{Ref: session.Ref(), Failure: err.Error()}
	}
	if !session.Ref().Remote() && removed.Client != "" {
		d.mu.Lock()
		d.caller = api.Caller{Client: removed.Client, Multiplexer: d.caller.Multiplexer}
		d.mu.Unlock()
	}
	return removed
}

func (d *daemonAPI) RefreshMetadata(ctx context.Context) (api.MetadataRefresh, error) {
	return d.client.RefreshMetadata(ctx)
}

func (d *daemonAPI) Enrich(ctx context.Context, session api.Session, force bool) (api.SessionEnrichResult, error) {
	return d.client.EnrichSession(ctx, api.SessionEnrichParams{Host: session.Host, ShortID: session.ShortID, Name: session.Name, Force: force})
}

func (d *daemonAPI) Restore(ctx context.Context, host string) (api.RestoreReport, error) {
	return d.client.RestoreRun(ctx, api.RestoreRunParams{Host: host})
}

func (d *daemonAPI) Automations(ctx context.Context) (api.AutomationList, error) {
	return d.client.AutomationList(ctx, api.AutomationListParams{})
}

func (d *daemonAPI) PauseAutomation(ctx context.Context, address string, paused bool) error {
	_, err := d.client.AutomationSet(ctx, api.AutomationSetParams{Automation: address, Paused: paused})
	return err
}

func (d *daemonAPI) RunAutomation(ctx context.Context, address string) (api.AutomationRun, error) {
	return d.client.AutomationRun(ctx, api.AutomationParams{Automation: address})
}

func (d *daemonAPI) RemoveAutomation(ctx context.Context, address string) error {
	return d.client.AutomationRemove(ctx, api.AutomationParams{Automation: address})
}

func (d *daemonAPI) AutomationRuns(ctx context.Context, address string) ([]api.AutomationRun, error) {
	runs, err := d.client.AutomationRuns(ctx, api.AutomationRunsParams{Automation: address})
	return runs.Runs, err
}

func (d *daemonAPI) Remember(ctx context.Context, key, value string) error {
	return d.client.UISet(ctx, UI, key, value)
}

// reconnectDelay paces the attempts to get live updates back.
const reconnectDelay = time.Second

// feed keeps the picker's rows current from the daemon's events, on a
// connection of its own: when it is lost, the feed reconnects and resumes,
// starting the daemon again if it is gone.
type feed struct {
	connect      func(context.Context) (*apiclient.Client, error)
	logger       *slog.Logger
	subscription *apiclient.Subscription
	mirror       *apiclient.Mirror
	generation   string
	// paused is set while the picker shows that updates stopped.
	paused bool
	// pending is an event to return before reading the next.
	pending core.Event
}

// subscribe subscribes, resuming after the mirror's last event if there is
// one.
func (f *feed) subscribe(ctx context.Context) (map[string]string, error) {
	client, err := f.connect(ctx)
	if err != nil {
		return nil, err
	}
	var after uint64
	resumed := f.mirror != nil
	if resumed {
		after = f.mirror.Seq()
	}
	result, subscription, err := client.Subscribe(ctx, api.SubscribeParams{After: after, Generation: f.generation})
	if err != nil {
		_ = client.Close()
		return nil, err
	}
	if result.List != nil {
		f.mirror = apiclient.NewMirror(*result.List, result.Seq)
	} else if f.mirror == nil {
		_ = client.Close()
		return nil, errors.New("the daemon sent no snapshot")
	}
	for _, event := range result.Events {
		f.mirror.Apply(event)
	}
	f.subscription, f.generation = subscription, result.Generation
	if resumed {
		// What changed while it was away is in the mirror, but notices of
		// automations and of hosts back are not: list them again.
		f.pending = core.AutomationsChanged{}
	}
	return readPreferences(ctx, client, f.logger), nil
}

// next waits for the next change to the mirrored list. While the connection
// is lost it says so once, then retries until it is back.
//
// CONTRACT: Model.WithUpdates takes next as a func() core.Event, where a
// nil event would end the updates.
func (f *feed) next() core.Event {
	for {
		if f.subscription == nil {
			ctx, cancel := context.WithTimeout(context.Background(), connectTimeout)
			preferences, err := f.subscribe(ctx)
			cancel()
			if err != nil {
				if !f.paused {
					f.paused = true
					return core.SnapshotChanged{Current: f.mirror.List(), Problem: "live updates paused: " + err.Error()}
				}
				time.Sleep(reconnectDelay)
				continue
			}
			f.paused = false
			return core.SnapshotChanged{Current: f.mirror.List(), Preferences: preferences}
		}
		if f.pending != nil {
			pending := f.pending
			f.pending = nil
			return pending
		}
		event, err := f.subscription.Next(context.Background())
		if err != nil {
			f.subscription = nil
			continue
		}
		if event.Type == api.EventAutomationChanged && event.Seq > f.mirror.Seq() {
			f.mirror.Apply(event)
			return core.AutomationsChanged{Host: event.Host}
		}
		before := f.mirror.List()
		if f.mirror.Apply(event) {
			// Notices sent while a host's link was down are not sent again.
			if host, back := cameBack(before, f.mirror.List()); back {
				f.pending = core.AutomationsChanged{Host: host}
			}
			return core.SnapshotChanged{Current: f.mirror.List()}
		}
	}
}

// cameBack is a host whose link is live in after but was not in before.
func cameBack(before, after api.SessionList) (string, bool) {
	for _, state := range after.HostStates {
		if state.Freshness == api.Live && !slices.ContainsFunc(before.HostStates, func(was api.HostState) bool {
			return was.Name == state.Name && was.Freshness == api.Live
		}) {
			return state.Name, true
		}
	}
	return "", false
}
