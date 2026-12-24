package core

import (
	"context"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/ui/present"
)

const visibleSkills = 5

type promptScope struct {
	mode   Mode
	params api.AgentSkillsParams
}

type promptSkills struct {
	scope    promptScope
	request  uint64
	text     string
	selected int
	hidden   bool
	loaded   *SkillsLoaded
}

// SkillsLoaded answers one editor's catalog request.
type SkillsLoaded struct {
	request uint64
	skills  []api.AgentSkill
	err     error
}

func (SkillsLoaded) event() {}

func (c *Core) prompt() (Prompt, promptScope, bool) {
	mode := c.Mode()
	scope := promptScope{mode: mode}
	switch mode {
	case ModeCreateForm:
		form := c.creating.form
		kind := form.agentKind()
		if form.Focus() != FieldPrompt || kind == "" || c.Busy() {
			break
		}
		scope.params = api.AgentSkillsParams{Host: form.chosen().Host, Kind: kind, Dir: form.directory()}
		return form.prompt, scope, true
	case ModeForkForm:
		if c.forking.Focus() != ForkPrompt || c.Busy() {
			break
		}
		agent := c.forking.Agent
		scope.params.Agent = present.Qualified(agent.Host, agent.ID)
		return c.forking.prompt, scope, true
	case ModeReply:
		scope.params.Agent = c.replyingTo
		return c.draft, scope, true
	}
	return Prompt{}, promptScope{}, false
}

// LoadPromptSkills asks once per target in the open editor. Changing the
// query uses the same list, even while the request is in flight.
func (c *Core) LoadPromptSkills() Task {
	prompt, scope, ok := c.prompt()
	if !ok {
		return nil
	}
	state := &c.skills
	if state.scope != scope {
		*state = promptSkills{scope: scope}
	}
	if state.text != prompt.Text() {
		state.text, state.selected, state.hidden = prompt.Text(), 0, false
	}
	if _, active := skillStart(state.text); !active || state.hidden {
		if state.loaded != nil && state.loaded.err != nil {
			state.request, state.loaded = 0, nil
		}
		return nil
	}
	if state.request != 0 {
		return nil
	}
	c.skillRequest++
	request := c.skillRequest
	state.request = request
	return func() Event {
		ctx, cancel := context.WithTimeout(context.Background(), settingTimeout)
		defer cancel()
		result, err := c.deps.Daemon.Skills(ctx, scope.params)
		return SkillsLoaded{request: request, skills: result.Skills, err: err}
	}
}

// SkillSuggestions are the matches for the token under the cursor, together
// with the selected row or a note when the list is not available yet.
func (c *Core) SkillSuggestions() (matches []api.AgentSkill, selected int, note string) {
	prompt, scope, ok := c.prompt()
	state := c.skills
	start, active := skillStart(prompt.Text())
	if !ok || !active || state.scope != scope || state.hidden {
		return nil, 0, ""
	}
	if state.loaded == nil {
		return nil, 0, "Loading skills…"
	}
	if state.loaded.err != nil {
		return nil, 0, "Skills unavailable"
	}
	matches = matchingSkills(state.loaded.skills, prompt.Text()[start+1:])
	if len(matches) == 0 {
		return nil, 0, "No matching skills"
	}
	return matches, min(state.selected, len(matches)-1), ""
}

func matchingSkills(skills []api.AgentSkill, query string) []api.AgentSkill {
	if query == "" {
		return skills[:min(len(skills), visibleSkills)]
	}
	query = strings.ToLower(query)
	var exact, prefixes, other []api.AgentSkill
	for _, skill := range skills {
		name := strings.ToLower(skill.Name)
		switch {
		case name == query:
			exact = append(exact, skill)
		case strings.HasPrefix(name, query):
			prefixes = append(prefixes, skill)
		case strings.Contains(name, query):
			other = append(other, skill)
		}
	}
	ranked := slices.Concat(exact, prefixes, other)
	return ranked[:min(len(ranked), visibleSkills)]
}

// HandleSkillKey reports whether the prompt's menu took a key instead of the
// form or reply bar. Enter is not a menu key: it still submits the prompt.
func (c *Core) HandleSkillKey(key string) bool {
	switch key {
	case "up", "down", "tab", "esc":
	default:
		return false
	}
	matches, selected, note := c.SkillSuggestions()
	if key == "esc" && (len(matches) > 0 || note != "") {
		c.skills.hidden = true
		return true
	}
	if len(matches) == 0 {
		return false
	}
	switch key {
	case "up":
		c.skills.selected = (selected + len(matches) - 1) % len(matches)
	case "down":
		c.skills.selected = (selected + 1) % len(matches)
	case "tab":
		prompt, scope, _ := c.prompt()
		start, _ := skillStart(prompt.Text())
		prompt.text = prompt.text[:start] + matches[selected].Insert + " "
		switch scope.mode {
		case ModeCreateForm:
			c.creating.form.prompt = prompt
		case ModeForkForm:
			c.forking.prompt = prompt
		case ModeReply:
			c.draft = prompt
		}
	default:
		return false
	}
	return true
}

// The picker edits at the end of its draft. A slash inside a word or path
// isn't a skill trigger.
func skillStart(text string) (int, bool) {
	start := strings.LastIndexByte(text, '/')
	if start < 0 || len(text)-start-1 > 64 {
		return 0, false
	}
	if start > 0 {
		before, _ := utf8.DecodeLastRuneInString(text[:start])
		if !unicode.IsSpace(before) {
			return 0, false
		}
	}
	for _, char := range text[start+1:] {
		if !(char >= 'a' && char <= 'z' || char >= 'A' && char <= 'Z' || char >= '0' && char <= '9' || char == '_' || char == '-') {
			return 0, false
		}
	}
	return start, true
}
