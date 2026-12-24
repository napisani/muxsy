package core

import (
	"context"
)

// createFlow is the new-session form and the requests it has out: each
// host's repos and agents, and the models its chosen agent lists. It takes
// only the answers for the form open now; an earlier form's arrive late and
// are refused.
type createFlow struct {
	daemon Daemon
	// form is the open form, nil when none is.
	form *CreateForm
	// load counts the forms opened; only the latest one's answers apply.
	load int
}

// open opens the form over hosts, on host and its repo named project, and
// returns the Tasks listing each host's repos and agents, each on its own so
// a slow answer holds back only itself.
func (f *createFlow) open(hosts []string, host, project string) []Task {
	form := NewCreateForm(hosts, host, project)
	f.form = &form
	f.load++
	load := f.load
	tasks := make([]Task, 0, 2*len(hosts))
	for _, on := range hosts {
		tasks = append(tasks, func() Event {
			ctx, cancel := context.WithTimeout(context.Background(), settingTimeout)
			defer cancel()
			choices := HostChoices{Host: on, ReposLoaded: true}
			repos, err := f.daemon.Repos(ctx, on)
			choices.Repos, choices.ReposProblem = repos, errorText(err)
			return ChoicesLoaded{Choices: choices, load: load}
		}, func() Event {
			ctx, cancel := context.WithTimeout(context.Background(), settingTimeout)
			defer cancel()
			choices := HostChoices{Host: on, AgentsLoaded: true}
			agents, err := f.daemon.Agents(ctx, on)
			choices.Agents, choices.AgentProblem = agents, errorText(err)
			return ChoicesLoaded{Choices: choices, load: load}
		})
	}
	return tasks
}

// models starts listing the models the form's model field needs and nobody
// has asked for yet; nil when it needs none.
func (f *createFlow) models() Task {
	if f.form == nil {
		return nil
	}
	wanted, ok := f.form.WantsModels()
	if !ok {
		return nil
	}
	form := f.form.WithModels(wanted, ModelChoices{})
	f.form = &form
	load := f.load
	return func() Event {
		ctx, cancel := context.WithTimeout(context.Background(), modelsTimeout)
		defer cancel()
		models, err := f.daemon.Models(ctx, wanted.Host, wanted.Kind)
		return ModelsLoaded{For: wanted, Choices: ModelChoices{Loaded: true, Models: models.Models, Problem: errorText(err)}, load: load}
	}
}

// edit applies one key to the form: action, or text typed when action is
// empty. Submitting returns the request the form asks for, or its refusal;
// any other change returns the Task loading what the form now needs.
// Cancelling closes the form.
func (f *createFlow) edit(action Action, text string) (Task, *CreateRequest, error) {
	if f.form == nil {
		return nil, nil, nil
	}
	form := *f.form
	switch action {
	case "":
		form = form.Type(text)
	case FormCancel:
		f.form = nil
		return nil, nil, nil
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
			return nil, nil, err
		}
		return nil, &request, nil
	}
	f.form = &form
	return f.models(), nil, nil
}

// paste adds pasted text to the focused text field and returns the Task
// loading what the form now needs.
func (f *createFlow) paste(text string) Task {
	if f.form == nil {
		return nil
	}
	form := f.form.Paste(text)
	f.form = &form
	return f.models()
}

// apply takes an answer to one of the form's requests, and reports whether
// the form changed: an answer for an earlier form, or a closed one, does not.
func (f *createFlow) apply(event Event) bool {
	if f.form == nil {
		return false
	}
	switch ev := event.(type) {
	case ChoicesLoaded:
		if ev.load != f.load {
			return false
		}
		form := f.form.WithChoices(ev.Choices)
		f.form = &form
	case ModelsLoaded:
		if ev.load != f.load {
			return false
		}
		form := f.form.WithModels(ev.For, ev.Choices)
		f.form = &form
	default:
		return false
	}
	return true
}
