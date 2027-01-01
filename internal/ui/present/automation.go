package present

import (
	"fmt"
	"strings"
	"time"

	"github.com/napisani/muxsy/api"
)

func ProgramOutcome(outcome api.RunOutcome) string {
	switch outcome {
	case "":
		return "running"
	case api.RunDone:
		return "program finished"
	default:
		return string(outcome)
	}
}

func AgentWork(work *api.AutomationWork) string {
	if work == nil {
		return "Agent time —"
	}
	label := "Agent time " + (time.Duration(work.DurationMS) * time.Millisecond).String()
	if t := work.Tokens; t != nil {
		label += fmt.Sprintf(" · %d tokens (%d in, %d out)", t.Input+t.Output, t.Input, t.Output)
	}
	return label
}

func CallWork(call api.AutomationCall) string {
	w := call.Work
	if w == nil {
		return ""
	}
	status := w.Phase
	switch w.Phase {
	case "waiting_input":
		status = "needs you: waiting for input"
	case "waiting_approval":
		status = "needs you: waiting for approval"
	case "ended":
		status = "agent finished"
	case "remote":
		status = "remote handoff · status unavailable here"
	case "unknown":
		status = "status unknown"
	}
	if w.Agent != "" {
		status += " " + w.Agent
	}
	if !w.Started.IsZero() {
		if !w.Ended.IsZero() {
			status += " · " + w.Ended.Sub(w.Started).Round(time.Millisecond).String()
		} else {
			status += " · started " + w.Started.Local().Format("Mon 15:04:05")
		}
	}
	if w.ObservedWait {
		status += " · wait observed"
	}
	if r := call.Report; r != nil {
		status += " · agent reports " + r.State + ": " + r.Summary
		if r.Ref != "" {
			status += " · " + r.Ref
		}
		status += " (not independently checked)"
	} else if w.Phase == "ended" {
		status += " · result not reported"
	}
	return status
}

// Trigger is when an automation runs: "every 30m", "daily 09:00 mon,fri",
// "at 2026-12-01 15:00" or "on agent.settled claude".
func Trigger(automation api.Automation) string {
	if event := automation.Event; event != nil {
		text := "on " + event.On
		for _, filter := range []string{event.Session, event.Kind, event.Outcome} {
			if filter != "" {
				text += " " + filter
			}
		}
		return text
	}
	schedule := automation.Schedule
	switch {
	case schedule == nil:
		return ""
	case schedule.Every != "":
		return "every " + schedule.Every
	case schedule.Daily != "" && len(schedule.Weekdays) > 0:
		return "daily " + schedule.Daily + " " + strings.Join(schedule.Weekdays, ",")
	case schedule.Daily != "":
		return "daily " + schedule.Daily
	}
	return "at " + schedule.At
}

// Does is what an automation does each run, in a few words.
func Does(automation api.Automation) string {
	switch {
	case automation.Run == "function":
		return "runs its init.lua program"
	case automation.Run != "":
		return "runs a program"
	case automation.Target != nil && automation.Target.New != "":
		return "prompts a new " + automation.Target.New
	case automation.Target != nil:
		return "prompts " + automation.Target.Session
	}
	return ""
}
