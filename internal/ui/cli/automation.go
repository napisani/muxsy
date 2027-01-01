package cli

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
	"github.com/napisani/muxsy/internal/ui/present"
)

const automationAddUsage = `usage: muxsy automation add --name NAME [--host HOST]
    (--every DURATION | --daily HH:MM [--weekdays mon,tue,...] | --at "YYYY-MM-DD HH:MM"
     | --on agent.settled|agent.asked|agent.exited [--from-session S] [--from-kind K] [--outcome O])
    (--run FILE|- | (--session S | --new TEMPLATE) [--dir D] [--kind K] [--model M] [--effort E]
                                        [--worktree LINE] [--profile P] PROMPT|-)
    [--missed skip|once] [--cap N] [--timeout DURATION]
    [--close-after DURATION] [--expect TEXT] [--json]`

// withClient runs do with the local daemon's client within timeout.
func withClient(env Env, timeout time.Duration, do func(context.Context, *apiclient.Client) error) int {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	client, err := env.Connect(ctx)
	if err != nil {
		return fail(env, err)
	}
	defer client.Close()
	if err := do(ctx, client); err != nil {
		return fail(env, err)
	}
	return 0
}

func bindAutomationList(set *flag.FlagSet) handler {
	asJSON := set.Bool("json", false, "print the automations as JSON")
	return func(env Env, args []string) int {
		if set.Parse(args) != nil || set.NArg() != 0 {
			_, _ = fmt.Fprintln(env.Stderr, "usage: muxsy automation list [--json]")
			return 2
		}
		return withClient(env, time.Minute, func(ctx context.Context, client *apiclient.Client) error {
			list, err := client.AutomationList(ctx, api.AutomationListParams{})
			if err != nil {
				return err
			}
			warn(env, list.Warnings)
			if *asJSON {
				printJSON(env, list)
				return nil
			}
			for _, automation := range list.Automations {
				_, _ = fmt.Fprintln(env.Stdout, describeAutomation(automation))
			}
			return nil
		})
	}
}

// describeAutomation is one line: address, trigger, what it does, and where
// it stands.
func describeAutomation(automation api.Automation) string {
	fields := []string{automation.Address, present.Trigger(automation)}
	if does := present.Does(automation); does != "" {
		fields = append(fields, does)
	}
	if automation.Revision != "" {
		fields = append(fields, "revision "+automation.Revision)
	}
	if automation.TimeZone != "" {
		fields = append(fields, "zone "+automation.TimeZone)
	}
	if automation.Expect != "" {
		fields = append(fields, "expect "+strconv.Quote(automation.Expect))
	}
	for _, note := range automation.SetupNotes {
		fields = append(fields, present.Line(note))
	}
	if t := automation.Target; t != nil && t.Dir != "" {
		fields = append(fields, "launch in "+strconv.Quote(t.Dir))
		if t.Kind != "" {
			fields = append(fields, "kind "+present.Line(t.Kind))
		}
		if t.Model != "" {
			fields = append(fields, "model "+present.Line(t.Model))
		}
	}
	if automation.Creator.Kind == "agent" {
		fields = append(fields, "added by agent "+automation.Creator.Agent)
	}
	switch {
	case automation.Pause != "":
		fields = append(fields, "paused ("+string(automation.Pause)+")")
	case !automation.NextDue.IsZero():
		fields = append(fields, "next "+automation.NextDue.Format("Mon 15:04 -07:00"))
	}
	if last := automation.LastRun; last != nil && last.Outcome != "" {
		fields = append(fields, "last "+present.ProgramOutcome(last.Outcome)+" "+last.Started.Local().Format("Mon 15:04"))
	}
	return strings.Join(fields, "\t")
}

func bindAutomationAdd(set *flag.FlagSet) handler {
	expect := set.String("expect", "", "expected result; local worker prompts request a report")
	name := set.String("name", "", "the automation's name, unique on its host")
	on := set.String("host", "", "the host that runs it; this one by default")
	every := set.String("every", "", "run every DURATION, such as 30m")
	daily := set.String("daily", "", "run daily at HH:MM, in the host's zone")
	weekdays := set.String("weekdays", "", "with --daily, only on these days, such as mon,tue")
	at := set.String("at", "", `run once at "YYYY-MM-DD HH:MM"`)
	event := set.String("on", "", "run on this event of the host's agents")
	fromSession := set.String("from-session", "", "with --on, only for agents in this session")
	fromKind := set.String("from-kind", "", "with --on, only for agents of this kind")
	outcome := set.String("outcome", "", "with --on agent.settled, only for turns that ended so: ok, aborted or errored")
	run := set.String("run", "", "the program: a Lua file, or - for standard input")
	session := set.String("session", "", "prompt the agent of this session, started from the recipe when gone")
	newSession := set.String("new", "", "prompt a new session per run, named from this template")
	dir := set.String("dir", "", "the recipe's directory, on the owning host")
	kind := set.String("kind", "", "the recipe's agent kind; the host's default otherwise")
	worktree := set.String("worktree", "", "the recipe's worktree line template, such as chore/deps-{date}")
	profile := set.String("profile", "", "the recipe worktree's profile")
	continued := set.Bool("continue-conversation", false, "with --session, keep one agent across runs, resumed when it has stopped")
	model, effort := addTuningFlags(set)
	missed := set.String("missed", "", "what an occurrence missed while the host was down does: skip or once")
	limit := set.Int("cap", 0, "runs allowed in an hour before it pauses")
	timeout := set.String("timeout", "", "how long one run may take, such as 60s")
	closeAfter := set.String("close-after", "", "close each session a run creates once its agent has finished successfully and stayed idle this long, such as 10m; kept open otherwise")
	asJSON := set.Bool("json", false, "print the automation as JSON")
	return func(env Env, args []string) int {
		if set.Parse(args) != nil || *name == "" {
			_, _ = fmt.Fprintln(env.Stderr, automationAddUsage)
			return 2
		}
		spec := api.AutomationSpec{Name: *name, Expect: *expect, Missed: *missed, Cap: *limit, Timeout: *timeout, CloseAfter: *closeAfter}
		if *every != "" || *daily != "" || *at != "" || *weekdays != "" {
			spec.Schedule = &api.ScheduleSpec{Every: *every, Daily: *daily, At: *at}
			if *weekdays != "" {
				spec.Schedule.Weekdays = strings.Split(*weekdays, ",")
			}
		}
		if *event != "" || *fromSession != "" || *fromKind != "" || *outcome != "" {
			spec.Event = &api.EventSpec{On: *event, Session: *fromSession, Kind: *fromKind, Outcome: *outcome}
		}
		target := api.AutomationTarget{Session: *session, New: *newSession, Dir: *dir, Kind: *kind, Worktree: *worktree, Profile: *profile, AgentTuning: api.AgentTuning{Model: *model, Effort: *effort}, ContinueConversation: *continued}
		if target != (api.AutomationTarget{}) {
			spec.Target = &target
		}
		var err error
		switch {
		case *run != "" && set.NArg() > 0:
			_, _ = fmt.Fprintln(env.Stderr, "a program and a prompt cannot both be given")
			return 2
		case *run != "":
			spec.Run, err = programText(env, *run)
		default:
			spec.Prompt, err = messageText(env, set.Args())
		}
		if err != nil {
			return fail(env, err)
		}
		return withClient(env, connectTimeout+callTimeout, func(ctx context.Context, client *apiclient.Client) error {
			added, err := client.AutomationAdd(ctx, api.AutomationAddParams{Host: *on, Automation: spec})
			if err != nil {
				return err
			}
			if *asJSON {
				printJSON(env, added)
				return nil
			}
			_, _ = fmt.Fprintln(env.Stdout, "added "+describeAutomation(added))
			return nil
		})
	}
}

// callTimeout bounds one call that does not wait on anything slow.
const callTimeout = 30 * time.Second

// maxProgram bounds a program's source.
const maxProgram = 64 << 10

// programText is a program read from a file, or "-" for standard input.
func programText(env Env, path string) (string, error) {
	var source io.Reader
	if path == "-" {
		if env.Stdin == nil {
			return "", errors.New("no standard input to read the program from")
		}
		source = env.Stdin
	} else {
		file, err := os.Open(path)
		if err != nil {
			return "", err
		}
		defer file.Close()
		source = file
	}
	read, err := io.ReadAll(io.LimitReader(source, maxProgram+1))
	if err != nil {
		return "", err
	}
	if len(read) > maxProgram {
		return "", fmt.Errorf("the program is over %d bytes", maxProgram)
	}
	return string(read), nil
}

func bindAutomationVerb(verb string) func(*flag.FlagSet) handler {
	return func(set *flag.FlagSet) handler {
		asJSON := set.Bool("json", false, "print the result as JSON")
		return func(env Env, args []string) int {
			if set.Parse(args) != nil || set.NArg() != 1 {
				_, _ = fmt.Fprintf(env.Stderr, "usage: muxsy automation %s [--json] [HOST/]NAME\n", verb)
				return 2
			}
			address := set.Arg(0)
			return withClient(env, connectTimeout+callTimeout, func(ctx context.Context, client *apiclient.Client) error {
				var answer any
				var line string
				switch verb {
				case "remove":
					if err := client.AutomationRemove(ctx, api.AutomationParams{Automation: address}); err != nil {
						return err
					}
					answer, line = struct{}{}, "removed "+address
				case "pause", "resume":
					changed, err := client.AutomationSet(ctx, api.AutomationSetParams{Automation: address, Paused: verb == "pause"})
					if err != nil {
						return err
					}
					answer, line = changed, describeAutomation(changed)
				case "run":
					run, err := client.AutomationRun(ctx, api.AutomationParams{Automation: address})
					if err != nil {
						return err
					}
					answer, line = run, describeRun(run)
				}
				if *asJSON {
					printJSON(env, answer)
				} else {
					_, _ = fmt.Fprintln(env.Stdout, line)
				}
				return nil
			})
		}
	}
}

func bindAutomationRuns(set *flag.FlagSet) handler {
	view := set.String("view", "", "recent occurrences (default) or work, excluding idle polls")
	limit := set.Int("limit", 0, "show only the latest N runs")
	asJSON := set.Bool("json", false, "print the runs as JSON")
	return func(env Env, args []string) int {
		if set.Parse(args) != nil || set.NArg() != 1 {
			_, _ = fmt.Fprintln(env.Stderr, "usage: muxsy automation runs [--view recent|work] [--limit N] [--json] [HOST/]NAME")
			return 2
		}
		return withClient(env, connectTimeout+callTimeout, func(ctx context.Context, client *apiclient.Client) error {
			runs, err := client.AutomationRuns(ctx, api.AutomationRunsParams{Automation: set.Arg(0), View: *view, Limit: *limit})
			if err != nil {
				return err
			}
			if *asJSON {
				printJSON(env, runs)
				return nil
			}
			if runs.WorkOverflow {
				_, _ = fmt.Fprintln(env.Stderr, "Some unresolved work exceeded the retention limit.")
			}
			for _, run := range runs.Runs {
				_, _ = fmt.Fprintln(env.Stdout, describeRun(run))
				for _, call := range run.Calls {
					_, _ = fmt.Fprintln(env.Stdout, "  "+describeCall(call))
				}
			}
			return nil
		})
	}
}

// describeRun is one line: the run, when and how it went.
func describeRun(run api.AutomationRun) string {
	outcome := present.ProgramOutcome(run.Outcome)
	line := fmt.Sprintf("%s\t%s\t%s\t%s", run.ID, run.Started.Local().Format("Mon 15:04:05"), run.Trigger, outcome)
	if run.Reason != "" {
		line += ": " + run.Reason
	}
	if run.Revision != "" {
		line += " · " + run.Revision
	}
	if run.Expect != "" {
		line += " · expected " + strconv.Quote(run.Expect)
	}
	if run.AgentWork != nil {
		line += "\t" + present.AgentWork(run.AgentWork)
	}
	return line
}

func describeCall(call api.AutomationCall) string {
	line := call.Fn
	if call.Target != "" {
		line += " " + call.Target
	}
	switch {
	case call.Error != "":
		line += ": " + call.Error
	case call.Send != "":
		line += " (send " + call.Send + ")"
	case call.Exit != nil:
		line += fmt.Sprintf(" (exit %d)", *call.Exit)
	}
	if status := present.CallWork(call); status != "" {
		line += " · " + present.Printable(status)
	}
	return line
}
