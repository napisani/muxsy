package core

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/ui/present"
)

// automationLists is every host's automations as last listed, and the runs
// read for each. One listing is in flight at a time: a notice while one is
// asks for one more after it.
type automationLists struct {
	list     []api.Automation
	warnings []string
	loaded   bool
	// err is why the latest listing failed, nil once one answers.
	err      error
	loading  bool
	again    bool
	runs     map[string]runsRead
	runsLoad uint64
}

// runsRead is an automation's runs as last read, or why they could not be.
type runsRead struct {
	view     string
	overflow bool
	runs     []api.AutomationRun
	err      error
}

// AutomationsLoaded reports automation.list.
type AutomationsLoaded struct {
	List api.AutomationList
	Err  error
}

// AutomationActed reports a pause, resume, run or removal of the
// automation at Address; the daemon's notice brings the list up to date.
type AutomationActed struct {
	Address string
	Action  Action
	Paused  bool
	Run     api.AutomationRun
	Err     error
}

// RunsLoaded reports automation.runs for the automation at Address.
type RunsLoaded struct {
	load     uint64
	Address  string
	View     string
	Overflow bool
	Runs     []api.AutomationRun
	Err      error
}

// AutomationsChanged reports that Host's automations changed, so the list
// is read again.
type AutomationsChanged struct{ Host string }

func (AutomationsLoaded) event()  {}
func (AutomationActed) event()    {}
func (RunsLoaded) event()         {}
func (AutomationsChanged) event() {}

// automationTimeout bounds an automation call, which may ask every host.
const automationTimeout = 30 * time.Second

// LoadAutomations lists every host's automations again, or, while a listing
// is in flight, once more after it; nil then.
func (c *Core) LoadAutomations() Task {
	if c.automations.loading {
		c.automations.again = true
		return nil
	}
	c.automations.loading, c.automations.again = true, false
	return func() Event {
		ctx, cancel := context.WithTimeout(context.Background(), automationTimeout)
		defer cancel()
		list, err := c.deps.Daemon.Automations(ctx)
		return AutomationsLoaded{List: list, Err: err}
	}
}

// ListAgain reports whether a notice came while the last listing was in
// flight, so another is due.
func (c *Core) ListAgain() bool { return c.automations.again }

func (c *Core) applyAutomations(loaded AutomationsLoaded) {
	c.automations.loading = false
	c.automations.err = loaded.Err
	if loaded.Err != nil {
		return
	}
	list := make([]api.Automation, 0, len(loaded.List.Automations))
	for _, automation := range loaded.List.Automations {
		if automation.Host == api.LocalHost && c.deps.Self != "" {
			automation.Host = c.deps.Self
		}
		list = append(list, printable(automation))
	}
	slices.SortFunc(list, func(a, b api.Automation) int {
		if local := c.IsCurrentHost(a.Host); local != c.IsCurrentHost(b.Host) {
			if local {
				return -1
			}
			return 1
		}
		if a.Host != b.Host {
			return strings.Compare(a.Host, b.Host)
		}
		return strings.Compare(a.Name, b.Name)
	})
	warnings := make([]string, 0, len(loaded.List.Warnings))
	for _, warning := range loaded.List.Warnings {
		warnings = append(warnings, present.Line(warning))
	}
	c.automations.list, c.automations.warnings, c.automations.loaded = list, warnings, true
}

// printable is an automation with every field drawn on one line made
// printable: another host or an agent wrote them. The prompt and program
// keep their lines, which the detail box shows as written.
func printable(automation api.Automation) api.Automation {
	line := present.Line
	automation.Address, automation.Host, automation.Name = line(automation.Address), line(automation.Host), line(automation.Name)
	automation.Source, automation.Pause = api.AutomationSource(line(string(automation.Source))), api.AutomationPause(line(string(automation.Pause)))
	automation.Missed, automation.Timeout, automation.CloseAfter = line(automation.Missed), line(automation.Timeout), line(automation.CloseAfter)
	automation.Expect, automation.Revision, automation.TimeZone = line(automation.Expect), line(automation.Revision), line(automation.TimeZone)
	automation.SetupNotes = slices.Clone(automation.SetupNotes)
	for i, note := range automation.SetupNotes {
		automation.SetupNotes[i] = line(note)
	}
	automation.Prompt, automation.Run = present.Printable(automation.Prompt), present.Printable(automation.Run)
	creator := &automation.Creator
	creator.Kind, creator.Agent, creator.Host, creator.AgentKind, creator.Session, creator.Pairing = line(creator.Kind), line(creator.Agent), line(creator.Host), line(creator.AgentKind), line(creator.Session), line(creator.Pairing)
	if schedule := automation.Schedule; schedule != nil {
		copied := api.ScheduleSpec{Every: line(schedule.Every), Daily: line(schedule.Daily), At: line(schedule.At)}
		for _, day := range schedule.Weekdays {
			copied.Weekdays = append(copied.Weekdays, line(day))
		}
		automation.Schedule = &copied
	}
	if event := automation.Event; event != nil {
		automation.Event = &api.EventSpec{On: line(event.On), Session: line(event.Session), Kind: line(event.Kind), Outcome: line(event.Outcome)}
	}
	if target := automation.Target; target != nil {
		automation.Target = &api.AutomationTarget{Session: line(target.Session), New: line(target.New), Dir: line(target.Dir),
			Kind: line(target.Kind), Worktree: line(target.Worktree), Profile: line(target.Profile),
			AgentTuning: api.AgentTuning{Model: line(target.Model), Effort: line(target.Effort)}}
	}
	if last := automation.LastRun; last != nil {
		run := printableRun(*last)
		automation.LastRun = &run
	}
	return automation
}

// printableRun is a run with its text made one printable line each.
func printableRun(run api.AutomationRun) api.AutomationRun {
	line := present.Line
	run.ID, run.Trigger, run.Reason = line(run.ID), line(run.Trigger), line(run.Reason)
	run.Expect, run.Revision = line(run.Expect), line(run.Revision)
	run.Outcome = api.RunOutcome(line(string(run.Outcome)))
	calls := make([]api.AutomationCall, 0, len(run.Calls))
	for _, call := range run.Calls {
		call.Fn, call.Target, call.Send, call.Error = line(call.Fn), line(call.Target), line(call.Send), line(call.Error)
		if call.Work != nil {
			w := *call.Work
			w.Phase, w.Agent = line(w.Phase), line(w.Agent)
			call.Work = &w
		}
		if call.Report != nil {
			r := *call.Report
			r.State, r.Summary, r.Ref, r.Agent = line(r.State), line(r.Summary), line(r.Ref), line(r.Agent)
			call.Report = &r
		}
		calls = append(calls, call)
	}
	run.Calls = calls
	return run
}

// AutomationsLoadedOnce reports whether a listing has answered yet, and
// why the latest failed.
func (c *Core) AutomationsLoadedOnce() (bool, error) { return c.automations.loaded, c.automations.err }

// IsCurrentHost identifies the daemon the picker is connected to.
func (c *Core) IsCurrentHost(host string) bool {
	return host == api.LocalHost || host == c.deps.Self
}

// AutomationList filters by address, trigger or what the automation does.
// The current host comes first, then hosts and names alphabetically. Callers must not change it.
func (c *Core) AutomationList(query string) []api.Automation {
	if query == "" {
		return c.automations.list
	}
	query = strings.ToLower(query)
	var matched []api.Automation
	for _, automation := range c.automations.list {
		text := strings.ToLower(strings.Join([]string{automation.Host, automation.Address, present.Trigger(automation), present.Does(automation)}, " "))
		if strings.Contains(text, query) {
			matched = append(matched, automation)
		}
	}
	return matched
}

// AutomationWarnings are the hosts the last listing could not ask.
func (c *Core) AutomationWarnings() []string { return c.automations.warnings }

// ToggleAutomation pauses a running automation and resumes a paused one.
// The list shows the change at once, so a second toggle before the daemon's
// notice undoes it rather than repeating it.
func (c *Core) ToggleAutomation(automation api.Automation) Task {
	paused := automation.Pause == ""
	for index := range c.automations.list {
		if c.automations.list[index].Address == automation.Address {
			c.automations.list[index].Pause = ""
			if paused {
				c.automations.list[index].Pause = api.PausedByUser
			}
		}
	}
	return func() Event {
		ctx, cancel := context.WithTimeout(context.Background(), automationTimeout)
		defer cancel()
		err := c.deps.Daemon.PauseAutomation(ctx, automation.Address, paused)
		return AutomationActed{Address: automation.Address, Action: AutomationPause, Paused: paused, Err: err}
	}
}

// RunAutomation runs an automation now, as its owning host's daemon allows.
func (c *Core) RunAutomation(automation api.Automation) Task {
	return func() Event {
		ctx, cancel := context.WithTimeout(context.Background(), automationTimeout)
		defer cancel()
		run, err := c.deps.Daemon.RunAutomation(ctx, automation.Address)
		return AutomationActed{Address: automation.Address, Action: AutomationRun, Run: printableRun(run), Err: err}
	}
}

// RemoveAutomation removes an automation added through the API.
func (c *Core) RemoveAutomation(automation api.Automation) Task {
	return func() Event {
		ctx, cancel := context.WithTimeout(context.Background(), automationTimeout)
		defer cancel()
		err := c.deps.Daemon.RemoveAutomation(ctx, automation.Address)
		return AutomationActed{Address: automation.Address, Action: AutomationRemove, Err: err}
	}
}

// LoadRuns reads an automation's latest runs.
func (c *Core) LoadRuns(address, view string) Task {
	if c.automations.runs[address].view != view {
		delete(c.automations.runs, address)
	}
	c.automations.runsLoad++
	load := c.automations.runsLoad
	return func() Event {
		ctx, cancel := context.WithTimeout(context.Background(), automationTimeout)
		defer cancel()
		runs, err := c.deps.Daemon.AutomationRuns(ctx, api.AutomationRunsParams{Automation: address, View: view})
		return RunsLoaded{load: load, Address: address, View: view, Overflow: runs.WorkOverflow, Runs: runs.Runs, Err: err}
	}
}

func (c *Core) applyRuns(loaded RunsLoaded) {
	if c.automations.runs == nil {
		c.automations.runs = make(map[string]runsRead)
	}
	read := runsRead{view: loaded.View, overflow: loaded.Overflow, err: loaded.Err}
	for _, run := range loaded.Runs {
		read.runs = append(read.runs, printableRun(run))
	}
	c.automations.runs[loaded.Address] = read
}

func (c *Core) WorkOverflow(address string) bool { return c.automations.runs[address].overflow }

// Runs are the runs last read for the automation at address, newest last;
// loaded is false until a read answers, and err is why the last failed.
func (c *Core) Runs(address string) (runs []api.AutomationRun, loaded bool, err error) {
	read, loaded := c.automations.runs[address]
	return read.runs, loaded, read.err
}
