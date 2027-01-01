package api

// Capabilities is the policy effective on one daemon, independent of the
// protocol methods its binary supports or what the caller may do.
type Capabilities struct {
	Automations        bool    `json:"automations"`
	RestoreSnapshots   bool    `json:"restore_snapshots"`
	Web                bool    `json:"web"`
	FederationDial     bool    `json:"federation_dial"`
	FederationAccept   bool    `json:"federation_accept"`
	AgentTrack         bool    `json:"agent_track"`
	AgentSend          bool    `json:"agent_send"`
	AgentAnswer        bool    `json:"agent_answer"`
	AgentLaunch        bool    `json:"agent_launch"`
	MCP                MCPMode `json:"multiplexer_tools"`
	InstallMCP         bool    `json:"install_mcp"`
	FeedbackCollection bool    `json:"feedback_collection,omitempty"`
	Worktrees          bool    `json:"worktrees"`
	ReviewMetadata     bool    `json:"review_metadata"`
}

// Disabled reports that the owning host has disabled an operation.
func Disabled(name string) *Error {
	return &Error{Code: CodeDisabled, Message: name + " is disabled on this host"}
}

type MCPMode string

const (
	MCPOff      MCPMode = "off"
	MCPReadOnly MCPMode = "read-only"
	MCPControl  MCPMode = "control"
)

// Allows reports which daemon methods the bundled MCP adapter may call.
func (mode MCPMode) Allows(method string) bool {
	switch method {
	case MethodConfigShow, MethodConfigValidate, MethodConfigTypes, MethodHostCheck, MethodMeshStatus, MethodPairList,
		MethodRepoList, MethodRepoStatus, MethodAuditQuery, MethodAgentKinds, MethodAgentSkills,
		MethodSessionList, MethodRead, MethodSendStatus, MethodQueue, MethodWidgetRead, MethodWidgetFrames, MethodWebPlugins, MethodAgentModels, MethodStopped,
		MethodWorktreeList, MethodAutomationList, MethodAutomationRuns, MethodFeedbackSubmit, MethodFeedbackIntent,
		MethodDocsList, MethodDocsRead:
		return mode == MCPReadOnly || mode == MCPControl
	case MethodConfigReload, MethodWorktreeCreate, MethodWorktreeAdopt, MethodWorktreePrune,
		MethodWidgetOpen, MethodWidgetMerge, MethodWidgetRun, MethodPluginNew, MethodPluginTools, MethodPluginTool, MethodWidgetTemplates, MethodSessionRemove, MethodSessionSet, MethodSend, MethodWait, MethodSpawn, MethodFork, MethodResume,
		MethodWorktreeMerge, MethodWorktreeRemove, MethodAutomationAdd, MethodAutomationRemove,
		MethodAutomationSet, MethodAutomationRun, MethodAutomationUpdate, MethodAutomationReport:
		return mode == MCPControl
	default:
		return false
	}
}

type PairingKind string

const (
	PairBrowser PairingKind = "browser"
	PairPeer    PairingKind = "peer"
)
