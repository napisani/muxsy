package api

import (
	"encoding/json"
	"time"
)

type PluginParams struct {
	ID       string `json:"id,omitempty"`
	Action   string `json:"action,omitempty"`
	Expected string `json:"expected,omitempty"`
}

type WebPlugin struct {
	ID       string `json:"id"`
	Source   string `json:"source"`
	Active   string `json:"active"`
	Previous string `json:"previous"`
	Disabled bool   `json:"disabled"`
	Problem  string `json:"problem"`
}

const (
	// MethodPluginReport tells the daemon what a plugin's build hit in a
	// browser, and MethodPluginNew writes a new plugin's starting files (6.0).
	MethodPluginReport = "web.plugin_report"
	MethodPluginNew    = "web.plugin_new"
	// MethodPluginCall calls an operation of a plugin's backend,
	// MethodPluginTools lists the tools backends give agents and
	// MethodPluginTool calls one (6.0).
	MethodPluginCall  = "plugin.call"
	MethodPluginTools = "plugin.tools"
	MethodPluginTool  = "plugin.tool"
)

// PluginLayout is a short-lived sample from one browser tab (6.1).
// Only geometry and counts cross this interface, never DOM text or input.
type PluginLayout struct {
	Tab     string        `json:"tab"`
	Preview bool          `json:"preview,omitempty"`
	Width   int           `json:"width"`
	Height  int           `json:"height"`
	At      time.Time     `json:"at"`
	Mounts  []PluginMount `json:"mounts"`
}

type PluginMount struct {
	Surface  string `json:"surface"`
	Width    int    `json:"width"`
	Height   int    `json:"height"`
	Visible  bool   `json:"visible"`
	Overflow bool   `json:"overflow"`
	Buttons  int    `json:"buttons"`
	Links    int    `json:"links"`
	Inputs   int    `json:"inputs"`
}

// PluginReportParams reports a build, a rendering error or a layout sample.
type PluginReportParams struct {
	Layout *PluginLayout `json:"layout,omitempty"`
	ID     string        `json:"id"`
	Active string        `json:"active"`
	Loaded string        `json:"loaded,omitempty"`
	Error  string        `json:"error,omitempty"`
}

// PluginNewParams names a plugin to start.
type PluginNewParams struct {
	ID    string `json:"id" jsonschema:"A namespaced id of lowercase words joined by dots, such as acme.deploys."`
	Title string `json:"title" jsonschema:"What its view is called under More."`
}

// PluginNew is where a new plugin's files were written.
type PluginNew struct {
	Dir   string   `json:"dir"`
	Files []string `json:"files"`
}

type PluginStatus struct {
	Layouts map[string][]PluginLayout `json:"layouts,omitempty"`
	Plugins []WebPlugin               `json:"plugins"`
	// Errors are what each plugin's active build hit in a browser, by plugin
	// ID: a failed load, a refused registration or a view that threw (6.0).
	Errors map[string][]string `json:"errors,omitempty"`
	// Backends are the backend halves, by plugin ID (6.0).
	Loaded   map[string]string        `json:"loaded,omitempty"`
	Backends map[string]PluginBackend `json:"backends,omitempty"`
	// Settings are the paired page's public plugin settings, never secret references.
	Settings map[string]json.RawMessage `json:"settings,omitempty"`
}

// PluginBackend is how a plugin's backend stands. Generation is the build
// serving; one that did not load leaves the build before it, and says why in
// Problem. Needs is what a person has to set in init.lua first.
type PluginBackend struct {
	SettingsSchema json.RawMessage `json:"settings_schema,omitempty"`
	Generation     string          `json:"generation,omitempty"`
	Problem        string          `json:"problem,omitempty"`
	Needs          string          `json:"needs,omitempty"`
	Operations     []string        `json:"operations,omitempty"`
	Tools          []string        `json:"tools,omitempty"`
	Events         []string        `json:"events,omitempty"`
	Schedules      []string        `json:"schedules,omitempty"`
	Log            []PluginLogLine `json:"log,omitempty"`
}

type PluginLogLine struct {
	At   time.Time `json:"at"`
	Text string    `json:"text"`
}

// PluginCallParams calls an operation with Params, checked against its schema.
type PluginCallParams struct {
	Plugin     string          `json:"plugin"`
	Operation  string          `json:"operation"`
	Generation string          `json:"generation,omitempty"`
	Params     json.RawMessage `json:"params,omitempty"`
}

// PluginAnswer is what an operation or a tool returned.
type PluginAnswer struct {
	Result json.RawMessage `json:"result"`
}

// PluginTool is a tool a plugin gives agents. Name is the one they call it
// by: acme.deploys and status are acme__deploys__status.
type PluginTool struct {
	Name        string          `json:"name"`
	Plugin      string          `json:"plugin"`
	Description string          `json:"description"`
	Input       json.RawMessage `json:"input,omitempty"`
}

type PluginTools struct {
	Tools []PluginTool `json:"tools"`
	// Instructions are what the plugins tell agents beside their tools.
	Instructions string `json:"instructions,omitempty"`
}

// PluginToolParams calls the tool named Tool.
type PluginToolParams struct {
	Tool  string          `json:"tool"`
	Input json.RawMessage `json:"input,omitempty"`
}
