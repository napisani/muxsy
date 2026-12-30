package daemon

import (
	"context"
	"fmt"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/automations"
	"github.com/napisani/muxsy/internal/automations/program"
	"github.com/napisani/muxsy/internal/command"
	"github.com/napisani/muxsy/internal/hook"
	"github.com/napisani/muxsy/internal/host"
)

// programFunctions are the muxsy functions of one run of automation, done
// through the daemon's own methods so other hosts are reached as any client
// reaches them.
type programFunctions struct {
	s *Server
	r running
}

func (f programFunctions) Prompt(ctx context.Context, session, text string) (string, error) {
	return f.s.automationPrompt(ctx, f.r, session, text)
}

func (f programFunctions) Spawn(ctx context.Context, on host.Name, recipe automations.Recipe, name, text string) (string, error) {
	if peer, err := f.s.resolve(on); err != nil {
		return "", err
	} else if peer != "" {
		spawned, err := callRoute[api.Spawned](f.s, ctx, api.MethodSpawn, api.SpawnParams{
			Host: string(peer), Kind: recipe.Kind, AgentTuning: wireTuning(recipe.Tuning),
			Name: name, Dir: recipe.Dir, Prompt: f.s.fromCreator(f.r, peer, "", text), Unique: true,
			Worktree: worktreeOf(recipe, f.r.values),
		})
		return f.s.queued(f.r, spawned.Send), err
	}
	return f.s.spawnRecipe(ctx, f.r, recipe, name, "", text)
}

// Runner runs commands on this host only: an automation acts on another
// host by prompting or spawning an agent there.
func (f programFunctions) Runner(on host.Name) (command.Runner, error) {
	if peer, err := f.s.resolve(on); err != nil || peer != "" || f.s.deps.Commands == nil {
		return nil, fmt.Errorf("commands run on %s only, the host that owns the automation", f.s.deps.Self)
	}
	return f.s.deps.Commands, nil
}

func (f programFunctions) Alert(ctx context.Context, session, text string) error {
	_, err := callRoute[struct{}](f.s, ctx, api.MethodSessionSet, api.SessionSetParams{Session: session, Setting: api.SettingAlert, Value: text})
	return err
}

func (f programFunctions) Sessions(_ context.Context, on host.Name) ([]hook.Value, error) {
	list, err := f.listed(on)
	if err != nil {
		return nil, err
	}
	sessions := []hook.Value{}
	for _, session := range list.All {
		if !session.Hidden && f.on(on, session.Host) {
			sessions = append(sessions, hook.Table{
				"host": f.hostName(session.Host), "name": session.Name, "category": session.Category, "alert": session.Alert,
			})
		}
	}
	return sessions, nil
}

func (f programFunctions) Agents(_ context.Context, on host.Name) ([]hook.Value, error) {
	list, err := f.listed(on)
	if err != nil {
		return nil, err
	}
	sessionOf := make(map[string]string)
	for _, session := range list.All {
		for _, window := range session.Windows {
			for _, pane := range window.Panes {
				sessionOf[session.Host+"\x00"+pane.ID] = session.Name
			}
		}
	}
	listed := []hook.Value{}
	for _, agent := range list.Agents {
		where := agent.Host
		if where == "" {
			where = string(host.Local)
		}
		if !f.on(on, where) {
			continue
		}
		id := agent.ID
		if where != string(host.Local) {
			id = qualify(host.Name(where), id)
		}
		listed = append(listed, hook.Table{
			"id": id, "host": f.hostName(where), "kind": agent.Kind, "session": sessionOf[where+"\x00"+agent.Pane],
			"pane": agent.Pane, "state": string(agent.State), "outcome": string(agent.Outcome),
		})
	}
	return listed, nil
}

func (f programFunctions) LastReply(ctx context.Context, agent string) (string, error) {
	read, err := callRoute[api.ReadResult](f.s, ctx, api.MethodRead, api.ReadParams{Agent: agent, LastReply: true})
	return read.Reply, err
}

// listed is every host's sessions, once on names a host this daemon knows.
func (f programFunctions) listed(on host.Name) (api.SessionList, error) {
	if _, err := f.s.resolve(on); err != nil {
		return api.SessionList{}, err
	}
	return f.s.listSessions()
}

// on reports whether a row of where belongs to the host a read asked for;
// none asks for all.
func (f programFunctions) on(asked host.Name, where string) bool {
	return asked == "" || f.hostName(string(asked)) == f.hostName(where)
}

// hostName names this host by its name, not "local", as a program sees it.
func (f programFunctions) hostName(name string) string {
	if name == "" || host.Name(name) == host.Local {
		return string(f.s.deps.Self)
	}
	return name
}

// runProgram runs a program automation's run.
func (s *Server) runProgram(ctx context.Context, r running, occurrence automations.Occurrence) (automations.Outcome, string, []automations.Call) {
	if r.automation.Program.Plugin != "" {
		return s.runPluginSchedule(ctx, r.automation.Program, occurrence)
	}
	var config program.Config
	if s.deps.AutomationFunctions != nil {
		config = s.deps.AutomationFunctions
	}
	paused := func() bool { return s.automations.engine.Paused(r.automation.Name) }
	result := program.Run(ctx, r.automation, occurrence, programFunctions{s: s, r: r}, config, paused)
	return result.Outcome, result.Reason, result.Calls
}
