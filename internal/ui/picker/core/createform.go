package core

import (
	"cmp"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/napisani/muxsy/api"
)

// Field is one field of the new-session form.
type Field string

const (
	FieldHost     Field = "host"
	FieldRepo     Field = "repo"
	FieldStart    Field = "start"
	FieldSource   Field = "source"
	FieldWorktree Field = "worktree"
	FieldName     Field = "name"
	FieldPrompt   Field = "prompt"
	FieldAgent    Field = "agent"
	FieldModel    Field = "model"
	FieldEffort   Field = "effort"
)

const (
	startDefault = iota
	startBranch
	startPR
)

// Default is the model or effort choice that is the host's default for the
// agent: init.lua's, else the agent's own.
const Default = "default"

// Home is the repo choice that is no repo: the host's home directory.
const Home = "~ (home)"

// The form's refusals; a view shows them in its footer.
var (
	ErrNameNeeded         = errors.New("type a session name")
	ErrWorktreeNameNeeded = errors.New("type a worktree name")
	ErrNoAgent            = errors.New("the host has no agent to start")
	ErrBranchNeeded       = errors.New("type a branch name")
	ErrReviewNeeded       = errors.New("type the review's number or address")
)

// HostChoices are what one host offers the form: its repos and agents, or
// why each could not be listed. Each arrives on its own; its Loaded flag
// says it has.
type HostChoices struct {
	Host         string
	ReposLoaded  bool
	Repos        []api.Repo
	ReposProblem string
	AgentsLoaded bool
	Agents       api.AgentKinds
	AgentProblem string
}

// CreateForm is the new-session form: fields to Tab through, each shown once
// earlier answers need it. Its methods return the changed form and leave the
// receiver as it was.
type CreateForm struct {
	hosts []HostChoices
	host  int
	// repo is the chosen repo of the host's, -1 for its home directory;
	// project is the repo to choose once the host's repos arrive.
	repo     int
	project  string
	worktree bool
	start    int
	source   string
	name     string
	prompt   Prompt
	// agent is the chosen agent kind, empty for the host's default; model
	// and effort are its chosen ones, empty for the defaults. typed is what
	// was typed into the model field, which its suggestions match, and pick
	// the suggestion chosen, -1 for none.
	agent  string
	model  string
	typed  string
	pick   int
	effort string
	focus  Field
	// models are each host's agents' models, by host and kind, once asked.
	models map[ModelsFor]ModelChoices
}

// ModelsFor names one host's agent kind, whose models the form offers.
type ModelsFor struct{ Host, Kind string }

// ModelChoices are the models an agent kind lists, or why it could not;
// Loaded says they arrived.
type ModelChoices struct {
	Loaded  bool
	Models  []api.AgentModel
	Problem string
}

// NewCreateForm opens the form on host, choosing its repo named project
// once the host's repos arrive, with the prompt focused.
func NewCreateForm(hosts []string, host, project string) CreateForm {
	form := CreateForm{repo: -1, pick: -1, project: project, focus: FieldPrompt}
	for _, name := range hosts {
		form.hosts = append(form.hosts, HostChoices{Host: name})
	}
	form.host = max(0, slices.Index(hosts, host))
	return form
}

// WithChoices records what a host offers, its repos or its agents or both,
// choosing the wanted repo when it is the chosen host's. A field it hides
// gives the focus to the prompt.
func (f CreateForm) WithChoices(choices HostChoices) CreateForm {
	f.hosts = slices.Clone(f.hosts)
	for index := range f.hosts {
		host := &f.hosts[index]
		if host.Host != choices.Host {
			continue
		}
		if choices.ReposLoaded {
			host.ReposLoaded, host.Repos, host.ReposProblem = true, choices.Repos, choices.ReposProblem
		}
		if choices.AgentsLoaded {
			host.AgentsLoaded, host.Agents, host.AgentProblem = true, choices.Agents, choices.AgentProblem
		}
	}
	f.pickProject()
	if !slices.Contains(f.Fields(), f.focus) {
		f.focus = FieldPrompt
	}
	return f
}

// pickProject chooses the wanted repo once the chosen host lists it.
func (f *CreateForm) pickProject() {
	if f.project == "" || f.repo >= 0 {
		return
	}
	for index, repo := range f.chosen().Repos {
		if repo.Name == f.project {
			f.repo, f.project = index, ""
		}
	}
}

func (f CreateForm) chosen() HostChoices { return f.hosts[f.host] }

// Host is the chosen host's choices.
func (f CreateForm) Host() HostChoices { return f.chosen() }

// Focus is the focused field.
func (f CreateForm) Focus() Field { return f.focus }

// Fields are the fields shown, given the answers so far.
func (f CreateForm) Fields() []Field {
	fields := []Field{FieldHost, FieldRepo}
	if f.repo >= 0 {
		fields = append(fields, FieldStart)
		if f.start != startDefault {
			fields = append(fields, FieldSource)
		}
		fields = append(fields, FieldWorktree)
	}
	fields = append(fields, FieldName, FieldPrompt)
	if !f.prompt.Empty() {
		fields = append(fields, FieldAgent)
	}
	if !f.prompt.Empty() && f.agentKind() != "" && !f.options().FixedModel {
		fields = append(fields, FieldModel)
		if len(f.efforts()) > 0 {
			fields = append(fields, FieldEffort)
		}
	}
	return fields
}

// efforts are what the model the agent starts on takes, the chosen one or
// else init.lua's: as its listing says, which the daemon resolved, else the
// agent's own.
func (f CreateForm) efforts() []string {
	model := cmp.Or(f.model, f.options().Model)
	for _, listed := range f.Models().Models {
		if listed.ID == model {
			return listed.Efforts
		}
	}
	return f.options().Efforts
}

// Models are the chosen agent's models on the chosen host, as far as they
// have arrived.
func (f CreateForm) Models() ModelChoices {
	return f.models[ModelsFor{Host: f.chosen().Host, Kind: f.agentKind()}]
}

// WantsModels names the host and kind whose models the model field needs
// and nobody has asked for yet.
func (f CreateForm) WantsModels() (ModelsFor, bool) {
	wanted := ModelsFor{Host: f.chosen().Host, Kind: f.agentKind()}
	if _, asked := f.models[wanted]; asked || !slices.Contains(f.Fields(), FieldModel) {
		return ModelsFor{}, false
	}
	return wanted, true
}

// WithModels records an agent kind's models, or that they are being asked
// for while choices are not Loaded.
func (f CreateForm) WithModels(of ModelsFor, choices ModelChoices) CreateForm {
	f.models = maps.Clone(f.models)
	if f.models == nil {
		f.models = make(map[ModelsFor]ModelChoices)
	}
	f.models[of] = choices
	return f
}

// Suggestions are the chosen agent's models whose ids contain what was
// typed into the model field, and the index of the one chosen, -1 for none.
func (f CreateForm) Suggestions() ([]string, int) {
	typed := strings.ToLower(f.typed)
	var matched []string
	for _, model := range f.Models().Models {
		if strings.Contains(strings.ToLower(model.ID), typed) {
			matched = append(matched, model.ID)
		}
	}
	return matched, f.pick
}

// DefaultTuning is what the chosen agent starts on when the form names
// nothing: init.lua's model and effort for it, empty for the agent's own.
func (f CreateForm) DefaultTuning() (model, effort string) {
	options := f.options()
	return options.Model, options.Effort
}

// options are what the host lets the chosen agent kind choose.
func (f CreateForm) options() api.AgentOptions {
	kind := f.agentKind()
	for _, options := range f.chosen().Agents.Options {
		if options.Kind == kind {
			return options
		}
	}
	return api.AgentOptions{}
}

// IsChoice reports whether field picks one of its Choices rather than taking
// text.
func IsChoice(field Field) bool {
	return field == FieldHost || field == FieldRepo || field == FieldStart || field == FieldWorktree || field == FieldAgent || field == FieldEffort
}

// Choices are a choice field's options, and the index of the chosen one;
// -1 when there is none to choose.
func (f CreateForm) Choices(field Field) ([]string, int) {
	switch field {
	case FieldHost:
		names := make([]string, len(f.hosts))
		for index, host := range f.hosts {
			names[index] = host.Host
		}
		return names, f.host
	case FieldRepo:
		names := []string{Home}
		for _, repo := range f.chosen().Repos {
			names = append(names, repo.Name)
		}
		return names, f.repo + 1
	case FieldStart:
		starts := []string{"Default", "Branch"}
		if noun := f.reviewNoun(); noun != "" {
			starts = append(starts, strings.ToUpper(noun[:1])+noun[1:])
		}
		return starts, f.start
	case FieldWorktree:
		if f.worktree {
			return []string{"new session", "new worktree"}, 1
		}
		return []string{"new session", "new worktree"}, 0
	case FieldAgent:
		agents := f.chosen().Agents
		return agents.Installed, slices.Index(agents.Installed, f.agentKind())
	case FieldEffort:
		names := append([]string{Default}, f.efforts()...)
		return names, max(0, slices.Index(names, f.effort))
	}
	return nil, -1
}

// reviewNoun is what the chosen repo's review host calls a review.
func (f CreateForm) reviewNoun() string {
	repos := f.chosen().Repos
	if f.repo < 0 || f.repo >= len(repos) {
		return ""
	}
	return repos[f.repo].ReviewNoun
}

// SourceHint describes the source text the chosen start needs.
func (f CreateForm) SourceHint() string {
	if f.start == startBranch {
		return "branch name, e.g. release/2.x or origin/release"
	}
	return "its number or address"
}

// agentKind is the agent the form starts: the chosen one, else the host's
// default.
func (f CreateForm) agentKind() string {
	if f.agent != "" {
		return f.agent
	}
	return f.chosen().Agents.Default
}

// Text is a text field's value.
func (f CreateForm) Text(field Field) string {
	switch field {
	case FieldSource:
		return f.source
	case FieldName:
		return f.name
	case FieldPrompt:
		return f.prompt.Text()
	case FieldModel:
		return f.model
	}
	return ""
}

// Next moves the focus to the next field, wrapping; Prev to the previous.
func (f CreateForm) Next() CreateForm { return f.moveFocus(1) }

func (f CreateForm) Prev() CreateForm { return f.moveFocus(-1) }

// touched is the form once the user has acted: the row's repo arriving later
// no longer changes where the session goes.
func (f CreateForm) touched() CreateForm {
	f.project = ""
	return f
}

func (f CreateForm) moveFocus(delta int) CreateForm {
	f = f.touched()
	fields := f.Fields()
	at := max(0, slices.Index(fields, f.focus))
	f.focus = fields[((at+delta)%len(fields)+len(fields))%len(fields)]
	return f
}

// Choose moves the focused choice field's choice by delta, wrapping; on the
// model field it moves through the suggestions, filling the field.
func (f CreateForm) Choose(delta int) CreateForm {
	if f.focus == FieldModel {
		suggestions, pick := f.Suggestions()
		if len(suggestions) == 0 {
			return f.touched()
		}
		if pick < 0 && delta < 0 {
			pick = 0
		}
		f.pick = ((pick+delta)%len(suggestions) + len(suggestions)) % len(suggestions)
		f.model, f.effort = suggestions[f.pick], ""
		return f.touched()
	}
	options, chosen := f.Choices(f.focus)
	if len(options) == 0 {
		return f.touched()
	}
	return f.choose(((chosen+delta)%len(options) + len(options)) % len(options))
}

func (f CreateForm) choose(index int) CreateForm {
	f = f.touched()
	if _, chosen := f.Choices(f.focus); index == chosen {
		return f
	}
	switch f.focus {
	case FieldHost:
		f.host, f.repo, f.worktree, f.agent, f.project = index, -1, false, "", ""
		f.start, f.source = startDefault, ""
		f = f.untuned()
	case FieldRepo:
		f.repo, f.project = index-1, ""
		f.start, f.source = startDefault, ""
		if f.repo < 0 {
			f.worktree = false
		}
	case FieldStart:
		f.start, f.source = index, ""
	case FieldWorktree:
		f.worktree = index == 1
	case FieldAgent:
		options, _ := f.Choices(FieldAgent)
		f.agent = options[index]
		f = f.untuned()
	case FieldEffort:
		options, _ := f.Choices(FieldEffort)
		f.effort = options[index]
		if f.effort == Default {
			f.effort = ""
		}
	}
	return f
}

// untuned is the form with no model or effort chosen, as a new agent or
// host starts.
func (f CreateForm) untuned() CreateForm {
	f.model, f.typed, f.pick, f.effort = "", "", -1, ""
	return f
}

// Type adds text to the focused text field. On a choice field a space picks
// the next choice and a letter the next one starting with it.
func (f CreateForm) Type(text string) CreateForm {
	if f.focus == FieldPrompt {
		f.prompt = f.prompt.Type(text)
		return f.touched()
	}
	if field := f.textField(); field != nil {
		*field += text
		return f.retyped().touched()
	}
	switch text {
	case "":
		return f
	case " ":
		return f.Choose(1)
	}
	options, chosen := f.Choices(f.focus)
	prefix := strings.ToLower(text)
	for step := 1; step <= len(options); step++ {
		index := (chosen + step + len(options)) % len(options)
		if strings.HasPrefix(strings.ToLower(strings.TrimPrefix(options[index], "~ (")), prefix) {
			return f.choose(index)
		}
	}
	return f
}

// Paste adds pasted text to the focused text field, and does nothing on a
// choice field, where text would pick a choice. The prompt keeps the lines
// of a paste; a single-line field takes them as spaces.
func (f CreateForm) Paste(text string) CreateForm {
	switch {
	case f.focus == FieldPrompt:
		return f.Type(text)
	case f.textField() != nil:
		return f.Type(strings.Join(strings.Fields(text), " "))
	}
	return f
}

// Newline starts a new line of the prompt, and does nothing elsewhere.
func (f CreateForm) Newline() CreateForm {
	if f.focus == FieldPrompt {
		f.prompt = f.prompt.Newline()
		return f.touched()
	}
	return f
}

// Backspace deletes the last character of the focused text field.
func (f CreateForm) Backspace() CreateForm {
	if f.focus == FieldPrompt {
		f.prompt = f.prompt.Backspace()
		return f.touched()
	}
	if field := f.textField(); field != nil {
		runes := []rune(*field)
		if len(runes) > 0 {
			*field = string(runes[:len(runes)-1])
		}
	}
	return f.retyped().touched()
}

// retyped is the form after an edit of the model field: the model is what
// is typed, no suggestion is chosen, and its effort starts over.
func (f CreateForm) retyped() CreateForm {
	if f.focus == FieldModel {
		f.model, f.pick, f.effort = f.typed, -1, ""
	}
	return f
}

// textField is the focused text field's value, nil on a choice field.
func (f *CreateForm) textField() *string {
	switch f.focus {
	case FieldSource:
		return &f.source
	case FieldName:
		return &f.name
	case FieldModel:
		return &f.typed
	}
	return nil
}

// CreateRequest is the Session the form asks for.
type CreateRequest struct {
	Host string
	// Name is the session name, or the branch if Worktree is set.
	Name string
	// Dir is where it starts, as Host reads it.
	Dir string
	// Worktree opens a worktree of Dir's repo on Name, named after the branch.
	Worktree bool
	Source   *api.CheckoutSource
	// Prompt, when set, starts an agent of Kind with it as its first message,
	// tuned as AgentTuning says; empty fields are the host's defaults.
	Prompt string
	Kind   string
	api.AgentTuning
	// Unique has Host make Name unique among its Sessions.
	Unique bool
}

// Request is the Session the form asks for, or what it still needs.
func (f CreateForm) Request() (CreateRequest, error) {
	host := f.chosen()
	request := CreateRequest{
		Host: host.Host, Name: strings.TrimSpace(f.name), Prompt: strings.TrimSpace(f.prompt.Text()),
	}
	if request.Prompt != "" {
		request.Kind = f.agentKind()
		if !f.options().FixedModel {
			request.Model, request.Effort = f.model, f.effort
		}
		if request.Kind == "" {
			if host.AgentProblem != "" {
				return request, fmt.Errorf("%w: %s", ErrNoAgent, host.AgentProblem)
			}
			return request, ErrNoAgent
		}
	}
	if f.repo >= 0 && f.start != startDefault {
		source := strings.TrimSpace(f.source)
		if source == "" {
			if f.start == startBranch {
				return request, ErrBranchNeeded
			}
			return request, ErrReviewNeeded
		}
		request.Source = &api.CheckoutSource{}
		switch f.start {
		case startBranch:
			request.Source.Line = source
		case startPR:
			request.Source.Review = source
		}
	}
	switch {
	case f.repo < 0:
		request.Dir = f.directory()
		if request.Name == "" {
			return request, ErrNameNeeded
		}
	case f.worktree:
		request.Dir, request.Worktree = f.directory(), true
		if request.Name == "" {
			return request, ErrWorktreeNameNeeded
		}
	default:
		repo := host.Repos[f.repo]
		request.Dir = f.directory()
		if request.Name == "" {
			request.Name, request.Unique = repo.Name, true
		}
	}
	return request, nil
}

func (f CreateForm) directory() string {
	if f.repo < 0 {
		return "~"
	}
	return f.chosen().Repos[f.repo].Root
}

// InWorktree reports whether the form is set to create a worktree.
func (f CreateForm) InWorktree() bool { return f.worktree }

// NameDefault is the repo's name for a session at its root. Other locations
// require a name.
func (f CreateForm) NameDefault() string {
	if f.repo < 0 || f.worktree {
		return ""
	}
	return f.chosen().Repos[f.repo].Name
}
