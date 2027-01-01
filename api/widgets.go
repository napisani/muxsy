package api

import (
	"encoding/json"
	"regexp"
	"time"
)

var widgetID = regexp.MustCompile(`^[A-Z2-7]{26}$`)

// IsWidgetID reports whether text has the form of an id a daemon gave a widget.
func IsWidgetID(text string) bool { return widgetID.MatchString(text) }

type WidgetRef struct {
	ID       string `json:"id,omitempty"`
	Revision uint64 `json:"revision,omitempty"`
}

type WidgetOpenParams struct {
	WidgetRef
	Run      string          `json:"run,omitempty" jsonschema:"Local person only: exact live run. Leave empty as an agent."`
	Title    string          `json:"title,omitempty"`
	HTML     string          `json:"html,omitempty" jsonschema:"One HTML document with its styles and scripts inline. It may load and call https origins, never muxsy. muxsy.data.watch and muxsy.state.watch give it your data and the shared state, muxsy.state.change(draft => ...) changes the state, and muxsy.send(value) messages you, only right after a click or key press."`
	Template string          `json:"template,omitempty" jsonschema:"ID of a widget the person saved in their library, from widget_templates, instead of HTML. A title replaces its own."`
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
	// Opened is when the widget was first opened, which places it in its
	// agent's conversation (6.0).
	Opened time.Time `json:"opened"`
	// Versions are the earlier revisions whose HTML is kept, oldest first,
	// when one widget is read whole (6.0).
	Versions []uint64 `json:"versions,omitempty"`
	// Identity is the agent identity a pinned widget's messages go to (6.0).
	Identity string `json:"identity,omitempty"`
}

// WidgetPinnedParams lists the widgets pinned to a host's Home (6.0).
type WidgetPinnedParams struct {
	Index         bool   `json:"index,omitempty"`
	ID            string `json:"id,omitempty"`
	KnownRevision uint64 `json:"known_revision,omitempty"`
	Host          string `json:"host,omitempty"`
	Since         string `json:"since,omitempty"`
}

// WidgetReadParams names a widget of the calling agent's session, or none
// to list them without their HTML, data and state (3.45).
type WidgetReadParams struct {
	Run string `json:"run,omitempty" jsonschema:"Local person only: exact live run. Leave empty as an agent."`
	ID  string `json:"id,omitempty"`
	// Revision, with ID, answers the HTML that revision had (6.0).
	Revision uint64 `json:"revision,omitempty"`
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
	Index         bool   `json:"index,omitempty"`
	ID            string `json:"id,omitempty"`
	KnownRevision uint64 `json:"known_revision,omitempty"`
	Host          string `json:"host,omitempty"`
	Session       string `json:"session"`
	Since         string `json:"since,omitempty"`
}

// WidgetIndex identifies the document and state a browser can reuse (6.1).
type WidgetIndex struct {
	WidgetRef
	Version  uint64 `json:"version"`
	Template string `json:"template,omitempty"`
}

type WidgetList struct {
	Index      []WidgetIndex `json:"index,omitempty"`
	Generation string        `json:"generation"`
	Widgets    []Widget      `json:"widgets,omitempty"`
}

// WidgetStateParams changes a widget's state from a browser: Patch, a JSON
// merge patch (RFC 7386), is merged into whatever the state is (6.0).
type WidgetStateParams struct {
	WidgetRef
	Host  string          `json:"host,omitempty"`
	Patch json.RawMessage `json:"patch"`
}

// WidgetState is a widget's state after a change (6.0).
type WidgetState struct {
	Version uint64          `json:"version"`
	State   json.RawMessage `json:"state"`
}

// WidgetMergeParams changes the state of a widget of the calling agent's
// Session (6.0).
type WidgetMergeParams struct {
	Run   string          `json:"run,omitempty" jsonschema:"Local person only: exact live run. Leave empty as an agent."`
	ID    string          `json:"id" jsonschema:"a widget of your Session"`
	Patch json.RawMessage `json:"patch"`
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

// WidgetFrame is one browser frame that has a widget open (6.0).
type WidgetFrame struct {
	Frame string `json:"frame"`
	// By is the pairing the browser came on, such as "phone".
	By       string `json:"by,omitempty"`
	Revision uint64 `json:"revision"`
	// Width and Height are the frame's size in CSS pixels.
	Width  int `json:"width"`
	Height int `json:"height"`
	// Visible is false while its browser tab is behind another.
	Visible bool      `json:"visible"`
	Since   time.Time `json:"since"`
}

// WidgetFramesParams names a widget of the calling agent's Session (6.0).
type WidgetFramesParams struct {
	Run string `json:"run,omitempty" jsonschema:"Local person only: exact live run. Leave empty as an agent."`
	ID  string `json:"id" jsonschema:"a widget of your Session"`
}

type WidgetFrames struct {
	Frames []WidgetFrame `json:"frames"`
}

// WidgetRunParams runs Code, the body of an async function, in one open
// frame of a widget of the calling agent's Session (6.0).
type WidgetRunParams struct {
	Run    string `json:"run,omitempty" jsonschema:"Local person only: exact live run. Leave empty as an agent."`
	ID     string `json:"id" jsonschema:"a widget of your Session"`
	Frame  string `json:"frame" jsonschema:"a frame from widget_frames"`
	Code   string `json:"code" jsonschema:"The body of an async function, run in the frame beside the widget's own script. What it returns comes back through JSON."`
	WaitMS int    `json:"wait_ms,omitempty" jsonschema:"How long to wait for the answer: 10000 by default, at most 60000."`
}

// WidgetRan is what the code returned, or why there is no answer: what it
// threw, a frame that is not open, or no answer in time.
type WidgetRan struct {
	OK    bool            `json:"ok"`
	Value json.RawMessage `json:"value,omitempty"`
	Error string          `json:"error,omitempty"`
}

// WidgetAttendParams is a browser saying it has a widget open in a frame and
// waiting for something to do there (6.0).
type WidgetAttendParams struct {
	WidgetRef
	Host    string `json:"host,omitempty"`
	Frame   string `json:"frame"`
	Width   int    `json:"width"`
	Height  int    `json:"height"`
	Visible bool   `json:"visible"`
	// Closed says the frame is gone, which ends the wait held for it.
	Closed bool `json:"closed,omitempty"`
}

// WidgetAttention is what a frame is asked to do: nothing, when the wait
// ended, or run code and answer Call.
type WidgetAttention struct {
	Call string `json:"call,omitempty"`
	Code string `json:"code,omitempty"`
}

// WidgetAnswerParams is a frame's answer to the code it was asked to run.
type WidgetAnswerParams struct {
	Host string `json:"host,omitempty"`
	Call string `json:"call"`
	WidgetRan
}
