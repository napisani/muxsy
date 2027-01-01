// Package core is the picker's workflow, independent of any view: which
// Sessions are listed and in what order, every host's automations, the screen
// shown and the dialog open over it, and every operation on them. A view
// reads the core, invokes its actions and folds the events they report back
// in; it never reaches a Host directly.
//
// # Screens and modes
//
// The picker shows one Screen (the Sessions, the inbox or the automations)
// and at most one dialog over it takes the keys: the create form, the fork
// form, help, a removal to confirm, the category chooser, an answer or a
// reply, in that order. Mode names the context keys are read in, and Keymap binds them per
// Mode. Each Screen keeps its own insert or normal mode across switches.
//
// # Actions
//
// Every user operation is a named Action; keys, and later Lua and the CLI,
// invoke operations by name. Keymap maps keys to names per Mode. The names,
// each registered with a summary and its blocking policy in actions.go:
//
//	selection.up, selection.down       move the selection
//	selection.first, selection.last    select the first or last row
//	session.switch                     switch the invoking client to a Session
//	session.remove                     start a tracked Removal
//	session.create                     create a Session on a Host and switch to it
//	session.reassign_category          move a Session to another Category
//	session.recover                    recover a failed agent in a Session
//	session.restore                    rebuild the Sessions a Host lost when its multiplexer restarted
//	category.next, category.prev       show the next or previous Category
//	sort.cycle                         cycle and remember the Sort Order
//	metadata.refresh                   refresh Metadata for all Sessions
//	review.open                            open a Session's review
//	picker.close                       close the picker
//	filter.backspace                   edit the filter text
//	filter.focus, filter.leave         type into the filter, or use keys as commands
//	screen.switch                      show the automations, or the Sessions again
//	inbox.toggle                       show the inbox of Agents that need you, or the Sessions again
//	inbox.seen, inbox.settle,          mark the selected Agent seen, settled, snoozed for an hour or pinned;
//	inbox.snooze, inbox.pin            all but seen are undone by the same key
//	inbox.seen_all, inbox.settle_all   mark matching results seen, or settle those and matching idle Agents
//	inbox.hidden                       show the snoozed and settled Agents
//	inbox.group                        group the Inbox by Category within each attention section
//	automation.pause, automation.run   pause or resume an automation, or run it now
//	automation.remove                  remove an automation added through the API
//	automation.work                    show substantive automation runs
//	automation.detail                  show an automation's definition or its runs
//	automation.previous_run, automation.next_run   inspect a run in the history
//	windows.toggle, windows.toggle_all list or fold Sessions' windows
//	preview.toggle, preview.text       show the preview or detail box; terminal or agent reply
//	agent.reply                        type a message to a row's agent
//	agent.copy_reply                   copy a row's agent's last reply
//	agent.fork                         copy a row's agent's conversation into a new agent
//	chooser.*, form.*, reply.*         finish a reassignment, a new Session or a reply
//	confirm.remove, confirm.keep       answer a removal's confirmation
//
// # Operations and events
//
// A Core method that starts an operation records it as in flight and returns
// a Task; running the Task, on any goroutine, does the work and yields a
// typed Event (SwitchFinished, RemovalFinished, CategoryMoved,
// EnrichFinished, SortSaved, AutomationsLoaded, ...). The view hands each Event to Apply on the
// goroutine that owns the Core. Only Apply and the methods that start an
// operation change state, so Tasks may run concurrently with each other and
// with reads. FollowUp is the Task an Event Apply accepted leads to, such as
// listing the automations again after a notice while their screen shows.
//
// The core imports no terminal UI library, so another view can sit on it.
package core
