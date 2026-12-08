package core

import (
	"strings"
	"unicode"
)

// Prompt is a message being written: the reply to an agent, and the first
// prompt of a new Session. Both are edited through it, so what a person can
// type, paste and delete is the same in each. Its methods return the changed
// Prompt.
type Prompt struct{ text string }

// Text is what has been written.
func (p Prompt) Text() string { return p.text }

// Empty reports whether nothing has been written.
func (p Prompt) Empty() bool { return p.text == "" }

// Type adds text typed or pasted. A paste keeps its lines, however the
// terminal ends them; a tab is a space, and other control characters are
// dropped, since a message goes to an agent's input as typed.
func (p Prompt) Type(text string) Prompt {
	text = strings.NewReplacer("\r\n", "\n", "\r", "\n", "\t", " ").Replace(text)
	p.text += strings.Map(func(r rune) rune {
		if r != '\n' && unicode.IsControl(r) {
			return -1
		}
		return r
	}, text)
	return p
}

// Newline starts a new line.
func (p Prompt) Newline() Prompt {
	p.text += "\n"
	return p
}

// Backspace deletes the last character.
func (p Prompt) Backspace() Prompt {
	runes := []rune(p.text)
	p.text = string(runes[:max(len(runes)-1, 0)])
	return p
}
