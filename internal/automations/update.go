package automations

import (
	"crypto/rand"
	"errors"
	"strings"
)

type Changes struct {
	Expect *string
	Prompt *string
	Run    *string
}

var (
	ErrStale    = errors.New("stale automation revision: read the current definition before editing")
	ErrShadowed = errors.New("runtime automation is shadowed by config")
)

func (e *Engine) Update(name, revision string, changes Changes, editor Creator) (View, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	a, ok := e.saved.Runtime[name]
	if !ok {
		if _, owned := e.config[name]; owned {
			return View{}, ErrConfigAutomation
		}
		return View{}, ErrNoAutomation
	}
	state := e.saved.States[keyOf(a)]
	if state.Shadowed {
		return View{}, ErrShadowed
	}
	if revision == "" || revision != a.Revision {
		return View{}, ErrStale
	}
	if changes == (Changes{}) {
		return View{}, errors.New("no automation changes supplied")
	}
	if changes.Expect != nil {
		a.Expect = *changes.Expect
	}
	if changes.Prompt != nil {
		if a.Prompt == "" || strings.TrimSpace(*changes.Prompt) == "" {
			return View{}, errors.New("prompt requires a prompt job and nonempty text")
		}
		a.Prompt = *changes.Prompt
	}
	if changes.Run != nil {
		if a.Program.Source == "" || strings.TrimSpace(*changes.Run) == "" {
			return View{}, errors.New("run requires a program job and nonempty Lua")
		}
		a.Program.Source = *changes.Run
	}
	if err := a.Validate(); err != nil {
		return View{}, err
	}
	before := e.saved.Runtime[name]
	if a.Expect != before.Expect {
		a.ExpectAuthor = editor
	}
	if a.Prompt != before.Prompt || a.Program.Source != before.Program.Source {
		a.ActionAuthor = editor
	}
	a.Editor = editor
	a.Revision = rand.Text()
	e.saved.Runtime[name] = a
	if err := e.save(); err != nil {
		e.saved.Runtime[name] = before
		return View{}, err
	}
	return View{Automation: a, State: state.clone()}, nil
}
