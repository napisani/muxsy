package automations

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/napisani/muxsy/internal/agents"
	"github.com/napisani/muxsy/internal/hook"
	"github.com/napisani/muxsy/internal/host"
)

// Setting is init.lua's automations, by name. Every host checks all of them,
// so a mistake fails the load everywhere alike; only the host each names
// runs it.
var Setting = hook.NewSetting("automations", func(entries map[string]Entry) ([]Automation, error) {
	listed := make([]Automation, 0, len(entries))
	for _, name := range slices.Sorted(maps.Keys(entries)) {
		entry := entries[name]
		automation, err := entry.build(name, Config, Creator{Kind: string(Config)}, Program{Function: entry.Run.Written()}, time.Local)
		if err != nil {
			return nil, hook.Under(name, err)
		}
		listed = append(listed, automation)
	}
	return listed, nil
})

// Entry is one automation as init.lua writes it.
type Entry struct {
	// Host is the one host that runs it; init.lua is shared, so it is
	// always named.
	Host     string       `lua:"host"`
	Schedule ScheduleSpec `lua:"schedule,optional"`
	Event    EventSpec    `lua:"event,optional"`
	// Run is function(occ, muxsy), the automation's program.
	Run RunFunction `lua:"run,optional"`
	// Prompt is the shorthand for a program that only prompts Target.
	Expect  string     `lua:"expect,optional"`
	Prompt  string     `lua:"prompt,optional"`
	Target  TargetSpec `lua:"target,optional"`
	Missed  string     `lua:"missed,optional,enum=skip|once"`
	Cap     int        `lua:"cap,optional"`
	Timeout string     `lua:"timeout,optional"`
	// CloseAfter is a duration such as "10m".
	CloseAfter string `lua:"close_after,optional"`
}

// RunFunction is an automation's program in init.lua.
type RunFunction hook.Function

// Written reports whether init.lua wrote the program.
func (f RunFunction) Written() bool { return hook.Function(f).Written() }

// LuaSignature is the program's type for the generated definitions; the
// program package writes both classes.
func (RunFunction) LuaSignature() string {
	return "fun(occ: muxsy.automations.Occurrence, muxsy: muxsy.automations.Functions)"
}

// ScheduleSpec is a schedule as init.lua writes it: one of every, daily
// (with weekdays) and at.
type ScheduleSpec struct {
	Every    string   `lua:"every,optional"`
	Daily    string   `lua:"daily,optional"`
	Weekdays []string `lua:"weekdays,optional"`
	At       string   `lua:"at,optional"`
}

// EventSpec is an event trigger as init.lua writes it.
type EventSpec struct {
	On      string `lua:"on,optional,enum=agent.settled|agent.asked|agent.exited"`
	Session string `lua:"session,optional"`
	Kind    string `lua:"kind,optional"`
	Outcome string `lua:"outcome,optional,enum=ok|aborted|errored"`
}

// TargetSpec is a target as init.lua writes it, with its recipe inline.
type TargetSpec struct {
	Session  string `lua:"session,optional"`
	New      string `lua:"new,optional"`
	Dir      string `lua:"dir,optional"`
	Kind     string `lua:"kind,optional"`
	Worktree string `lua:"worktree,optional"`
	Profile  string `lua:"profile,optional"`
	Model    string `lua:"model,optional"`
	Effort   string `lua:"effort,optional"`
	// ContinueConversation keeps one agent across runs; it needs Session.
	ContinueConversation bool `lua:"continue_conversation,optional"`
}

func (s ScheduleSpec) written() bool {
	return s.Every != "" || s.Daily != "" || len(s.Weekdays) > 0 || s.At != ""
}

// Schedule reads the schedule's times in zone.
func (s ScheduleSpec) Schedule(zone *time.Location) (*Schedule, error) {
	if !s.written() {
		return nil, nil
	}
	var schedule Schedule
	var err error
	if s.Every != "" {
		if schedule.Every, err = ParseEvery(s.Every); err != nil {
			return nil, err
		}
	}
	if s.Daily != "" {
		clock, err := ParseClock(s.Daily)
		if err != nil {
			return nil, err
		}
		schedule.Daily = &clock
	}
	for _, name := range s.Weekdays {
		day, err := ParseWeekday(name)
		if err != nil {
			return nil, err
		}
		schedule.Weekdays = append(schedule.Weekdays, day)
	}
	if s.At != "" {
		if schedule.At, err = ParseAt(s.At, zone); err != nil {
			return nil, err
		}
	}
	return &schedule, nil
}

// EventNames are the events a trigger may run on, and Outcomes the outcomes
// an agent.settled trigger may narrow to.
var (
	EventNames = []string{"agent.settled", "agent.asked", "agent.exited"}
	Outcomes   = []string{"ok", "aborted", "errored"}
)

// Filter is the event trigger, or nil when none was written.
func (e EventSpec) Filter() (*EventFilter, error) {
	if e == (EventSpec{}) {
		return nil, nil
	}
	switch {
	case !slices.Contains(EventNames, e.On):
		return nil, fmt.Errorf("event.on: %q is not one of %s", e.On, strings.Join(EventNames, ", "))
	case e.Outcome != "" && e.On != EventNames[0]:
		return nil, errors.New("event.outcome: only agent.settled has an outcome")
	case e.Outcome != "" && !slices.Contains(Outcomes, e.Outcome):
		return nil, fmt.Errorf("event.outcome: %q is not one of %s", e.Outcome, strings.Join(Outcomes, ", "))
	}
	return &EventFilter{On: e.On, Session: e.Session, Kind: e.Kind, Outcome: e.Outcome}, nil
}

// Target is the target and its recipe.
func (t TargetSpec) Target() Target {
	return Target{Session: t.Session, New: t.New, ContinueConversation: t.ContinueConversation, Recipe: Recipe{
		Dir: t.Dir, Kind: t.Kind, Worktree: t.Worktree, Profile: t.Profile, Tuning: agents.Tuning{Model: t.Model, Effort: agents.Effort(t.Effort)},
	}}
}

// NewRuntime is an automation added through the API: entry as init.lua
// would write it, but with Lua source as its program, read in zone.
func NewRuntime(name string, entry Entry, source string, creator Creator, zone *time.Location) (Automation, error) {
	if entry.Run.Written() {
		return Automation{}, errors.New("run: send the program as Lua source")
	}
	return entry.build(name, Runtime, creator, Program{Source: source}, zone)
}

func (e Entry) build(name string, source Source, creator Creator, program Program, zone *time.Location) (Automation, error) {
	if host.Name(e.Host) == host.Local {
		return Automation{}, errors.New(`host: name the host that runs it; "local" would be every host sharing init.lua`)
	}
	schedule, err := e.Schedule.Schedule(zone)
	if err != nil {
		return Automation{}, err
	}
	filter, err := e.Event.Filter()
	if err != nil {
		return Automation{}, err
	}
	automation := Automation{
		Name: name, Host: host.Name(e.Host), Source: source, Creator: creator,
		Schedule: schedule, Event: filter, Program: program,
		Expect: e.Expect, Prompt: e.Prompt, Target: e.Target.Target(),
		Missed: Missed(e.Missed), Cap: e.Cap, Timeout: DefaultTimeout,
	}
	if automation.Missed == "" {
		automation.Missed = SkipMissed
	}
	if automation.Cap == 0 {
		automation.Cap = DefaultCap
	}
	if e.Timeout != "" {
		if automation.Timeout, err = time.ParseDuration(e.Timeout); err != nil {
			return Automation{}, errors.New("timeout: not a duration such as 60s or 5m")
		}
	}
	if e.CloseAfter != "" {
		if automation.CloseAfter, err = time.ParseDuration(e.CloseAfter); err != nil {
			return Automation{}, errors.New("close_after: not a duration such as 10m or 24h")
		}
		if automation.CloseAfter <= 0 {
			return Automation{}, errors.New("close_after: must be longer than 0; leave it out to keep sessions open")
		}
	}
	return automation, automation.Validate()
}
