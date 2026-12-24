package api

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

type PluginStatus struct {
	Plugins []WebPlugin `json:"plugins"`
}
