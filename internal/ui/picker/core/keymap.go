package core

import "strings"

// Mode is one input context of a view, each with its own bindings.
type Mode string

const (
	// ModeInsert types into the filter, where the picker opens; ModeNormal
	// takes single keys as commands, as Vim's modes do.
	ModeInsert Mode = "insert"
	ModeNormal Mode = "normal"
	// ModeAutomations and ModeAutomationFilter are normal and insert mode
	// over the automations.
	ModeAutomations      Mode = "automations"
	ModeAutomationFilter Mode = "automation-filter"
	// ModeInbox and ModeInboxFilter are normal and insert mode over the inbox.
	ModeInbox           Mode = "inbox"
	ModeInboxFilter     Mode = "inbox-filter"
	ModeCategoryChooser Mode = "category-chooser"
	ModeFacets          Mode = "facets"
	ModeLabel           Mode = "label"
	ModeComparison      Mode = "comparison"
	ModeRecovery        Mode = "recovery"
	ModeResumeForm      Mode = "resume-form"
	ModeCreateForm      Mode = "create-form"
	ModeForkForm        Mode = "fork-form"
	ModeReply           Mode = "reply"
	// ModeAnswer passes keys to a waiting agent, but the one that leaves.
	ModeAnswer  Mode = "answer"
	ModeConfirm Mode = "confirm"
	ModeHelp    Mode = "help"
)

// Binding maps one key to an action. Keys use Bubble Tea's key strings, such
// as "ctrl+n", "left", "shift+tab" and "h".
type Binding struct {
	Key    string
	Action Action
}

// Keymap lists each Mode's bindings in the order help shows them. A key bound
// twice in one Mode keeps its first binding.
type Keymap map[Mode][]Binding

// DefaultKeymap returns the picker's built-in keys. Each call returns a fresh
// value that a caller may change.
func DefaultKeymap() Keymap {
	return Keymap{
		ModeInsert: {
			{"up", SelectionUp}, {"down", SelectionDown},
			{"ctrl+n", CategoryNext}, {"ctrl+l", CategoryNext}, {"right", CategoryNext},
			{"ctrl+p", CategoryPrev}, {"ctrl+h", CategoryPrev}, {"left", CategoryPrev},
			{"backspace", FilterBackspace},
			{"enter", SessionSwitch},
			{"esc", FilterLeave},
			{"ctrl+c", PickerClose},
		},
		ModeNormal: {
			{"j", SelectionDown}, {"down", SelectionDown}, {"k", SelectionUp}, {"up", SelectionUp},
			{"g", SelectionFirst}, {"G", SelectionLast},
			{"n", CategoryNext}, {"l", CategoryNext}, {"right", CategoryNext}, {"ctrl+n", CategoryNext}, {"ctrl+l", CategoryNext},
			{"p", CategoryPrev}, {"h", CategoryPrev}, {"left", CategoryPrev}, {"ctrl+p", CategoryPrev}, {"ctrl+h", CategoryPrev},
			{"/", FilterFocus},
			{"enter", SessionSwitch},
			{"c", SessionCreate}, {"C", SessionChanges},
			{"r", AgentReply}, {"y", AgentCopyReply},
			{"F", AgentFork}, {"R", AgentRestart}, {"u", SessionRecover},
			{"x", SessionRemove},
			{"m", SessionReassignCategory}, {"U", SessionRestore},
			{"f", FacetMenu}, {"b", SessionsGroup}, {"L", SessionLabel},
			{"tab", WindowsToggle}, {"w", WindowsToggleAll},
			{"v", PreviewToggle}, {"t", PreviewText},
			{"ctrl+u", PreviewScrollUp}, {"pgup", PreviewScrollUp}, {"shift+up", PreviewScrollUp},
			{"ctrl+d", PreviewScrollDown}, {"pgdown", PreviewScrollDown}, {"shift+down", PreviewScrollDown},
			{"s", SortCycle},
			{"o", ReviewOpen},
			{"M", MetadataRefresh},
			{"a", ScreenSwitch},
			{"I", InboxToggle},
			{"?", HelpToggle},
			{"q", PickerClose}, {"ctrl+c", PickerClose},
		},
		ModeInbox: {
			{"j", SelectionDown}, {"down", SelectionDown}, {"k", SelectionUp}, {"up", SelectionUp},
			{"g", SelectionFirst}, {"G", SelectionLast},
			{"S", SessionSwitch}, {"c", SessionCreate}, {"C", SessionChanges},
			{"r", AgentReply}, {"y", AgentCopyReply},
			{"e", InboxSeen}, {"E", InboxSeenAll}, {"d", InboxSettle}, {"D", InboxSettleAll}, {"z", InboxSnooze}, {"p", InboxPin}, {"H", InboxHidden}, {"b", InboxGroup}, {"f", FacetMenu},
			{"v", PreviewToggle}, {"t", PreviewText},
			{"ctrl+u", PreviewScrollUp}, {"pgup", PreviewScrollUp}, {"shift+up", PreviewScrollUp},
			{"ctrl+d", PreviewScrollDown}, {"pgdown", PreviewScrollDown}, {"shift+down", PreviewScrollDown},
			{"M", MetadataRefresh},
			{"a", ScreenSwitch},
			{"P", InboxToggle}, {"I", InboxToggle},
			{"/", FilterFocus}, {"?", HelpToggle},
			{"q", PickerClose}, {"ctrl+c", PickerClose},
		},
		ModeInboxFilter: filterBindings(),
		ModeAutomations: {
			{"j", SelectionDown}, {"down", SelectionDown}, {"k", SelectionUp}, {"up", SelectionUp},
			{"g", SelectionFirst}, {"G", SelectionLast},
			{"/", FilterFocus},
			{"space", AutomationPause},
			{"r", AutomationRun},
			{"x", AutomationRemove},
			{"t", AutomationDetail}, {"w", AutomationWork},
			{"left", AutomationPrevious}, {"right", AutomationNext},
			{"v", PreviewToggle},
			{"ctrl+u", PreviewScrollUp}, {"pgup", PreviewScrollUp}, {"shift+up", PreviewScrollUp},
			{"ctrl+d", PreviewScrollDown}, {"pgdown", PreviewScrollDown}, {"shift+down", PreviewScrollDown},
			{"P", ScreenSwitch}, {"a", ScreenSwitch},
			{"I", InboxToggle},
			{"?", HelpToggle},
			{"q", PickerClose}, {"ctrl+c", PickerClose},
		},
		ModeAutomationFilter: filterBindings(),
		ModeConfirm: {
			{"enter", ConfirmRemove}, {"x", ConfirmRemove},
			{"esc", ConfirmKeep}, {"ctrl+c", ConfirmKeep}, {"n", ConfirmKeep},
		},
		ModeHelp: {
			{"up", SelectionUp}, {"down", SelectionDown},
			{"j", SelectionDown}, {"k", SelectionUp},
			{"esc", HelpToggle}, {"?", HelpToggle}, {"q", HelpToggle}, {"ctrl+c", HelpToggle},
		},
		ModeReply: {
			{"enter", ReplySend},
			{"esc", ReplyCancel}, {"ctrl+c", ReplyCancel},
			{"backspace", ReplyBackspace},
			{"alt+enter", ReplyNewline}, {"shift+enter", ReplyNewline}, {"ctrl+j", ReplyNewline},
			{"up", SelectionUp}, {"down", SelectionDown},
			{"pgup", PreviewScrollUp}, {"pgdown", PreviewScrollDown},
		},
		ModeAnswer: {
			{"ctrl+]", AnswerLeave},
			{"ctrl+u", PreviewScrollUp}, {"ctrl+d", PreviewScrollDown},
		},
		ModeResumeForm: formBindings(),
		ModeRecovery: {
			{"tab", FormNext},
			{"esc", ChooserCancel}, {"ctrl+c", ChooserCancel}, {"k", ChooserPrev}, {"up", ChooserPrev}, {"j", ChooserNext}, {"down", ChooserNext}, {"enter", SessionRecover},
		},
		ModeComparison: {
			{"esc", ChooserCancel}, {"ctrl+c", ChooserCancel},
			{"k", ChooserPrev}, {"up", ChooserPrev},
			{"j", ChooserNext}, {"down", ChooserNext},
			{"enter", SessionChanges},
		},
		ModeCategoryChooser: {
			{"esc", ChooserCancel}, {"ctrl+c", ChooserCancel},
			{"h", ChooserPrev}, {"left", ChooserPrev},
			{"l", ChooserNext}, {"right", ChooserNext},
			{"enter", ChooserAssign},
		},
		ModeFacets: {
			{"j", ChooserNext}, {"down", ChooserNext}, {"k", ChooserPrev}, {"up", ChooserPrev},
			{"space", ChooserAssign}, {"enter", ChooserAssign},
			{"X", FacetClear}, {"b", SessionsGroup},
			{"esc", ChooserCancel}, {"q", ChooserCancel}, {"f", ChooserCancel}, {"ctrl+c", ChooserCancel},
		},
		ModeLabel: {
			{"enter", FormSubmit}, {"backspace", FormBackspace},
			{"esc", FormCancel}, {"ctrl+c", FormCancel},
		},
		ModeCreateForm: formBindings(),
		ModeForkForm:   formBindings(),
	}
}

func filterBindings() []Binding {
	return []Binding{
		{"up", SelectionUp}, {"down", SelectionDown},
		{"backspace", FilterBackspace},
		{"esc", FilterLeave}, {"enter", FilterLeave},
		{"ctrl+c", PickerClose},
	}
}

// formBindings are the default keys of every form, a slice of their own for
// each, so remapping one form leaves the others alone.
func formBindings() []Binding {
	return []Binding{
		{"esc", FormCancel}, {"ctrl+c", FormCancel},
		{"tab", FormNext}, {"down", FormNext}, {"shift+tab", FormPrev}, {"up", FormPrev},
		{"right", FormChooseNext}, {"left", FormChoosePrev},
		{"backspace", FormBackspace},
		{"alt+enter", FormNewline}, {"shift+enter", FormNewline}, {"ctrl+j", FormNewline},
		{"enter", FormSubmit},
	}
}

// Lookup returns the action key is bound to in mode.
func (k Keymap) Lookup(mode Mode, key string) (Action, bool) {
	for _, binding := range k[mode] {
		if binding.Key == key {
			return binding.Action, true
		}
	}
	return "", false
}

func (k Keymap) keys(mode Mode, action Action) []string {
	var keys []string
	for _, binding := range k[mode] {
		if binding.Action == action {
			keys = append(keys, binding.Key)
		}
	}
	return keys
}

// Hint is one key hint: the keys that run an action, compactly, and what the
// action does. Keys is empty for a hint that is only text, such as "type to
// filter".
type Hint struct {
	Keys   string
	Label  string
	Action Action
	// Group names the help view's section the hint is listed under.
	Group string
	// Footer marks a hint the key line shows when it fits, in layout order.
	Footer bool
}

// hintEntry is one hint of a Mode's layout; one with no actions is text.
type hintEntry struct {
	label   string
	group   string
	actions []Action
	// primary shows only the first key of each action.
	primary bool
	footer  bool
}

// The help view's sections.
const (
	GroupMove    = "Move"
	GroupSession = "Session"
	GroupAgent   = "Agent"
	GroupPicker  = "Preview and picker"
)

// Groups are the help view's sections, in the order it lists them.
var Groups = []string{GroupMove, GroupSession, GroupAgent, GroupPicker}

// hintLayouts order each Mode's hints by priority: the key line shows the
// footer ones that fit, first first; the help view lists them all by group.
var hintLayouts = map[Mode][]hintEntry{
	ModeInsert: {
		{label: "type to search"},
		{label: "switch", actions: []Action{SessionSwitch}, footer: true},
		{label: "select", actions: []Action{SelectionUp, SelectionDown}, footer: true},
		{label: "category", actions: []Action{CategoryNext, CategoryPrev}, primary: true, footer: true},
		{label: "normal mode", actions: []Action{FilterLeave}, footer: true},
		{label: "close", actions: []Action{PickerClose}, footer: true},
	},
	ModeNormal: {
		{label: "switch", group: GroupSession, actions: []Action{SessionSwitch}, footer: true},
		{label: "search", group: GroupMove, actions: []Action{FilterFocus}, footer: true},
		{label: "reply/answer", group: GroupAgent, actions: []Action{AgentReply}, footer: true},
		{label: "new", group: GroupSession, actions: []Action{SessionCreate}, footer: true},
		{label: "changes", group: GroupSession, actions: []Action{SessionChanges}, footer: true},
		{label: "fork the agent", group: GroupAgent, actions: []Action{AgentFork}},
		{label: "copy the last reply", group: GroupAgent, actions: []Action{AgentCopyReply}},
		{label: "windows", group: GroupMove, actions: []Action{WindowsToggle}, footer: true},
		{label: "preview", group: GroupPicker, actions: []Action{PreviewToggle}, footer: true},
		{label: "conversation/terminal", group: GroupAgent, actions: []Action{PreviewText}, footer: true},
		{label: "remove", group: GroupSession, actions: []Action{SessionRemove}, footer: true},
		{label: "review", group: GroupSession, actions: []Action{ReviewOpen}, footer: true},
		{label: "scroll preview", group: GroupPicker, actions: []Action{PreviewScrollUp, PreviewScrollDown}, primary: true},
		{label: "select", group: GroupMove, actions: []Action{SelectionUp, SelectionDown}},
		{label: "first/last row", group: GroupMove, actions: []Action{SelectionFirst, SelectionLast}},
		{label: "next/previous category", group: GroupMove, actions: []Action{CategoryNext, CategoryPrev}},
		{label: "every session's windows", group: GroupMove, actions: []Action{WindowsToggleAll}},
		{label: "filter menu", group: GroupPicker, actions: []Action{FacetMenu}, footer: true},
		{label: "group by", group: GroupPicker, actions: []Action{SessionsGroup}},
		{label: "labels", group: GroupSession, actions: []Action{SessionLabel}},
		{label: "move to a category", group: GroupSession, actions: []Action{SessionReassignCategory}},
		{label: "restore sessions after a restart", group: GroupSession, actions: []Action{SessionRestore}},
		{label: "recover/resume", group: GroupAgent, actions: []Action{SessionRecover}, footer: true},
		{label: "restart and resume agent", group: GroupAgent, actions: []Action{AgentRestart}},
		{label: "refresh project and review", group: GroupSession, actions: []Action{MetadataRefresh}},
		{label: "sort", group: GroupPicker, actions: []Action{SortCycle}},
		{label: "automations", group: GroupPicker, actions: []Action{ScreenSwitch}},
		{label: "inbox", group: GroupPicker, actions: []Action{InboxToggle}},
		{label: "close", group: GroupPicker, actions: []Action{PickerClose}, primary: true},
		{label: "keys", group: GroupPicker, actions: []Action{HelpToggle}, primary: true},
	},
	ModeInbox: {
		{label: "switch", actions: []Action{SessionSwitch}, footer: true},
		{label: "new", actions: []Action{SessionCreate}, footer: true},
		{label: "search", actions: []Action{FilterFocus}, footer: true},
		{label: "filter menu", actions: []Action{FacetMenu}, footer: true},
		{label: "group by", actions: []Action{InboxGroup}, footer: true},
		{label: "reply/answer", actions: []Action{AgentReply}, footer: true},
		{label: "seen", actions: []Action{InboxSeen}, footer: true},
		{label: "changes", actions: []Action{SessionChanges}, footer: true},
		{label: "settle", actions: []Action{InboxSettle}, footer: true},
		{label: "mark all seen", actions: []Action{InboxSeenAll}, footer: true},
		{label: "settle all", actions: []Action{InboxSettleAll}, footer: true},
		{label: "snooze", actions: []Action{InboxSnooze}, footer: true},
		{label: "pin", actions: []Action{InboxPin}, footer: true},
		{label: "snoozed and settled", actions: []Action{InboxHidden}, footer: true},
		{label: "refresh project and review", actions: []Action{MetadataRefresh}},
		{label: "sessions", actions: []Action{InboxToggle}, footer: true},
		{label: "preview", actions: []Action{PreviewToggle}},
		{label: "conversation/terminal", actions: []Action{PreviewText}},
		{label: "copy the last reply", actions: []Action{AgentCopyReply}},
		{label: "scroll preview", actions: []Action{PreviewScrollUp, PreviewScrollDown}, primary: true},
		{label: "select", actions: []Action{SelectionUp, SelectionDown}},
		{label: "first/last row", actions: []Action{SelectionFirst, SelectionLast}},
		{label: "automations", actions: []Action{ScreenSwitch}},
		{label: "close", actions: []Action{PickerClose}, primary: true},
		{label: "keys", actions: []Action{HelpToggle}, primary: true},
	},
	ModeAutomations: {
		{label: "pause/resume", actions: []Action{AutomationPause}, footer: true},
		{label: "run now", actions: []Action{AutomationRun}, footer: true},
		{label: "picker", actions: []Action{ScreenSwitch}, primary: true, footer: true},
		{label: "inbox", actions: []Action{InboxToggle}, footer: true},
		{label: "work history", actions: []Action{AutomationWork}},
		{label: "definition/runs", actions: []Action{AutomationDetail}, footer: true},
		{label: "remove", actions: []Action{AutomationRemove}, footer: true},
		{label: "search", actions: []Action{FilterFocus}, footer: true},
		{label: "details", actions: []Action{PreviewToggle}},
		{label: "inspect run", actions: []Action{AutomationPrevious, AutomationNext}, footer: true},
		{label: "scroll details", actions: []Action{PreviewScrollUp, PreviewScrollDown}, primary: true},
		{label: "select", actions: []Action{SelectionUp, SelectionDown}},
		{label: "first/last row", actions: []Action{SelectionFirst, SelectionLast}},
		{label: "close", actions: []Action{PickerClose}, primary: true},
		{label: "keys", actions: []Action{HelpToggle}, primary: true},
	},
	ModeAutomationFilter: filterHints(),
	ModeInboxFilter:      filterHints(),
	ModeReply: {
		{label: "type or paste the reply; a paste keeps its lines"},
		{label: "send", actions: []Action{ReplySend}, footer: true},
		{label: "new line", actions: []Action{ReplyNewline}, primary: true, footer: true},
		{label: "target", actions: []Action{SelectionUp, SelectionDown}, footer: true},
		{label: "cancel", actions: []Action{ReplyCancel}, primary: true, footer: true},
	},
	ModeAnswer: {
		{label: "stop answering", actions: []Action{AnswerLeave}, primary: true, footer: true},
		{label: "scroll screen", actions: []Action{PreviewScrollUp, PreviewScrollDown}, primary: true, footer: true},
		{label: "arrow keys and Enter go to the agent", footer: true},
	},
	ModeConfirm: {
		{label: "remove", actions: []Action{ConfirmRemove}, footer: true},
		{label: "keep", actions: []Action{ConfirmKeep}, primary: true, footer: true},
	},
	ModeResumeForm: {
		{label: "field", actions: []Action{FormNext, FormPrev}, primary: true, footer: true},
		{label: "resume", actions: []Action{FormSubmit}, footer: true},
		{label: "cancel", actions: []Action{FormCancel}, primary: true, footer: true},
	},
	ModeRecovery: {
		{label: "choose", actions: []Action{ChooserPrev, ChooserNext}, footer: true},
		{label: "apply", actions: []Action{SessionRecover}, footer: true},
		{label: "cancel", actions: []Action{ChooserCancel}, primary: true, footer: true},
	},
	ModeComparison: {
		{label: "choose", actions: []Action{ChooserPrev, ChooserNext}, footer: true},
		{label: "open", actions: []Action{SessionChanges}, footer: true},
		{label: "cancel", actions: []Action{ChooserCancel}, primary: true, footer: true},
	},
	ModeCategoryChooser: {
		{label: "choose", actions: []Action{ChooserPrev, ChooserNext}, footer: true},
		{label: "assign", actions: []Action{ChooserAssign}, footer: true},
		{label: "cancel", actions: []Action{ChooserCancel}, primary: true, footer: true},
	},
	ModeCreateForm: {
		{label: "field", actions: []Action{FormNext, FormPrev}, primary: true, footer: true},
		{label: "choose", actions: []Action{FormChoosePrev, FormChooseNext}, footer: true},
		{label: "type to fill or jump", footer: true},
		{label: "paste into a text field; a new line in the prompt", actions: []Action{FormNewline}},
		{label: "create and switch", actions: []Action{FormSubmit}, footer: true},
		{label: "cancel", actions: []Action{FormCancel}, primary: true, footer: true},
	},
	ModeForkForm: {
		{label: "field", actions: []Action{FormNext, FormPrev}, primary: true, footer: true},
		{label: "where", actions: []Action{FormChoosePrev, FormChooseNext}, footer: true},
		{label: "type the name or prompt", footer: true},
		{label: "paste into a text field; a new line in the prompt", actions: []Action{FormNewline}},
		{label: "fork and switch", actions: []Action{FormSubmit}, footer: true},
		{label: "cancel", actions: []Action{FormCancel}, primary: true, footer: true},
	},
	ModeHelp: {
		{label: "scroll", actions: []Action{SelectionUp, SelectionDown}, footer: true},
		{label: "close", actions: []Action{HelpToggle}, primary: true, footer: true},
	},
}

func filterHints() []hintEntry {
	return []hintEntry{
		{label: "type to search"},
		{label: "select", actions: []Action{SelectionUp, SelectionDown}, footer: true},
		{label: "done", actions: []Action{FilterLeave}, footer: true},
		{label: "close", actions: []Action{PickerClose}, footer: true},
	}
}

// Hints lists mode's hints in priority order. A hint whose actions have no
// key in mode is left out; one of text alone is kept.
func (k Keymap) Hints(mode Mode) []Hint {
	var hints []Hint
	for _, entry := range hintLayouts[mode] {
		hint := Hint{Label: entry.label, Group: entry.group, Footer: entry.footer}
		if len(entry.actions) > 0 {
			hint.Action = entry.actions[0]
			if hint.Keys = k.hintKeys(mode, entry); hint.Keys == "" {
				continue
			}
		}
		hints = append(hints, hint)
	}
	return hints
}

// hintKeys joins one action's keys with "/". Several actions under one label
// pair their keys by position, so "↑/↓" and "^n/^p" read as pairs.
func (k Keymap) hintKeys(mode Mode, entry hintEntry) string {
	if len(entry.actions) == 1 {
		var labels []string
		for _, key := range k.keys(mode, entry.actions[0]) {
			labels = append(labels, keyLabel(key))
		}
		if entry.primary {
			labels = labels[:min(len(labels), 1)]
		}
		return strings.Join(labels, "/")
	}
	var columns []string
	for position := 0; !entry.primary || position == 0; position++ {
		var column []string
		for _, action := range entry.actions {
			if keys := k.keys(mode, action); position < len(keys) {
				column = append(column, keyLabel(keys[position]))
			}
		}
		if len(column) == 0 {
			break
		}
		columns = append(columns, strings.Join(column, "/"))
	}
	return strings.Join(columns, " ")
}

// keyLabel is how a key is shown: "^e" for ctrl+e, "⏎" for enter.
func keyLabel(key string) string {
	switch key {
	case "up":
		return "↑"
	case "down":
		return "↓"
	case "left":
		return "←"
	case "right":
		return "→"
	case "enter":
		return "⏎"
	case "backspace":
		return "⌫"
	case "pgup":
		return "pgup"
	case "pgdown":
		return "pgdn"
	case "space":
		return "␣"
	}
	label := strings.NewReplacer("ctrl+", "^", "shift+", "⇧", "alt+", "⌥", "enter", "⏎", "up", "↑", "down", "↓").Replace(key)
	return label
}
