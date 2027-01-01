package core

import (
	"slices"
	"strings"
	"testing"
)

// Normal mode's hints, in priority order: the key line's, then the rest of
// the help.
const normalHelp = "⏎ switch  / search  r reply/answer  c new  C changes  F fork the agent  y copy the last reply  tab windows  v preview  t conversation/terminal  x remove  o review  ^u/^d scroll preview  k/j ↑/↓ select  g/G first/last row  n/p l/h →/← ^n/^p ^l/^h next/previous category  w every session's windows  f filter menu  b group by  L labels  m move to a category  U restore sessions after a restart  u recover/resume  R restart and resume agent  M refresh project and review  s sort  a automations  I inbox  q close  ? keys"

const inboxHelp = "S switch  c new  / search  f filter menu  b group by  r reply/answer  e seen  C changes  d settle  E mark all seen  D settle all  z snooze  p pin  H snoozed and settled  M refresh project and review  P/I sessions  v preview  t conversation/terminal  y copy the last reply  ^u/^d scroll preview  k/j ↑/↓ select  g/G first/last row  a automations  q close  ? keys"

const automationsHelp = "␣ pause/resume  r run now  P picker  I inbox  w work history  t definition/runs  x remove  / search  v details  ←/→ inspect run  ^u/^d scroll details  k/j ↑/↓ select  g/G first/last row  q close  ? keys"

const insertHelp = "type to search  ⏎ switch  ↑/↓ select  ^n/^p category  esc normal mode  ^c close"

const todayChooserHelp = "h/l ←/→ choose  ⏎ assign  esc cancel"

func TestDefaultKeymapBindsOnlyRegisteredActions(t *testing.T) {
	for mode, bindings := range DefaultKeymap() {
		for _, binding := range bindings {
			if !Registered(binding.Action) {
				t.Errorf("%s: %q is bound to unregistered action %q", mode, binding.Key, binding.Action)
			}
		}
	}
}

func TestEveryRegisteredActionHasADefaultKey(t *testing.T) {
	bound := make(map[Action]bool)
	for _, bindings := range DefaultKeymap() {
		for _, binding := range bindings {
			bound[binding.Action] = true
		}
	}
	for _, action := range Actions() {
		if !bound[action] {
			t.Errorf("registered action %q has no default key", action)
		}
	}
}

func TestDefaultKeymapIsTodaysKeys(t *testing.T) {
	keymap := DefaultKeymap()
	for _, test := range []struct {
		mode   Mode
		key    string
		action Action
	}{
		{ModeInsert, "up", SelectionUp},
		{ModeInsert, "down", SelectionDown},
		{ModeInsert, "ctrl+n", CategoryNext},
		{ModeInsert, "ctrl+l", CategoryNext},
		{ModeInsert, "right", CategoryNext},
		{ModeInsert, "ctrl+p", CategoryPrev},
		{ModeInsert, "ctrl+h", CategoryPrev},
		{ModeInsert, "left", CategoryPrev},
		{ModeInsert, "backspace", FilterBackspace},
		{ModeInsert, "enter", SessionSwitch},
		{ModeInsert, "esc", FilterLeave},
		{ModeInsert, "ctrl+c", PickerClose},
		{ModeNormal, "j", SelectionDown},
		{ModeNormal, "k", SelectionUp},
		{ModeNormal, "g", SelectionFirst},
		{ModeNormal, "G", SelectionLast},
		{ModeNormal, "n", CategoryNext},
		{ModeNormal, "l", CategoryNext},
		{ModeNormal, "ctrl+n", CategoryNext},
		{ModeNormal, "p", CategoryPrev},
		{ModeNormal, "h", CategoryPrev},
		{ModeNormal, "ctrl+p", CategoryPrev},
		{ModeNormal, "/", FilterFocus},
		{ModeNormal, "enter", SessionSwitch},
		{ModeNormal, "c", SessionCreate},
		{ModeNormal, "C", SessionChanges},
		{ModeNormal, "r", AgentReply},
		{ModeNormal, "F", AgentFork},
		{ModeNormal, "x", SessionRemove},
		{ModeNormal, "m", SessionReassignCategory},
		{ModeNormal, "U", SessionRestore},
		{ModeNormal, "tab", WindowsToggle},
		{ModeNormal, "w", WindowsToggleAll},
		{ModeNormal, "v", PreviewToggle},
		{ModeNormal, "t", PreviewText},
		{ModeNormal, "ctrl+u", PreviewScrollUp},
		{ModeNormal, "ctrl+d", PreviewScrollDown},
		{ModeNormal, "s", SortCycle},
		{ModeNormal, "o", ReviewOpen},
		{ModeNormal, "u", SessionRecover}, {ModeNormal, "R", AgentRestart}, {ModeNormal, "M", MetadataRefresh},
		{ModeNormal, "?", HelpToggle},
		{ModeNormal, "q", PickerClose},
		{ModeNormal, "ctrl+c", PickerClose},
		{ModeNormal, "a", ScreenSwitch},
		{ModeInbox, "S", SessionSwitch},
		{ModeInbox, "c", SessionCreate},
		{ModeInbox, "E", InboxSeenAll},
		{ModeInbox, "D", InboxSettleAll},
		{ModeInbox, "C", SessionChanges},
		{ModeAutomations, "P", ScreenSwitch},
		{ModeAutomations, "a", ScreenSwitch},
		{ModeAutomations, "I", InboxToggle},
		{ModeAutomations, "space", AutomationPause},
		{ModeAutomations, "r", AutomationRun},
		{ModeAutomations, "x", AutomationRemove},
		{ModeAutomations, "t", AutomationDetail},
		{ModeAutomations, "w", AutomationWork},
		{ModeAutomations, "left", AutomationPrevious},
		{ModeAutomations, "right", AutomationNext},
		{ModeAutomations, "/", FilterFocus},
		{ModeAutomations, "j", SelectionDown},
		{ModeAutomations, "q", PickerClose},
		{ModeAutomationFilter, "esc", FilterLeave},
		{ModeAutomationFilter, "enter", FilterLeave},
		{ModeAutomationFilter, "backspace", FilterBackspace},
		{ModeConfirm, "x", ConfirmRemove},
		{ModeConfirm, "enter", ConfirmRemove},
		{ModeConfirm, "esc", ConfirmKeep},
		{ModeConfirm, "n", ConfirmKeep},
		{ModeHelp, "?", HelpToggle},
		{ModeHelp, "q", HelpToggle},
		{ModeCategoryChooser, "h", ChooserPrev},
		{ModeCategoryChooser, "left", ChooserPrev},
		{ModeCategoryChooser, "l", ChooserNext},
		{ModeCategoryChooser, "right", ChooserNext},
		{ModeCategoryChooser, "enter", ChooserAssign},
		{ModeCategoryChooser, "esc", ChooserCancel},
		{ModeCategoryChooser, "ctrl+c", ChooserCancel},
		{ModeCreateForm, "tab", FormNext},
		{ModeCreateForm, "down", FormNext},
		{ModeCreateForm, "shift+tab", FormPrev},
		{ModeCreateForm, "up", FormPrev},
		{ModeCreateForm, "right", FormChooseNext},
		{ModeCreateForm, "left", FormChoosePrev},
		{ModeCreateForm, "backspace", FormBackspace},
		{ModeCreateForm, "enter", FormSubmit},
		{ModeCreateForm, "esc", FormCancel},
		{ModeCreateForm, "ctrl+c", FormCancel},
	} {
		if got, ok := keymap.Lookup(test.mode, test.key); !ok || got != test.action {
			t.Errorf("%s %q = %q, %v; want %q", test.mode, test.key, got, ok, test.action)
		}
	}
	// Typed text is the filter in insert mode, so no letter or symbol is a
	// command there; in normal mode, Esc does nothing.
	for _, mode := range []Mode{ModeInsert, ModeAutomationFilter} {
		for _, binding := range keymap[mode] {
			if len([]rune(binding.Key)) == 1 {
				t.Errorf("%s %q is bound to %q", mode, binding.Key, binding.Action)
			}
		}
	}
	for _, mode := range []Mode{ModeNormal, ModeAutomations} {
		if action, ok := keymap.Lookup(mode, "esc"); ok {
			t.Errorf("%s esc is bound to %q", mode, action)
		}
	}
	if action, ok := keymap.Lookup(ModeInbox, "enter"); ok {
		t.Errorf("inbox Enter is bound to %q", action)
	}
}

// hintLine is mode's hints on one line, as "keys label" items.
func hintLine(keymap Keymap, mode Mode) string {
	var items []string
	for _, hint := range keymap.Hints(mode) {
		items = append(items, strings.TrimSpace(hint.Keys+" "+hint.Label))
	}
	return strings.Join(items, "  ")
}

// The help view lists normal mode's hints by group, so each has a listed one.
func TestEveryNormalHintHasAHelpGroup(t *testing.T) {
	for _, hint := range DefaultKeymap().Hints(ModeNormal) {
		if !slices.Contains(Groups, hint.Group) {
			t.Errorf("%q is in group %q", hint.Label, hint.Group)
		}
	}
}

func TestDefaultKeymapGeneratesTodaysHelp(t *testing.T) {
	keymap := DefaultKeymap()
	if got := hintLine(keymap, ModeNormal); got != normalHelp {
		t.Fatalf("normal help:\n got %q\nwant %q", got, normalHelp)
	}
	if got := hintLine(keymap, ModeAutomations); got != automationsHelp {
		t.Fatalf("automations help:\n got %q\nwant %q", got, automationsHelp)
	}
	if got := hintLine(keymap, ModeInbox); got != inboxHelp {
		t.Fatalf("inbox help:\n got %q\nwant %q", got, inboxHelp)
	}
	if got := hintLine(keymap, ModeInsert); got != insertHelp {
		t.Fatalf("insert help:\n got %q\nwant %q", got, insertHelp)
	}
	if got := hintLine(keymap, ModeCategoryChooser); got != todayChooserHelp {
		t.Fatalf("chooser help:\n got %q\nwant %q", got, todayChooserHelp)
	}
}

func TestReboundKeyDispatchesTheNewActionAndShowsInHelp(t *testing.T) {
	keymap := Keymap{ModeNormal: {
		{Key: "ctrl+q", Action: SessionRemove},
		{Key: "x", Action: SessionSwitch},
		{Key: "esc", Action: PickerClose},
	}}
	if action, ok := keymap.Lookup(ModeNormal, "ctrl+q"); !ok || action != SessionRemove {
		t.Fatalf("ctrl+q = %q, %v", action, ok)
	}
	if action, ok := keymap.Lookup(ModeNormal, "c"); ok {
		t.Fatalf("old key still bound to %q", action)
	}
	if got, want := hintLine(keymap, ModeNormal), "x switch  ^q remove  esc close"; got != want {
		t.Fatalf("help = %q, want %q", got, want)
	}
}

func TestBlockedFollowsTheRegistry(t *testing.T) {
	for _, test := range []struct {
		action         Action
		busy, removing bool
		blocked        bool
	}{
		{SessionSwitch, true, false, true},
		{SessionSwitch, false, true, true},
		{SessionSwitch, false, false, false},
		{PickerClose, false, true, true},
		{SessionRemove, true, false, true},
		{SessionRemove, false, true, false},
		{ReviewOpen, true, true, false},
		{SelectionDown, true, true, false},
		{FilterBackspace, true, true, false},
	} {
		if got := blocked(test.action, test.busy, test.removing); got != test.blocked {
			t.Errorf("blocked(%q, busy=%v, removing=%v) = %v", test.action, test.busy, test.removing, got)
		}
	}
}

// A rebound inbox key shows in the inbox's hints under its new name and no
// longer under the old.
func TestAReboundInboxKeyDrivesItsHint(t *testing.T) {
	keymap := DefaultKeymap()
	keymap[ModeInbox] = []Binding{{"y", InboxSeen}, {"enter", SessionSwitch}}
	got := hintLine(keymap, ModeInbox)
	if !strings.Contains(got, "y seen") || strings.Contains(got, "e seen") || !strings.Contains(got, "⏎ switch") {
		t.Fatalf("hints %q", got)
	}
	if action, ok := keymap.Lookup(ModeInbox, "e"); ok {
		t.Fatalf("the old key still marks: %q", action)
	}
}
