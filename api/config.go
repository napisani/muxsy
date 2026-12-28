package api

const (
	MethodConfigShow     = "config.show"
	MethodConfigValidate = "config.validate"
	MethodConfigReload   = "config.reload"
	MethodConfigTypes    = "config.types"
)

// ConfigStatus omits executable code, prompts, command arguments and opaque
// UI blocks. Source is the file to edit; Path may be a symlink.
type ConfigStatus struct {
	Host                string       `json:"host"`
	Path                string       `json:"path"`
	Source              string       `json:"source"`
	Exists              bool         `json:"exists"`
	Problem             string       `json:"problem,omitempty"`
	Declared            []string     `json:"declared"`
	Categories          []string     `json:"categories"`
	PollInterval        float64      `json:"poll_interval"`
	Hosts               []string     `json:"hosts"`
	Multiplexer         string       `json:"multiplexer"`
	Listen              string       `json:"listen"`
	Capabilities        Capabilities `json:"capabilities"`
	RunningCapabilities Capabilities `json:"running_capabilities"`
	DefaultAgent        string       `json:"default_agent,omitempty"`
	Agents              []string     `json:"agents,omitempty"`
	Automations         []string     `json:"automations,omitempty"`
	RestorePrograms     []string     `json:"restore_programs,omitempty"`
	UIClients           []string     `json:"ui_clients,omitempty"`
	RepoRoots           []string     `json:"repo_roots,omitempty"`
	RepoDirs            []string     `json:"repo_dirs,omitempty"`
	WidgetSource        string       `json:"widget_source,omitempty"`
	PluginSource        string       `json:"plugin_source,omitempty"`
}

type ConfigTypes struct {
	Lua string `json:"lua"`
}
