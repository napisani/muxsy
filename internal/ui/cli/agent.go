package cli

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/x/ansi"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/api/apiclient"
	"github.com/napisani/muxsy/internal/ui/present"
)

// The exit codes of `muxsy agent wait`, one per answer, so a script can branch on
// them; 1 is an error and 2 bad usage, as for every command.
const (
	exitTimedOut   = 3
	exitNeedsInput = 4
	exitExited     = 5
)

// maxMessage is the longest message send takes, well inside one RPC message.
const maxMessage = api.MaxMessageBytes / 2

// orchestrateTimeout bounds one call to the daemon from these commands.
const orchestrateTimeout = 30 * time.Second

// labelFlag collects repeated KEY=VALUE options into labels.
type labelFlag map[string]string

func (l labelFlag) String() string { return formatLabels(l) }

func (l labelFlag) Set(value string) error {
	key, label, ok := strings.Cut(value, "=")
	if !ok || key == "" {
		return fmt.Errorf("a label is KEY=VALUE, not %q", value)
	}
	l[key] = label
	return nil
}

// addLabelFlag adds a repeatable --label KEY=VALUE.
func addLabelFlag(set *flag.FlagSet, usage string) labelFlag {
	labels := labelFlag{}
	set.Var(labels, "label", usage)
	return labels
}

// formatLabels is labels as KEY=VALUE pairs in key order, joined by commas.
func formatLabels(labels map[string]string) string {
	pairs := make([]string, 0, len(labels))
	for _, key := range slices.Sorted(maps.Keys(labels)) {
		pairs = append(pairs, key+"="+labels[key])
	}
	return strings.Join(pairs, ",")
}

// formatInitiator is who started an agent, as its id, else its kind.
func formatInitiator(initiator *api.Initiator) string {
	if initiator == nil {
		return ""
	}
	return cmp.Or(initiator.ID, initiator.Kind)
}

// bindAgentList lists the coding agents the daemon knows: one line each, or
// the daemon's records with --json, keeping only those --label and
// --initiator name.
func bindAgentList(set *flag.FlagSet) handler {
	asJSON := set.Bool("json", false, "print the agents as JSON")
	labels := addLabelFlag(set, "keep only agents with this `KEY=VALUE` label; repeat to require several")
	initiator := set.String("initiator", "", "keep only agents this `ID` started: an agent's identity such as g4, an automation such as mac/nightly, or person")
	return func(env Env, args []string) int {
		if set.Parse(args) != nil || set.NArg() != 0 {
			_, _ = fmt.Fprintln(env.Stderr, "usage: muxsy agent list [--label KEY=VALUE]... [--initiator ID] [--json]")
			return 2
		}
		ctx, cancel := context.WithTimeout(context.Background(), connectTimeout)
		defer cancel()
		client, err := env.Connect(ctx)
		var list api.SessionList
		if err == nil {
			defer func() { _ = client.Close() }()
			list, err = client.ListSessions(ctx)
		}
		if err != nil {
			return fail(env, err)
		}
		selector := api.Selector{Labels: labels, Initiator: *initiator}
		if !selector.Empty() {
			list.Agents = present.Selected(list.Agents, selector)
		}
		if *asJSON {
			_ = json.NewEncoder(env.Stdout).Encode(append([]api.Agent{}, list.Agents...))
			return 0
		}
		for _, line := range formatAgentRows(list) {
			_, _ = fmt.Fprintln(env.Stdout, line)
		}
		return 0
	}
}

// formatAgentRows is one tab-separated line per agent: its id, kind, the
// session showing its pane, the pane, its state, where the state came from,
// the durable agent it is a run of, who started it, labels, model and effort.
// Another host's agent and session are named with that host.
func formatAgentRows(list api.SessionList) []string {
	placement := present.Place(list.All)
	lines := make([]string, 0, len(list.Agents))
	for _, agent := range list.Agents {
		state := string(agent.State)
		if agent.Outcome != "" {
			state += "/" + string(agent.Outcome)
		}
		if agent.Restored {
			state += " (restored)"
		}
		var session string
		if shown := placement.SessionOf(agent); shown != nil {
			session = present.Qualified(shown.Host, shown.Name)
		}
		id := present.Qualified(present.AgentHost(agent), agent.ID)
		var identity string
		if agent.Identity != "" {
			identity = present.Qualified(present.AgentHost(agent), agent.Identity)
		}
		fields := []string{
			id, agent.Kind, session, agent.Pane, state, agent.Source, identity,
			present.Printable(formatInitiator(agent.Initiator)), present.Printable(formatLabels(agent.Labels)),
			present.Line(agent.Model), present.Line(agent.Effort),
		}
		if activity := present.Activity(agent, time.Now()); activity != "" {
			fields = append(fields, activity)
		}
		if details := present.Resources(agent.Resources, time.Now()); details != "" {
			fields = append(fields, details)
		}
		lines = append(lines, strings.Join(fields, "\t"))
	}
	return lines
}

// runSend queues a message for an agent: `muxsy agent send AGENT TEXT`,
// where TEXT "-" is read from stdin. It prints the send's id and state.
func bindSend(set *flag.FlagSet) handler {
	asJSON := set.Bool("json", false, "print the send as JSON")
	wake := set.Bool("wake", false, "when AGENT is a stopped identity such as g3, resume it with this message as its first prompt")
	return func(env Env, args []string) int {
		if set.Parse(args) != nil || set.NArg() < 2 {
			_, _ = fmt.Fprintln(env.Stderr, "usage: muxsy agent send [--wake] [--json] AGENT TEXT|-")
			return 2
		}
		text, err := messageText(env, set.Args()[1:])
		if err != nil {
			return fail(env, err)
		}
		timeout := orchestrateTimeout
		if *wake {
			timeout = api.WorktreeTimeout
		}
		ctx, cancel := context.WithTimeout(context.Background(), timeout)
		defer cancel()
		client, err := env.Connect(ctx)
		if err != nil {
			return fail(env, err)
		}
		defer client.Close()
		sent, err := client.Send(ctx, api.SendParams{Agent: set.Arg(0), Text: text, Wake: *wake})
		if err != nil {
			return fail(env, err)
		}
		if *asJSON {
			printJSON(env, sent)
			return 0
		}
		_, _ = fmt.Fprintln(env.Stdout, describeSend(sent))
		return 0
	}
}

// messageText is a message given as arguments, or "-" for stdin.
func messageText(env Env, args []string) (string, error) {
	text := strings.Join(args, " ")
	if text != "-" {
		return text, nil
	}
	if env.Stdin == nil {
		return "", errors.New("no standard input to read the message from")
	}
	read, err := io.ReadAll(io.LimitReader(env.Stdin, maxMessage+1))
	if err != nil {
		return "", err
	}
	if len(read) > maxMessage {
		return "", fmt.Errorf("the message is over %d bytes", maxMessage)
	}
	return string(read), nil
}

func describeSend(sent api.Send) string {
	line := sent.ID + " " + sent.State
	if sent.Reason != "" {
		line += ": " + sent.Reason
	}
	return line
}

// bindQueue lists what an agent has yet to take, oldest first.
func bindQueue(set *flag.FlagSet) handler {
	asJSON := set.Bool("json", false, "print the queue as JSON")
	return func(env Env, args []string) int {
		if set.Parse(args) != nil || set.NArg() != 1 {
			_, _ = fmt.Fprintln(env.Stderr, "usage: muxsy agent queue [--json] AGENT")
			return 2
		}
		return withClient(env, orchestrateTimeout, func(ctx context.Context, client *apiclient.Client) error {
			queue, err := client.Queue(ctx, api.QueueParams{Agent: set.Arg(0)})
			if err != nil {
				return err
			}
			if *asJSON {
				printJSON(env, queue)
				return nil
			}
			for _, send := range queue.Sends {
				text, _, _ := strings.Cut(strings.TrimSpace(send.Message), "\n")
				status := describeSend(send)
				if send.State == api.SendQueued || send.State == api.SendHeld {
					status += " for " + present.Elapsed(send.Created, time.Now())
				}
				_, _ = fmt.Fprintf(env.Stdout, "%s  %s  %s\n", status, sentBy(send), text)
			}
			return nil
		})
	}
}

// sentBy names who queued a message, and through what.
func sentBy(send api.Send) string {
	switch {
	case send.From != "":
		return "from " + send.From
	case send.Automation != "":
		return "from automation " + send.Automation
	case send.Via != "":
		return "from you, in " + send.Via
	}
	return "from you"
}

// bindUnsend takes a message off its agent's queue before it is typed.
func bindUnsend(set *flag.FlagSet) handler {
	return func(env Env, args []string) int {
		if set.Parse(args) != nil || set.NArg() != 1 {
			_, _ = fmt.Fprintln(env.Stderr, "usage: muxsy agent unsend SEND")
			return 2
		}
		return withClient(env, orchestrateTimeout, func(ctx context.Context, client *apiclient.Client) error {
			send, err := client.Unsend(ctx, api.UnsendParams{Send: set.Arg(0)})
			if err != nil {
				return err
			}
			if send.State == api.SendIndeterminate {
				_, _ = fmt.Fprintf(env.Stdout, "dismissed %s: it may have reached the agent, so it is not typed again\n", send.ID)
				return nil
			}
			_, _ = fmt.Fprintln(env.Stdout, describeSend(send))
			return nil
		})
	}
}

// runWait waits for the turn a send started, or an agent's turn by its own
// id: `muxsy agent wait SEND` or `muxsy agent wait --turn TURN AGENT`. With
// --timeout 0 it answers at once, saying where a send that has not gone
// stands. The daemon keeps the wait, so it survives the daemon restarting.
func bindWait(set *flag.FlagSet) handler {
	turn := set.String("turn", "", "wait for this turn of AGENT, by the agent's own turn id")
	timeout := set.Duration("timeout", 10*time.Minute, "give up after this long")
	asJSON := set.Bool("json", false, "print the answer as JSON")
	return func(env Env, args []string) int {
		if set.Parse(args) != nil || set.NArg() != 1 {
			_, _ = fmt.Fprintln(env.Stderr, "usage: muxsy agent wait [--timeout DURATION] [--json] SEND | --turn TURN AGENT")
			return 2
		}
		seconds := timeout.Seconds()
		params := api.WaitParams{TimeoutSeconds: &seconds}
		if *turn != "" {
			params.Agent, params.Turn = set.Arg(0), *turn
		} else {
			params.Send = set.Arg(0)
		}
		result, err := waitThrough(env, params, *timeout)
		if err != nil {
			return fail(env, err)
		}
		if *asJSON {
			printJSON(env, result)
		} else {
			_, _ = fmt.Fprintln(env.Stdout, describeWait(result))
		}
		switch result.Result {
		case api.WaitReached:
			return 0
		case api.WaitTimedOut:
			return exitTimedOut
		case api.WaitNeedsInput:
			return exitNeedsInput
		case api.WaitExited:
			return exitExited
		}
		return 1
	}
}

// describeWait is the answer, and while a send has not gone, its state and
// why: "timed_out: held (a draft is in the composer)".
func describeWait(result api.WaitResult) string {
	line := result.Result
	if result.Result == api.WaitTimedOut && result.State != "" {
		line += ": " + result.State
		if result.Reason != "" {
			line += " (" + result.Reason + ")"
		}
	}
	return line
}

// reconnectPause spaces attempts to reach a daemon that went away mid-wait.
const reconnectPause = time.Second

// waitThrough calls the wait again while it is pending, and after a lost
// connection, until it answers. Its own deadline, a minute past the wait's,
// covers a daemon that never comes back.
func waitThrough(env Env, params api.WaitParams, timeout time.Duration) (api.WaitResult, error) {
	deadline := time.Now().Add(timeout + time.Minute)
	var client *apiclient.Client
	defer func() {
		if client != nil {
			_ = client.Close()
		}
	}()
	var lastErr error
	for time.Now().Before(deadline) {
		if client == nil {
			ctx, cancel := context.WithTimeout(context.Background(), connectTimeout)
			connected, err := env.Connect(ctx)
			cancel()
			if err != nil {
				lastErr = err
				time.Sleep(reconnectPause)
				continue
			}
			client = connected
		}
		ctx, cancel := context.WithTimeout(context.Background(), orchestrateTimeout+15*time.Second)
		result, err := client.Wait(ctx, params)
		cancel()
		var rpcErr *api.Error
		switch {
		case errors.As(err, &rpcErr):
			return api.WaitResult{}, err
		case err != nil:
			lastErr = err
			_ = client.Close()
			client = nil
			time.Sleep(reconnectPause)
			continue
		case result.Result == api.WaitPending:
			params = api.WaitParams{WaitID: result.WaitID}
			continue
		}
		return result, nil
	}
	return api.WaitResult{}, fmt.Errorf("the daemon stopped answering the wait: %w", lastErr)
}

// runRead prints an agent's screen, or with --last-reply its latest answer:
// `muxsy agent read [--lines N] [--last-reply] AGENT`.
func bindRead(set *flag.FlagSet) handler {
	lines := set.Int("lines", 0, "also print this much scrollback")
	reply := set.Bool("last-reply", false, "print the agent's latest answer from its session file")
	asJSON := set.Bool("json", false, "print the result as JSON")
	return func(env Env, args []string) int {
		if set.Parse(args) != nil || set.NArg() != 1 {
			_, _ = fmt.Fprintln(env.Stderr, "usage: muxsy agent read [--lines N] [--last-reply] [--json] AGENT")
			return 2
		}
		ctx, cancel := context.WithTimeout(context.Background(), orchestrateTimeout)
		defer cancel()
		client, err := env.Connect(ctx)
		if err != nil {
			return fail(env, err)
		}
		defer client.Close()
		result, err := client.Read(ctx, api.ReadParams{Agent: set.Arg(0), Lines: *lines, LastReply: *reply})
		if err != nil {
			return fail(env, err)
		}
		switch {
		case *asJSON:
			printJSON(env, result)
		case *reply:
			// An agent's own text could carry escapes meant for this terminal.
			_, _ = fmt.Fprintln(env.Stdout, present.Printable(result.Reply))
		default:
			_, _ = fmt.Fprint(env.Stdout, result.Screen)
			// On stderr, so the screen on stdout stays the screen alone.
			_, _ = fmt.Fprintln(env.Stderr, "screen "+result.ScreenHash)
		}
		return 0
	}
}

// runInput answers a waiting agent by pressing keys, or typing text, in its
// pane: `muxsy agent input --screen HASH AGENT KEY...` or `--text TEXT`.
// HASH is the screen agent read printed, which must still be on screen. It
// prints the screen the input left, and its hash on stderr for the next.
func bindInput(set *flag.FlagSet) handler {
	screen := set.String("screen", "", "the hash agent read printed for the screen you saw")
	text := set.String("text", "", "type this text rather than pressing keys")
	asJSON := set.Bool("json", false, "print the result as JSON")
	return func(env Env, args []string) int {
		if set.Parse(args) != nil || set.NArg() < 1 || *screen == "" || (set.NArg() > 1) == (*text != "") {
			_, _ = fmt.Fprintln(env.Stderr, "usage: muxsy agent input --screen HASH [--json] AGENT KEY... | --text TEXT AGENT")
			_, _ = fmt.Fprintln(env.Stderr, "keys: "+strings.Join(api.InputKeys, " ")+", or single characters")
			return 2
		}
		ctx, cancel := context.WithTimeout(context.Background(), orchestrateTimeout)
		defer cancel()
		client, err := env.Connect(ctx)
		if err != nil {
			return fail(env, err)
		}
		defer client.Close()
		result, err := client.Input(ctx, api.InputParams{Agent: set.Arg(0), ScreenHash: *screen, Keys: set.Args()[1:], Text: *text})
		if now, changed := api.ScreenNow(err); changed {
			printScreen(env, now)
			return fail(env, err)
		}
		if err != nil {
			return fail(env, err)
		}
		if *asJSON {
			printJSON(env, result)
			return 0
		}
		printScreen(env, result)
		if !result.Changed {
			_, _ = fmt.Fprintln(env.Stderr, "the screen did not change")
		}
		return 0
	}
}

// printScreen prints an input's screen without its colors, which an agent
// could fill with escapes meant for this terminal, and its hash on stderr.
func printScreen(env Env, result api.InputResult) {
	_, _ = fmt.Fprintln(env.Stdout, strings.TrimRight(present.Printable(ansi.Strip(result.Screen)), "\n "))
	_, _ = fmt.Fprintln(env.Stderr, "screen "+result.ScreenHash)
}

// runLog prints what agents did through muxsy, from the audit log:
// `muxsy agent log [--agent ID] [--action NAME] [--since DURATION] [--limit N]`.
func bindLog(set *flag.FlagSet) handler {
	agent := set.String("agent", "", "only this agent's actions")
	action := set.String("action", "", "only this action, such as agent.send, or a prefix such as session")
	since := set.Duration("since", 0, "only actions this recent")
	limit := set.Int("limit", 50, "at most this many, the newest")
	asJSON := set.Bool("json", false, "print the entries as JSON")
	return func(env Env, args []string) int {
		if set.Parse(args) != nil || set.NArg() != 0 {
			_, _ = fmt.Fprintln(env.Stderr, "usage: muxsy agent log [--agent ID] [--action NAME] [--since DURATION] [--limit N] [--json]")
			return 2
		}
		filter := api.AuditFilter{Agent: *agent, Action: *action, Limit: *limit}
		if *since > 0 {
			filter.Since = time.Now().Add(-*since)
		}
		ctx, cancel := context.WithTimeout(context.Background(), orchestrateTimeout)
		defer cancel()
		client, err := env.Connect(ctx)
		if err != nil {
			return fail(env, err)
		}
		defer client.Close()
		entries, err := client.AuditQuery(ctx, filter)
		if err != nil {
			return fail(env, err)
		}
		if *asJSON {
			printJSON(env, entries)
			return 0
		}
		for _, entry := range entries {
			_, _ = fmt.Fprintln(env.Stdout, describeEntry(entry))
		}
		return 0
	}
}

// describeEntry is an audit entry on one line. Its detail is an agent's
// text, which could carry escapes meant for this terminal.
func describeEntry(entry api.AuditEntry) string {
	who := entry.Agent + " (" + entry.Kind + ")"
	if entry.Agent == "" {
		who = "a person"
		if entry.Action == api.AuditFeedbackAgent || entry.Action == api.AuditToolIntent {
			who = "an agent"
		}
	}
	line := fmt.Sprintf("%s %s %s", entry.Time.Local().Format("2006-01-02 15:04:05"), who, entry.Action)
	if entry.Target != "" {
		line += " " + entry.Target
	}
	if entry.Detail != "" {
		line += ": " + strings.Join(strings.Fields(present.Printable(entry.Detail)), " ")
	}
	if entry.Error != "" {
		line += " [failed: " + entry.Error + "]"
	}
	return line
}

// runModels lists the models an agent kind can start on, one a line with
// the efforts it takes: `muxsy agent models [--host HOST] [--json] KIND`.
func bindModels(set *flag.FlagSet) handler {
	on := hostFlag(set)
	asJSON := set.Bool("json", false, "print the models as JSON")
	return func(env Env, args []string) int {
		if set.Parse(args) != nil || set.NArg() != 1 {
			_, _ = fmt.Fprintln(env.Stderr, "usage: muxsy agent models [--host HOST] [--json] KIND")
			return 2
		}
		return withClient(env, time.Minute, func(ctx context.Context, client *apiclient.Client) error {
			models, err := client.AgentModels(ctx, api.AgentModelsParams{Host: *on, Kind: set.Arg(0)})
			if err != nil {
				return err
			}
			if *asJSON {
				printJSON(env, models)
				return nil
			}
			for _, model := range models.Models {
				line := present.Line(model.ID)
				if len(model.Efforts) > 0 {
					line += "\t" + present.Line(strings.Join(model.Efforts, ","))
				}
				_, _ = fmt.Fprintln(env.Stdout, line)
			}
			return nil
		})
	}
}

// addTuningFlags adds --model and --effort, which tune the agent a command
// starts.
func addTuningFlags(set *flag.FlagSet) (model, effort *string) {
	model = set.String("model", "", "the model the agent starts on, as its own --model takes it; init.lua's for its kind by default")
	effort = set.String("effort", "", "how hard it reasons, in the agent's own word: muxsy agent models lists each model's")
	return model, effort
}

// runSpawn starts an agent: `muxsy agent spawn [--name NAME | --in SESSION]
// [--dir DIR] [--worktree NAME [start flags]] KIND [PROMPT|-]`. It prints the
// agent's id and, with a prompt, the send that carries it once the agent is
// ready.
func bindSpawn(set *flag.FlagSet) handler {
	on := hostFlag(set)
	name := set.String("name", "", "name the new session")
	in := set.String("in", "", "start in a new window of this session instead")
	dir := set.String("dir", "", "start here, such as an existing worktree; the current directory by default, or another host's home")
	worktree := set.String("worktree", "", "start in a new worktree on this line, of the directory's repo")
	model, effort := addTuningFlags(set)
	start := addStartFlags(set)
	labels := addLabelFlag(set, "give the agent this `KEY=VALUE` label, which it keeps across runs; repeat for several. An agent that spawns another passes its own labels on")
	asJSON := set.Bool("json", false, "print what started as JSON")
	const spawnUsage = "usage: muxsy agent spawn [--host HOST] [--name NAME | --in SESSION] [--dir DIR] [--model MODEL] [--effort LEVEL] [--label KEY=VALUE]... [--worktree NAME [--base REV | --existing | --remote REMOTE | --review ID] [--profile P] [--open-if-exists] [--no-files] [--no-setup]] [--json] KIND [PROMPT|-]"
	return func(env Env, args []string) int {
		if set.Parse(args) != nil || set.NArg() < 1 || (*name != "" && *in != "") {
			_, _ = fmt.Fprintln(env.Stderr, spawnUsage)
			return 2
		}
		params := api.SpawnParams{Host: *on, Kind: set.Arg(0), AgentTuning: api.AgentTuning{Model: *model, Effort: *effort}, Name: *name, In: *in, Labels: labels}
		if *worktree != "" || *start.review != "" {
			create, err := start.create(*worktree)
			if err != nil {
				_, _ = fmt.Fprintln(env.Stderr, err)
				return 2
			}
			params.Worktree = &api.WorktreeTarget{Create: &create}
		}
		prompt, err := messageText(env, set.Args()[1:])
		if err != nil {
			return fail(env, err)
		}
		params.Prompt = prompt
		ctx, cancel := context.WithTimeout(context.Background(), api.WorktreeTimeout)
		defer cancel()
		client, err := env.Connect(ctx)
		if err != nil {
			return fail(env, err)
		}
		defer client.Close()
		target := *on
		if target == "" {
			if target, err = client.HostOf(ctx, *in); err != nil {
				return fail(env, err)
			}
		}
		// Another host's agent starts in its home directory unless --dir names one.
		params.Dir = *dir
		if target == "" {
			if params.Dir, err = directory("", *dir); err != nil {
				return fail(env, err)
			}
		}
		started, err := client.Spawn(ctx, params)
		warn(env, started.Warnings)
		if err != nil {
			return fail(env, err)
		}
		if *asJSON {
			printJSON(env, started)
			return 0
		}
		// The agent's host answers for the result, so its text is made safe to print.
		line := fmt.Sprintf("%s started in %s", present.Printable(started.Agent), present.Printable(started.Dir))
		if started.Send != "" {
			line += "; first prompt " + present.Printable(started.Send) + ", sent once it is ready"
		}
		_, _ = fmt.Fprintln(env.Stdout, line)
		return 0
	}
}

// bindStopped lists a host's agents that have no run: `muxsy agent stopped
// [--host HOST] [--label KEY=VALUE]... [--initiator ID] [--json]`.
func bindStopped(set *flag.FlagSet) handler {
	on := hostFlag(set)
	labels := addLabelFlag(set, "keep only agents with this `KEY=VALUE` label; repeat to require several")
	initiator := set.String("initiator", "", "keep only agents this `ID` started: an agent's identity such as g4, an automation such as mac/nightly, or person")
	asJSON := set.Bool("json", false, "print the agents as JSON")
	return func(env Env, args []string) int {
		if set.Parse(args) != nil || set.NArg() != 0 {
			_, _ = fmt.Fprintln(env.Stderr, "usage: muxsy agent stopped [--host HOST] [--label KEY=VALUE]... [--initiator ID] [--json]")
			return 2
		}
		params := api.StoppedParams{Host: *on}
		if selector := (api.Selector{Labels: labels, Initiator: *initiator}); !selector.Empty() {
			params.Select = &selector
		}
		ctx, cancel := context.WithTimeout(context.Background(), connectTimeout)
		defer cancel()
		client, err := env.Connect(ctx)
		if err != nil {
			return fail(env, err)
		}
		defer client.Close()
		stopped, err := client.Stopped(ctx, params)
		if err != nil {
			return fail(env, err)
		}
		if *asJSON {
			printJSON(env, stopped.Agents)
			return 0
		}
		for _, agent := range stopped.Agents {
			session := agent.SessionName
			if session != "" {
				session = present.Qualified(agent.Host, session)
			}
			fields := []string{
				present.Qualified(agent.Host, agent.ID), agent.Kind, session, agent.Dir, agent.Seen.Local().Format(time.DateTime),
				formatInitiator(agent.Initiator), formatLabels(agent.Labels),
			}
			for index, field := range fields {
				fields[index] = present.Printable(field)
			}
			_, _ = fmt.Fprintln(env.Stdout, strings.Join(fields, "\t"))
		}
		return 0
	}
}

// bindResume starts a stopped agent again on its conversation: `muxsy agent
// resume [--json] AGENT`, where AGENT is its durable id, such as g3.
func bindResume(set *flag.FlagSet) handler {
	model, effort := addTuningFlags(set)
	asJSON := set.Bool("json", false, "print what started as JSON")
	return func(env Env, args []string) int {
		if set.Parse(args) != nil || set.NArg() != 1 {
			_, _ = fmt.Fprintln(env.Stderr, "usage: muxsy agent resume [--json] AGENT")
			return 2
		}
		ctx, cancel := context.WithTimeout(context.Background(), api.WorktreeTimeout)
		defer cancel()
		client, err := env.Connect(ctx)
		if err != nil {
			return fail(env, err)
		}
		defer client.Close()
		started, err := client.Resume(ctx, api.ResumeParams{AgentTuning: api.AgentTuning{Model: *model, Effort: *effort}, Agent: set.Arg(0)})
		warn(env, started.Warnings)
		if err != nil {
			return fail(env, err)
		}
		if *asJSON {
			printJSON(env, started)
			return 0
		}
		where := present.Printable(started.SessionName)
		if where == "" {
			where = "its session"
		}
		_, _ = fmt.Fprintf(env.Stdout, "%s resumed as %s in %s\n", present.Printable(set.Arg(0)), present.Printable(started.Agent), where)
		return 0
	}
}

// runFork starts a new agent on a copy of an agent's conversation: `muxsy
// agent fork [--name NAME] [--here] AGENT [PROMPT|-]`. It goes in a new
// worktree branched from the agent's line, or with --here in a new session
// in the agent's own directory, on the agent's host either way.
func bindFork(set *flag.FlagSet) handler {
	model, effort := addTuningFlags(set)
	name := set.String("name", "", "name the new worktree and session, not an existing branch; the agent's session's with -fork, or the next free -N, by default")
	here := set.Bool("here", false, "start in a new session in the agent's own directory, not a new worktree")
	labels := addLabelFlag(set, "give the new agent this `KEY=VALUE` label; repeat for several")
	asJSON := set.Bool("json", false, "print what started as JSON")
	return func(env Env, args []string) int {
		if set.Parse(args) != nil || set.NArg() < 1 {
			_, _ = fmt.Fprintln(env.Stderr, "usage: muxsy agent fork [--name NAME] [--here] [--label KEY=VALUE]... [--json] AGENT [PROMPT|-]")
			return 2
		}
		prompt, err := messageText(env, set.Args()[1:])
		if err != nil {
			return fail(env, err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), api.WorktreeTimeout)
		defer cancel()
		client, err := env.Connect(ctx)
		if err != nil {
			return fail(env, err)
		}
		defer client.Close()
		started, err := client.Fork(ctx, api.ForkParams{AgentTuning: api.AgentTuning{Model: *model, Effort: *effort}, Agent: set.Arg(0), Name: *name, Here: *here, Prompt: prompt, Labels: labels})
		warn(env, started.Warnings)
		if err != nil {
			return fail(env, err)
		}
		if *asJSON {
			printJSON(env, started)
			return 0
		}
		// The agent's host answers for the result, so its text is made safe to print.
		line := fmt.Sprintf("%s forked from %s in %s", present.Printable(started.Agent), present.Printable(set.Arg(0)), present.Printable(started.Dir))
		if started.Send != "" {
			line += "; first prompt " + present.Printable(started.Send) + ", sent once it is ready"
		}
		_, _ = fmt.Fprintln(env.Stdout, line)
		return 0
	}
}
