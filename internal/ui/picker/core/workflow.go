package core

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/napisani/muxsy/api"
)

// Each method below starts one operation. Operations that change what is in
// flight or what is shown do that before returning; the Task does the rest.

const (
	// switchTimeout allows for opening a host window: ssh to the host and
	// its tmux client attaching.
	switchTimeout = 30 * time.Second
	// settingTimeout bounds a call that only stores a setting.
	settingTimeout = 10 * time.Second
)

// Switch starts session.switch to an Entry: its Session, showing its window
// on a window's row.
func (c *Core) Switch(entry Entry) Task {
	ref := entry.Session.Ref()
	window := entry.Key().Window
	c.operation = operation{kind: operationSwitching, ref: ref}
	return func() Event {
		err := c.switchTo(entry.Session, window)
		c.deps.Logger.Info("action.switch", "ref", ref.String(), "window", window, "err", errorText(err))
		return SwitchFinished{Ref: ref, Err: err}
	}
}

func (c *Core) switchTo(session api.Session, window string) error {
	ctx, cancel := context.WithTimeout(context.Background(), switchTimeout)
	defer cancel()
	return c.deps.Daemon.SwitchTo(ctx, session, window)
}

// Remove starts session.remove. It returns nil when target is already being
// removed.
func (c *Core) Remove(target api.Session) Task {
	ref := target.Ref()
	if _, already := c.removals[ref]; already {
		return nil
	}
	c.removals[ref] = struct{}{}
	task := c.batch.start(target, func() api.Removed {
		ctx, cancel := context.WithTimeout(context.Background(), api.LifecycleTimeout)
		defer cancel()
		return c.deps.Daemon.Remove(ctx, target)
	})
	return func() Event { return RemovalFinished{Outcome: task()} }
}

// OpenCreateForm opens the new-session form over every host, on host and its
// repo named project, and returns the Tasks listing each host's repos and
// agents, each on its own so a slow answer holds back only itself. An earlier
// form's results are then refused.
func (c *Core) OpenCreateForm(host, project string) []Task {
	hosts := append([]string{api.LocalHost}, c.RemoteHosts()...)
	form := NewCreateForm(hosts, host, project)
	c.form = &form
	c.skills = promptSkills{}
	c.placesLoad++
	load := c.placesLoad
	tasks := make([]Task, 0, 2*len(hosts))
	for _, on := range hosts {
		tasks = append(tasks, func() Event {
			ctx, cancel := context.WithTimeout(context.Background(), settingTimeout)
			defer cancel()
			choices := HostChoices{Host: on, ReposLoaded: true}
			repos, err := c.deps.Daemon.Repos(ctx, on)
			choices.Repos, choices.ReposProblem = repos, errorText(err)
			return ChoicesLoaded{Choices: choices, load: load}
		}, func() Event {
			ctx, cancel := context.WithTimeout(context.Background(), settingTimeout)
			defer cancel()
			choices := HostChoices{Host: on, AgentsLoaded: true}
			agents, err := c.deps.Daemon.Agents(ctx, on)
			choices.Agents, choices.AgentProblem = agents, errorText(err)
			return ChoicesLoaded{Choices: choices, load: load}
		})
	}
	return tasks
}

// formModels starts listing the models the open form's model field needs
// and nobody has asked for yet; nil when it needs none.
func (c *Core) formModels() Task {
	if c.form == nil {
		return nil
	}
	wanted, ok := c.form.WantsModels()
	if !ok {
		return nil
	}
	form := c.form.WithModels(wanted, ModelChoices{})
	c.form = &form
	load := c.placesLoad
	return func() Event {
		ctx, cancel := context.WithTimeout(context.Background(), modelsTimeout)
		defer cancel()
		models, err := c.deps.Daemon.Models(ctx, wanted.Host, wanted.Kind)
		return ModelsLoaded{For: wanted, Choices: ModelChoices{Loaded: true, Models: models.Models, Problem: errorText(err)}, load: load}
	}
}

// modelsTimeout allows for an agent listing its models when the host's
// list is stale, which takes a second or two.
const modelsTimeout = 30 * time.Second

// CreateForm is the open new-session form; false when none is open.
func (c *Core) CreateForm() (CreateForm, bool) {
	if c.form == nil {
		return CreateForm{}, false
	}
	return *c.form, true
}

// FormInput applies one key to the open form: action, or text typed when
// action is empty. Once the form asks nothing more it starts the create,
// returning its Task and request; an error is the form's refusal, to show.
// Any other change returns the Task loading what the form now needs, such
// as a newly chosen agent's models. Back on the list closes the form. Input
// waits while a create runs.
func (c *Core) FormInput(action Action, text string) (Task, CreateRequest, error) {
	if c.form == nil || c.Busy() {
		return nil, CreateRequest{}, nil
	}
	form := *c.form
	switch action {
	case "":
		form = form.Type(text)
	case FormCancel:
		c.form = nil
		return nil, CreateRequest{}, nil
	case FormNext:
		form = form.Next()
	case FormPrev:
		form = form.Prev()
	case FormChooseNext:
		form = form.Choose(1)
	case FormChoosePrev:
		form = form.Choose(-1)
	case FormBackspace:
		form = form.Backspace()
	case FormNewline:
		form = form.Newline()
	case FormSubmit:
		request, err := form.Request()
		if err != nil {
			return nil, CreateRequest{}, err
		}
		return c.Create(request), request, nil
	}
	c.form = &form
	return c.formModels(), CreateRequest{}, nil
}

// FormPaste adds pasted text to the new-Session form's focused text field
// and returns the Task loading what the form now needs, as FormInput does.
func (c *Core) FormPaste(text string) Task {
	if c.form == nil || c.Busy() {
		return nil
	}
	form := c.form.Paste(text)
	c.form = &form
	return c.formModels()
}

// Create makes the requested session and switches to it unless there are
// warnings about a source checkout to show first.
func (c *Core) Create(request CreateRequest) Task {
	c.operation = operation{kind: operationCreating}
	return func() Event {
		result := c.create(request)
		c.deps.Logger.Info("action.create", "host", request.Host, "name", request.Name, "dir", request.Dir,
			"worktree", request.Worktree, "err", errorText(result.Err))
		return result
	}
}

func (c *Core) create(request CreateRequest) CreateFinished {
	// A worktree's checkout and an agent's start may run as long as the
	// daemon allows them.
	timeout := api.LifecycleTimeout
	if request.Worktree || request.Source != nil || request.Prompt != "" {
		timeout = api.WorktreeTimeout
	}
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	var made api.Session
	var warnings []string
	var err error
	switch {
	case request.Worktree:
		params := api.WorktreeCreateParams{Host: request.Host, Dir: request.Dir, CreateWorktree: api.CreateWorktree{
			Start: api.Start{New: &api.StartNew{Line: request.Name}}, OpenIfExists: true,
		}}
		if request.Source != nil {
			params.Start = api.Start{Derive: &api.StartDerive{Line: request.Name, Source: *request.Source}}
			params.OpenIfExists = false
		}
		if request.Prompt != "" {
			params.Agent, params.Prompt, params.AgentTuning = request.Kind, request.Prompt, request.AgentTuning
		}
		var created api.WorktreeCreated
		created, err = c.deps.Daemon.CreateWorktree(ctx, params)
		made, warnings = api.Session{Host: request.Host, ID: created.Session, Name: created.SessionName}, created.Warnings
	case request.Source != nil:
		var opened api.RepoOpened
		opened, err = c.deps.Daemon.OpenRepo(ctx, api.RepoOpenParams{
			Host: request.Host, Dir: request.Dir, Name: request.Name, Source: *request.Source,
			Agent: request.Kind, Prompt: request.Prompt, AgentTuning: request.AgentTuning,
		})
		made, warnings = api.Session{Host: request.Host, ID: opened.Session, Name: opened.SessionName}, opened.Warnings
		if err == nil {
			c.deps.Logger.Info("action.open_source", "host", request.Host, "path", opened.Path, "reused", opened.Reused)
		}
	case request.Prompt != "":
		var spawned api.Spawned
		spawned, err = c.deps.Daemon.Spawn(ctx, api.SpawnParams{
			Host: request.Host, Kind: request.Kind, AgentTuning: request.AgentTuning,
			Name: request.Name, Dir: request.Dir, Prompt: request.Prompt, Unique: request.Unique,
		})
		made, warnings = api.Session{Host: request.Host, ID: spawned.Session, Name: spawned.SessionName}, spawned.Warnings
	default:
		var created api.Created
		created, err = c.deps.Daemon.Create(ctx, api.SessionCreateParams{Host: request.Host, Name: request.Name, Dir: request.Dir, Unique: request.Unique})
		made, warnings = api.Session{Host: request.Host, ID: created.ID, Name: created.Name}, created.Warnings
	}
	for _, warning := range warnings {
		c.deps.Logger.Warn("action.create", "host", request.Host, "dir", request.Dir, "warning", warning)
	}
	if errors.Is(err, api.ErrUntrusted) {
		return CreateFinished{Err: fmt.Errorf("%w; trust it first: muxsy repo trust --host %s %s", err, request.Host, request.Dir)}
	}
	if err != nil {
		return CreateFinished{Err: err}
	}
	if request.Source != nil && len(warnings) > 0 {
		return CreateFinished{Session: made, Warnings: warnings}
	}
	return CreateFinished{Err: c.switchTo(made, "")}
}

// MoveSession starts session.reassign_category: it stores the Category on the
// Session's Host and reloads every Host's rows. The default Category is
// stored as unset.
func (c *Core) MoveSession(target api.Session, to string) Task {
	ref := target.Ref()
	c.operation = operation{kind: operationMovingCategory, ref: ref}
	persisted := to
	if c.tabs.Index(to) == 0 {
		persisted = ""
	}
	return func() Event {
		if err := c.setCategory(target, persisted); err != nil {
			return CategoryMoved{Ref: ref, Category: to, Err: err}
		}
		current, err := c.list()
		if err != nil {
			return CategoryMoved{Ref: ref, Category: to, Err: err}
		}
		return CategoryMoved{Ref: ref, Category: to, Current: current, Refreshed: true}
	}
}

// MoveCategory starts category.next (delta 1) or category.prev (delta -1). The
// shown Category changes at once; the Task remembers it for the next launch.
func (c *Core) MoveCategory(delta int) Task {
	c.category = c.tabs.Next(c.category, delta)
	name := c.category
	return func() Event {
		return ActiveCategorySaved{Category: name, Err: c.remember(SettingCategory, name)}
	}
}

// CycleSort starts sort.cycle. The Sort Order changes at once; the Task
// remembers it for the next launch.
func (c *Core) CycleSort() Task {
	c.sortOrder = c.sortOrder.Next()
	order := c.sortOrder
	return func() Event {
		return SortSaved{Order: order, Err: c.remember(SettingSort, string(order))}
	}
}

func (c *Core) setCategory(target api.Session, name string) error {
	ctx, cancel := context.WithTimeout(context.Background(), settingTimeout)
	defer cancel()
	return c.deps.Daemon.SetCategory(ctx, target, name)
}

func (c *Core) list() (api.SessionList, error) {
	ctx, cancel := context.WithTimeout(context.Background(), settingTimeout)
	defer cancel()
	return c.deps.Daemon.List(ctx)
}

func (c *Core) remember(key, value string) error {
	ctx, cancel := context.WithTimeout(context.Background(), settingTimeout)
	defer cancel()
	return c.deps.Daemon.Remember(ctx, key, value)
}

// OpenPR starts pr.open.
func (c *Core) OpenPR(url string) Task {
	return func() Event { return PROpened{Err: c.deps.GitHub.OpenPullRequest(url)} }
}

func errorText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
