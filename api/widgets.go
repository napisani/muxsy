package api

import (
	"encoding/json"
	"time"
)

type WidgetRef struct {
	ID       string `json:"id,omitempty"`
	Revision uint64 `json:"revision,omitempty"`
}

type WidgetOpenParams struct {
	WidgetRef
	Run      string          `json:"run,omitempty" jsonschema:"Local person only: exact live run. Leave empty as an agent."`
	Title    string          `json:"title,omitempty"`
	HTML     string          `json:"html,omitempty" jsonschema:"Self-contained HTML with inline scripts. No network. Use muxsy.onSnapshot(snapshot => ...) and muxsy.setState(object). muxsy.send(text) messages you, only right after a click or key press."`
	Template string          `json:"template,omitempty" jsonschema:"Saved template ID instead of HTML."`
	Edits    []WidgetEdit    `json:"edits,omitempty" jsonschema:"With id: exact replacements in its HTML, instead of sending it whole."`
	Data     json.RawMessage `json:"data,omitempty"`
}

// WidgetEdit replaces Old, which occurs exactly once, with New (3.45).
type WidgetEdit struct {
	Old string `json:"old"`
	New string `json:"new"`
}

type Widget struct {
	WidgetRef
	Title   string          `json:"title"`
	HTML    string          `json:"html"`
	Run     string          `json:"run"`
	Pane    string          `json:"pane"`
	Data    json.RawMessage `json:"data"`
	State   json.RawMessage `json:"state"`
	Version uint64          `json:"version"`
	// Updated is when it was opened or last revised (3.45).
	Updated time.Time `json:"updated"`
	// Template is the saved source it was opened from or saved as, until its
	// title or HTML changes (3.45).
	Template string `json:"template,omitempty"`
	// Errors are what this revision hit where a person has it open (3.45).
	Errors []string `json:"errors,omitempty"`
}

// WidgetReadParams names a widget of the calling agent's session, or none
// to list them without their HTML, data and state (3.45).
type WidgetReadParams struct {
	Run string `json:"run,omitempty" jsonschema:"Local person only: exact live run. Leave empty as an agent."`
	ID  string `json:"id,omitempty"`
}

// WidgetReportParams is an error a widget hit in a browser (3.45).
type WidgetReportParams struct {
	WidgetRef
	Host  string `json:"host,omitempty"`
	Error string `json:"error"`
}

// WidgetUseParams opens saved source from a paired browser, including in a shell without a run.
type WidgetUseParams struct {
	Session  string          `json:"session"`
	Pane     string          `json:"pane"`
	Run      string          `json:"run,omitempty"`
	Template string          `json:"template"`
	Digest   string          `json:"digest"`
	Data     json.RawMessage `json:"data,omitempty"`
}

type WidgetListParams struct {
	Host    string `json:"host,omitempty"`
	Session string `json:"session"`
	Since   string `json:"since,omitempty"`
}

type WidgetList struct {
	Generation string   `json:"generation"`
	Widgets    []Widget `json:"widgets,omitempty"`
}

type WidgetStateParams struct {
	WidgetRef
	Host     string          `json:"host,omitempty"`
	Expected uint64          `json:"expected"`
	State    json.RawMessage `json:"state"`
}

// WidgetRemoveParams identifies the session copy and state the person saw (3.46).
type WidgetRemoveParams struct {
	WidgetRef
	Session  string `json:"session"`
	Expected uint64 `json:"expected"`
}

type WidgetTemplates struct {
	Templates []WidgetLibraryEntry `json:"templates"`
}

type WidgetTemplate struct {
	Template string `json:"template"`
	Title    string `json:"title"`
}

// WidgetLibraryEntry identifies the files listed for a fresh copy or removal (3.46).
type WidgetLibraryEntry struct {
	WidgetTemplate
	Digest string `json:"digest"`
}
