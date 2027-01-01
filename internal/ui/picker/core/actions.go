package core

import "sort"

// Action is the name of one user operation. Keys, and later Lua and the CLI,
// invoke operations by these names.
type Action string

// Dotted names are grouped by what they act on. The list-mode names carry the
// user's intent; the chooser and form names finish an intent that needed more
// input.
const (
	SelectionUp    Action = "selection.up"
	SelectionDown  Action = "selection.down"
	SelectionFirst Action = "selection.first"
	SelectionLast  Action = "selection.last"

	SessionSwitch  Action = "session.switch"
	SessionChanges Action = "session.open_changes"
	SessionRemove  Action = "session.remove"
	// SessionCreate asks for a new Session; a view gathers its host, repo,
	// worktree, name and an optional first prompt for an agent.
	SessionCreate Action = "session.create"
	// SessionReassignCategory moves a Session to another Category; a view
	// gathers the Category.
	SessionReassignCategory Action = "session.reassign_category"
	// SessionRestore rebuilds the Sessions a Host's multiplexer lost when it
	// restarted, from the layout the daemon pinned.
	SessionRestore Action = "session.restore"

	CategoryNext Action = "category.next"
	CategoryPrev Action = "category.prev"

	SortCycle       Action = "sort.cycle"
	MetadataRefresh Action = "metadata.refresh"
	ReviewOpen      Action = "review.open"
	PickerClose     Action = "picker.close"
	FilterBackspace Action = "filter.backspace"
	// FilterFocus types into the filter (insert mode); FilterLeave takes
	// single keys as commands (normal mode), keeping the filter.
	FilterFocus Action = "filter.focus"
	FilterLeave Action = "filter.leave"

	// WindowsToggle lists the selected Session's windows under it, or folds
	// them; WindowsToggleAll does it for every Session shown.
	WindowsToggle    Action = "windows.toggle"
	WindowsToggleAll Action = "windows.toggle_all"
	// PreviewToggle shows or hides the preview; PreviewText switches it
	// between the terminal and the agent's last reply.
	PreviewToggle Action = "preview.toggle"
	PreviewText   Action = "preview.text"

	// AgentReply opens the reply bar on the selected row's agent; the reply
	// names finish it.
	SessionRecover Action = "session.recover"
	AgentRestart   Action = "agent.restart"
	AgentReply     Action = "agent.reply"
	// AgentCopyReply copies the last reply of the selected row's agent.
	AgentCopyReply Action = "agent.copy_reply"
	ReplySend      Action = "reply.send"
	ReplyCancel    Action = "reply.cancel"
	ReplyBackspace Action = "reply.backspace"
	ReplyNewline   Action = "reply.newline"
	// AgentFork opens the fork form on the selected row's agent: a new agent
	// on a copy of its conversation, in a new worktree or its directory.
	AgentFork Action = "agent.fork"
	// AnswerLeave stops answering a waiting agent, which agent.reply starts
	// on an agent that waits on someone.
	AnswerLeave Action = "answer.leave"

	// PreviewScrollUp and PreviewScrollDown page the preview back and forth;
	// HelpToggle opens or closes the help view.
	PreviewScrollUp   Action = "preview.scroll_up"
	PreviewScrollDown Action = "preview.scroll_down"
	HelpToggle        Action = "help.toggle"

	// ScreenSwitch moves between the sessions and the automations.
	ScreenSwitch Action = "screen.switch"
	// InboxToggle switches between the inbox and sessions. The All actions
	// mark matching results without toggling marks on hidden agents.
	InboxToggle    Action = "inbox.toggle"
	InboxSeen      Action = "inbox.seen"
	InboxSeenAll   Action = "inbox.seen_all"
	InboxSettleAll Action = "inbox.settle_all"
	InboxSettle    Action = "inbox.settle"
	InboxSnooze    Action = "inbox.snooze"
	InboxPin       Action = "inbox.pin"
	InboxHidden    Action = "inbox.hidden"
	InboxGroup     Action = "inbox.group"
	// FacetMenu filters the list by facet values; SessionsGroup groups the
	// sessions by a facet, and SessionLabel edits a Session's labels.
	FacetMenu     Action = "facet.menu"
	FacetClear    Action = "facet.clear"
	SessionsGroup Action = "sessions.group"
	SessionLabel  Action = "session.label"
	// AutomationPause pauses the selected automation, or resumes a paused
	// one; AutomationDetail switches the detail box between what it is and
	// its latest runs.
	AutomationPause    Action = "automation.pause"
	AutomationRun      Action = "automation.run"
	AutomationRemove   Action = "automation.remove"
	AutomationDetail   Action = "automation.detail"
	AutomationWork     Action = "automation.work"
	AutomationPrevious Action = "automation.previous_run"
	AutomationNext     Action = "automation.next_run"

	// ConfirmRemove and ConfirmKeep answer whether to remove a Session.
	ConfirmRemove Action = "confirm.remove"
	ConfirmKeep   Action = "confirm.keep"

	ChooserPrev   Action = "chooser.prev"
	ChooserNext   Action = "chooser.next"
	ChooserAssign Action = "chooser.assign"
	ChooserCancel Action = "chooser.cancel"

	FormNext       Action = "form.next"
	FormPrev       Action = "form.prev"
	FormChooseNext Action = "form.choose_next"
	FormChoosePrev Action = "form.choose_prev"
	FormSubmit     Action = "form.submit"
	FormCancel     Action = "form.cancel"
	FormBackspace  Action = "form.backspace"
	FormNewline    Action = "form.newline"
)

type actionSpec struct {
	summary string
	// busy actions are refused while a switch, a category move or a create is
	// in flight.
	busy bool
	// removing actions are refused while any Removal is pending, so the
	// picker cannot close or switch away from work still running.
	removing bool
}

var registry = map[Action]actionSpec{
	SelectionUp:             {summary: "Move the selection up one row."},
	SelectionDown:           {summary: "Move the selection down one row."},
	SelectionFirst:          {summary: "Select the first row."},
	SelectionLast:           {summary: "Select the last row."},
	SessionSwitch:           {summary: "Switch the invoking client to the selected Session.", busy: true, removing: true},
	SessionChanges:          {summary: "Open the selected local pane's checkout in the configured diff viewer.", busy: true, removing: true},
	SessionRemove:           {summary: "Ask to confirm, then start a Removal of the selected Session.", busy: true},
	SessionCreate:           {summary: "Create a Session in a home directory, repo or new worktree of any Host, with an agent when given a prompt, and switch to it.", busy: true},
	SessionReassignCategory: {summary: "Move the selected Session to another Category.", busy: true},
	SessionRestore:          {summary: "Rebuild the Sessions the selected Session's Host lost when its multiplexer restarted.", busy: true},
	CategoryNext:            {summary: "Show the next Category.", busy: true},
	CategoryPrev:            {summary: "Show the previous Category.", busy: true},
	SortCycle:               {summary: "Cycle the Sort Order and remember it.", busy: true},
	MetadataRefresh:         {summary: "Refresh metadata for all sessions.", busy: true},
	ReviewOpen:              {summary: "Open the selected Session's review."},
	PickerClose:             {summary: "Close the picker.", busy: true, removing: true},
	FilterBackspace:         {summary: "Delete the last character of the search."},
	FilterFocus:             {summary: "Type into the search."},
	FilterLeave:             {summary: "Leave the search, keeping it, to use single-key commands."},
	WindowsToggle:           {summary: "List the selected Session's windows under it, or fold them."},
	WindowsToggleAll:        {summary: "List the windows of every Session shown, or fold them all."},
	PreviewToggle:           {summary: "Show or hide the preview of the selected row's pane, and remember it; on the automations, the detail box."},
	PreviewText:             {summary: "Preview the terminal or the agent's last reply, and remember it."},
	AgentCopyReply:          {summary: "Copy the last reply of the selected row's agent to the clipboard."},
	AgentReply:              {summary: "Type a message to the selected row's agent, or answer it when it waits on an approval, a question or a dialog.", busy: true},
	SessionRecover:          {summary: "Recover a failed agent launch, or resume a stopped agent, in the selected session.", busy: true},
	AgentRestart:            {summary: "Restart the selected local agent on the same conversation.", busy: true},
	AgentFork:               {summary: "Fork the selected row's agent: start a new agent on a copy of its conversation, in a new worktree branched from its line or in its own directory, and switch to it.", busy: true},
	AnswerLeave:             {summary: "Stop answering the agent; keys go to the picker again."},
	ReplySend:               {summary: "Send the reply to the selected row's agent."},
	ReplyCancel:             {summary: "Close the reply bar."},
	ReplyBackspace:          {summary: "Delete the last character of the reply."},
	ReplyNewline:            {summary: "Start a new line in the reply."},
	PreviewScrollUp:         {summary: "Page the preview back, or the detail box up."},
	PreviewScrollDown:       {summary: "Page the preview forward, back to its newest lines, or the detail box down."},
	HelpToggle:              {summary: "Open or close the help view: every key, the marks' meanings and recent messages."},
	ScreenSwitch:            {summary: "Show the automations, or the sessions again."},
	InboxToggle:             {summary: "Show the inbox of agents that need you, or the sessions again."},
	InboxSeenAll:            {summary: "Mark all matching unread and failed results seen."},
	InboxSettleAll:          {summary: "Settle matching unread, failed and idle agents."},
	InboxSeen:               {summary: "Mark the selected agent seen: it is no longer unread until its next turn."},
	InboxSettle:             {summary: "Settle the selected agent, hiding it until it next changes state, or bring it back."},
	InboxSnooze:             {summary: "Snooze the selected agent for an hour, or end its snooze; it comes back early when it asks."},
	InboxPin:                {summary: "Pin the selected agent first in its group, or unpin it."},
	InboxHidden:             {summary: "Show the snoozed and settled agents, or fold them again."},
	InboxGroup:              {summary: "Group each of the Inbox's attention sections by the next facet, then none."},
	FacetMenu:               {summary: "Filter the list by host, repo, label and other facets."},
	FacetClear:              {summary: "Clear the filter menu's choices."},
	SessionsGroup:           {summary: "Group the sessions by the next facet, then none."},
	SessionLabel:            {summary: "Set or remove a label on the selected Session.", busy: true},
	AutomationPause:         {summary: "Pause the selected automation, or resume it."},
	AutomationRun:           {summary: "Run the selected automation now."},
	AutomationRemove:        {summary: "Ask to confirm, then remove the selected automation."},
	AutomationPrevious:      {summary: "Inspect the previous automation run."},
	AutomationNext:          {summary: "Inspect the next automation run."},
	AutomationWork:          {summary: "Toggle work history without idle polls."},
	AutomationDetail:        {summary: "Show what the selected automation is, or its latest runs."},
	ConfirmRemove:           {summary: "Remove what the confirmation names."},
	ConfirmKeep:             {summary: "Keep what the confirmation names and close it."},
	ChooserPrev:             {summary: "Choose the previous option."},
	ChooserNext:             {summary: "Choose the next option."},
	ChooserAssign:           {summary: "Move the Session to the chosen Category."},
	ChooserCancel:           {summary: "Close the chooser."},
	FormNext:                {summary: "Move to the next field of the new-Session or fork form."},
	FormPrev:                {summary: "Move to the previous field of the new-Session or fork form."},
	FormChooseNext:          {summary: "Choose the next option of the focused field."},
	FormChoosePrev:          {summary: "Choose the previous option of the focused field."},
	FormSubmit:              {summary: "Create the Session and switch to it."},
	FormCancel:              {summary: "Close the new-Session form."},
	FormBackspace:           {summary: "Delete the last character typed."},
	FormNewline:             {summary: "Start a new line in the prompt."},
}

// Registered reports whether action names a user operation.
func Registered(action Action) bool {
	_, ok := registry[action]
	return ok
}

// Actions lists every registered action name in alphabetical order.
func Actions() []Action {
	actions := make([]Action, 0, len(registry))
	for action := range registry {
		actions = append(actions, action)
	}
	sort.Slice(actions, func(i, j int) bool { return actions[i] < actions[j] })
	return actions
}

// Summary is a one-line description of what action does.
func Summary(action Action) string { return registry[action].summary }

// blocked reports whether action must be ignored while an operation is in
// flight (busy) or a Removal is pending (removing).
func blocked(action Action, busy, removing bool) bool {
	spec := registry[action]
	return (busy && spec.busy) || (removing && spec.removing)
}
