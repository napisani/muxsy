package picker

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/ui/picker/core"
	"github.com/napisani/muxsy/internal/ui/picker/theme"
	"github.com/napisani/muxsy/internal/ui/present"
)

// Model is the popup view over a core.Core. It keeps only presentation state:
// the filters, the cursors, the scrolling and the footer. Everything it shows
// about Sessions, the screen and dialog open, and every operation, come from
// the core.
type Model struct {
	core     *core.Core
	startup  tea.Cmd
	keymap   core.Keymap
	query    string
	selected core.EntryKey
	// selectedGroup tells apart a row listed under two groups.
	selectedGroup string
	facetCursor   int
	labelText     string
	cursor        int
	offset        int
	width         int
	height        int
	footer        string
	footerTone    footerTone
	createNotice  *core.CreateFinished
	now           func() time.Time
	// updates reports the next change to the Sessions; nil when nothing does.
	updates func() core.Event
	// updatesPaused is set while the footer says updates stopped.
	updatesPaused bool
	styles        *theme.Styles
	themeName     string
	diffCommand   []string
	execDiff      func([]string, api.SessionDiffContext, tea.ExecCallback) tea.Cmd
	diffTarget    func(context.Context, api.SessionDiffParams) (api.SessionDiffContext, error)
	openingDiff   bool
	comparisons   bool
	diffChoice    *comparisonChoice
	recovery      *recoveryMenu
	// previewLoop counts the preview's refresh loops started; the ticks of
	// earlier ones, stopped by hiding it, are ignored.
	previewLoop int
	// previewScroll is how many of the preview's newest lines are paged away.
	previewScroll int
	answerScroll  int
	markdown      *markdown
	// footerSeq counts the messages shown, so a clear meant for one never
	// clears a later one; log keeps the warnings and errors for the help view.
	footerSeq int
	// footerLife is how long a plain or done message stays.
	footerLife time.Duration
	log        []logEntry
	// helpOffset is how far the help view is scrolled.
	helpOffset int
	auto       automationScreen
	inbox      inboxScreen
}

// logEntry is one warning or error, as the help view lists it.
type logEntry struct {
	at   time.Time
	text string
	tone footerTone
}

// logKept is how many warnings and errors the help view lists.
const logKept = 20

// footerLife is how long a plain or done message stays.
const footerLife = 5 * time.Second

// footerExpired clears message seq, unless a newer one replaced it.
type footerExpired struct{ seq int }

// previewTicked asks loop to read the selected row's pane again.
type previewTicked struct{ loop int }

// previewEvery paces the preview's refresh. An agent's reply changes only
// as its turn ends, and finding it may read a long session file.
func (m Model) previewEvery() time.Duration {
	if m.core.PreviewReply() {
		return 2 * time.Second
	}
	return time.Second
}

type footerTone uint8

// A footer message's tone picks its glyph and color, and whether it clears
// itself: done and plain messages clear, warnings, errors and work under way
// stay until the next message.
const (
	footerNormal footerTone = iota
	footerProgress
	footerSuccess
	footerWarning
	footerError
)

// New opens the picker on a core, with the default keys.
func New(c *core.Core) Model {
	m := Model{core: c, keymap: core.DefaultKeymap(), now: time.Now, markdown: &markdown{}, footerLife: footerLife}
	m.selectFirst()
	return m
}

// WithKeymap replaces the default keys.
func (m Model) WithKeymap(keymap core.Keymap) Model {
	m.keymap = keymap
	return m
}

// WithUpdates keeps the rows current: next blocks until the Sessions change
// and reports the change, or returns nil once there will be no more.
func (m Model) WithUpdates(next func() core.Event) Model {
	m.updates = next
	return m
}

// awaitUpdate waits for the next change, off the view's goroutine.
func (m Model) awaitUpdate() tea.Cmd {
	if m.updates == nil {
		return nil
	}
	next := m.updates
	return func() tea.Msg { return next() }
}

// WithWarning shows a startup problem in the footer.
func (m Model) WithWarning(text string) Model {
	m.say(text, footerWarning)
	return m
}

// WithStyles sets the styles the view draws with. Unset, the view uses
// Kanagawa Dragon.
func (m Model) WithStyles(styles theme.Styles) Model {
	m.styles = &styles
	m.markdown = &markdown{}
	return m
}

func (m Model) withTheme(name string) Model {
	if name == m.themeName {
		return m
	}
	m.themeName = name
	if builtin, ok := theme.Builtin(name); ok {
		return m.WithStyles(builtin.Styles())
	}
	return m.WithStyles(defaultStyles)
}

// Init looks up the selected Session's metadata, starts the preview's
// refresh and waits for updates.
func (m Model) Init() tea.Cmd {
	if m.startup != nil || m.core.Screen() != core.ScreenSessions || m.core.Mode() == core.ModeCreateForm {
		return tea.Batch(m.startup, m.awaitUpdate())
	}
	cmd := tea.Batch(m.lookupSelected(), m.awaitUpdate())
	if m.core.PreviewShown() {
		cmd = tea.Batch(cmd, m.loadPreview(), m.tickPreview())
	}
	return cmd
}

// loadPreview reads the selected row's pane, unless the preview is hidden.
func (m Model) loadPreview() tea.Cmd {
	entry, ok := m.selectedEntry()
	if !ok {
		return nil
	}
	return run(m.core.LoadPreview(entry))
}

func (m Model) tickPreview() tea.Cmd {
	loop := m.previewLoop
	return tea.Tick(m.previewEvery(), func(time.Time) tea.Msg { return previewTicked{loop: loop} })
}

// run adapts a core task to a Bubble Tea command: the event it yields is the
// message. A nil task, an operation the core declined, runs nothing.
func run(task core.Task) tea.Cmd {
	if task == nil {
		return nil
	}
	return func() tea.Msg { return task() }
}

// Update handles one message, reads the pane of a row newly selected,
// renders its reply, and keeps a new footer message: logged when it warns,
// cleared later when not.
func (m Model) Update(message tea.Msg) (tea.Model, tea.Cmd) {
	selected, said := m.selectionKey(), m.footerSeq
	next, cmd := m.update(message)
	if next.selectionKey() != selected {
		next.previewScroll = 0
		cmd = tea.Batch(cmd, next.loadPreview())
	}
	if next.footerSeq != said && next.footer != "" {
		cmd = tea.Batch(cmd, next.noted())
	}
	return next, tea.Batch(cmd, next.renderReply(), run(next.core.LoadPromptSkills()))
}

// say shows text on the status line in tone. Every call is a new message,
// with a clear and a log entry of its own, even when its text repeats.
func (m *Model) say(text string, tone footerTone) {
	m.footer, m.footerTone = text, tone
	m.footerSeq++
}

// noted logs the footer's new message when it warns, and returns the clear
// of one that is plain or done.
func (m *Model) noted() tea.Cmd {
	switch m.footerTone {
	case footerWarning, footerError:
		m.log = append(m.log, logEntry{at: m.now(), text: m.footer, tone: m.footerTone})
		m.log = m.log[max(len(m.log)-logKept, 0):]
	case footerNormal, footerSuccess:
		seq := m.footerSeq
		return tea.Tick(m.footerLife, func(time.Time) tea.Msg { return footerExpired{seq: seq} })
	}
	return nil
}

func (m Model) update(message tea.Msg) (Model, tea.Cmd) {
	switch msg := message.(type) {
	case footerExpired:
		if msg.seq == m.footerSeq {
			m.footer, m.footerTone = "", footerNormal
		}
		return m, nil
	case markdownRendered:
		m.markdown.store(msg)
		return m, nil
	case diffResolved:
		return m.launchDiff(msg)
	case diffClosed:
		m.openingDiff = false
		if msg.err != nil {
			m.say(failure("run the diff viewer", msg.err), footerError)
		}
		return m, nil
	case previewTicked:
		if msg.loop != m.previewLoop {
			return m, nil
		}
		if m.answering() {
			return m, tea.Batch(run(m.core.RefreshAnswer()), m.tickPreview())
		}
		if !m.core.PreviewShown() {
			return m, nil
		}
		return m, tea.Batch(m.loadPreview(), m.tickPreview())
	case core.Event:
		entry, _ := m.selectedEntry()
		before, _ := m.core.PreviewOf(entry)
		if !m.core.Apply(msg) {
			return m, nil
		}
		// A new reply opens at its newest lines, wherever the last was paged.
		if after, _ := m.core.PreviewOf(entry); after.Reply != before.Reply {
			m.previewScroll = 0
		}
		next, cmd := m.handleEvent(msg)
		if note, ok := next.core.TakeAnswerNote(); ok {
			next.sayAnswer(note)
		}
		return next, tea.Batch(cmd, run(next.core.FollowUp(msg)))
	case tea.WindowSizeMsg:
		m.width, m.height = msg.Width, msg.Height
		m.clampViewport()
		return m, nil
	case tea.KeyPressMsg:
		if m.recovery != nil {
			return m.updateRecovery(msg)
		}
		if m.diffChoice != nil {
			return m.updateComparison(msg)
		}
		if m.createNotice != nil {
			return m.updateCreateNotice(msg)
		}
		if m.core.HandleSkillKey(msg.String()) {
			m.clampViewport()
			return m, nil
		}
		switch m.core.Mode() {
		case core.ModeCreateForm:
			return m.updateCreateForm(msg)
		case core.ModeForkForm:
			return m.updateForkForm(msg)
		case core.ModeHelp:
			return m.updateHelp(msg)
		case core.ModeConfirm:
			return m.updateConfirm(msg)
		case core.ModeCategoryChooser:
			return m.updateCategoryChooser(msg)
		case core.ModeFacets:
			return m.updateFacetMenu(msg)
		case core.ModeLabel:
			return m.updateLabel(msg)
		case core.ModeReply:
			return m.updateReply(msg)
		case core.ModeAnswer:
			return m.updateAnswer(msg)
		case core.ModeAutomations, core.ModeAutomationFilter:
			return m.updateAutomations(msg)
		case core.ModeInbox, core.ModeInboxFilter:
			return m.updateInbox(msg)
		}
		return m.updateKey(msg)
	case tea.PasteMsg:
		if m.recovery != nil {
			if field := m.recovery.input(); field != nil {
				*field += present.Line(msg.Content)
			}
			return m, nil
		}
		if m.createNotice != nil || m.diffChoice != nil {
			return m, nil
		}
		switch m.core.Mode() {
		case core.ModeCreateForm:
			return m, run(m.core.FormPaste(msg.Content))
		case core.ModeForkForm:
			m.core.ForkPaste(msg.Content)
		case core.ModeReply:
			entry, _ := m.selectedEntry()
			_, _ = m.core.ReplyInput("", msg.Content, entry)
			m.clampViewport()
		case core.ModeAnswer:
			if text := typable(msg.Content); text != "" {
				return m, run(m.core.AnswerText(text))
			}
		}
		return m, nil
	default:
		return m, nil
	}
}

// handleEvent shows an event the core has already folded into its state.
func (m Model) handleEvent(event core.Event) (Model, tea.Cmd) {
	switch msg := event.(type) {
	case core.SkillsLoaded:
		m.clampViewport()
		return m, nil
	case core.AutomationsChanged, core.AutomationsLoaded, core.AutomationActed, core.RunsLoaded:
		return m.automationEvent(msg)
	case core.AgentMarked:
		m.reconcileInbox()
		cmd := m.markedOne(msg)
		return m, cmd
	case core.SnapshotChanged:
		if msg.Preferences != nil {
			m = m.withTheme(msg.Preferences[themePreference])
			m.diffCommand = diffCommandOf(msg.Preferences)
			m.comparisons = msg.Preferences[comparisonsPreference] == "true"
			m.diffChoice = nil
		}
		m.reconcileSelection(m.selected)
		m.followRecovery()
		if m.core.Screen() == core.ScreenInbox {
			m.reconcileInbox()
		}
		if gone, ok := m.core.TakeGone(); ok {
			m.say(gone.Name+" is gone; nothing to remove", footerWarning)
			return m, tea.Batch(m.lookupSelected(), m.awaitUpdate())
		}
		switch {
		case msg.Problem != "":
			m.say(msg.Problem, footerWarning)
			m.updatesPaused = true
		case m.updatesPaused:
			m.say("Live updates resumed", footerSuccess)
			m.updatesPaused = false
		}
		if msg.Preferences != nil {
			m.previewLoop++
			m.previewScroll = 0
			return m, tea.Batch(m.lookupSelected(), m.awaitUpdate(), m.loadPreview(), m.tickIfPreview())
		}
		return m, tea.Batch(m.lookupSelected(), m.awaitUpdate())
	case core.MetadataRefreshed:
		m.reconcileSelection(m.selected)
		if m.core.Idle() {
			switch {
			case msg.Err != nil:
				m.say(failure("refresh metadata", msg.Err), footerWarning)
			case msg.Result.AlreadyRunning:
				m.say("A metadata refresh is already running", footerNormal)
			case msg.Result.Failed > 0:
				m.say(fmt.Sprintf("Metadata: %d of %d sessions failed", msg.Result.Failed, len(msg.Result.Sessions)), footerWarning)
			default:
				m.say("Project and review refreshed", footerSuccess)
			}
		}
		return m, nil
	case core.EnrichFinished:
		m.reconcileSelection(m.selected)
		if msg.Err() != nil {
			if m.core.Idle() {
				m.say("Project and review lookups are unavailable; the picker still works", footerWarning)
			}
		} else if m.footerTone == footerWarning && m.core.Idle() {
			if warning := m.hostWarning(); warning != "" {
				m.say(warning, footerWarning)
			} else {
				m.say("", footerNormal)
			}
		}
		return m, nil
	case core.RestoreFinished:
		tone := footerSuccess
		switch {
		case msg.Failed():
			tone = footerError
		case msg.Warned():
			tone = footerWarning
		}
		m.say(msg.Summary(), tone)
		return m, nil
	case core.ReplyRead:
		switch {
		case msg.Err != nil:
			m.say(failure("read the last reply", msg.Err), footerError)
		case msg.Reply == "":
			m.say("The agent has no reply yet", footerNormal)
		default:
			// The terminal in front of the person has their clipboard, on
			// whichever host the picker runs.
			m.say("Copied the last reply", footerSuccess)
			return m, tea.SetClipboard(msg.Reply)
		}
		return m, nil
	case core.ReviewOpened:
		if msg.Err != nil {
			m.say(failure("open the review", msg.Err), footerError)
		} else {
			m.say("Opened the review", footerSuccess)
		}
		return m, nil
	case core.ActiveCategorySaved:
		if msg.Err != nil && msg.Category == m.core.ActiveCategory() && m.core.Idle() {
			m.say(failure("remember the category", msg.Err), footerError)
		}
		return m, nil
	case core.SortSaved:
		if msg.Err != nil && msg.Order == m.core.SortOrder() && m.core.Idle() {
			m.say(failure("remember the sort", msg.Err), footerError)
		}
		return m, nil
	case core.FacetsSaved:
		if msg.Err != nil {
			m.say(failure("remember the filter", msg.Err), footerError)
		}
		return m, nil
	case core.LabelSaved:
		if msg.Err != nil {
			m.say(failure("set the label", msg.Err), footerError)
		} else {
			m.say("Labelled "+msg.Label, footerSuccess)
		}
		return m, nil
	case core.PreviewSaved:
		if msg.Err != nil && m.core.Idle() {
			m.say(failure("remember the preview setting", msg.Err), footerError)
		}
		return m, nil
	case core.ReplySent:
		m.say(replyOutcome(msg))
		m.previewScroll = 0
		return m, m.loadPreview()
	case core.AnswerSent:
		if msg.Result.Changed || errors.Is(msg.Err, api.ErrScreenChanged) {
			m.answerScroll = 0
		}
		return m, nil
	case core.SwitchFinished:
		if msg.Err != nil {
			m.say(failure("switch", msg.Err), footerError)
			return m, nil
		}
		if msg.Warning != "" {
			m.say(msg.Warning, footerWarning)
			return m, nil
		}
		return m, tea.Quit
	case core.RemovalFinished:
		outcome := msg.Outcome
		if outcome.Refreshed {
			if m.query != "" && len(m.visibleRows()) == 0 && len(outcome.Failures) == 0 {
				m.query = ""
			}
			m.reconcileSelection(m.selected)
		}
		if outcome.Pending > 0 {
			m.setRemovalFooter(outcome.Pending)
		} else if len(outcome.Failures) > 0 {
			m.say("Could not remove: "+strings.Join(outcome.Failures, "; "), footerError)
		} else if len(outcome.Warnings) > 0 {
			m.say("Removed, but hooks warned: "+strings.Join(outcome.Warnings, "; "), footerWarning)
		} else {
			m.say("Removed", footerSuccess)
		}
		return m, nil
	case core.CategoryMoved:
		if msg.Err != nil {
			m.say(failure("move the session", msg.Err), footerError)
			return m, nil
		}
		if msg.Refreshed {
			m.reconcileSelection(m.selected)
		}
		m.say(fmt.Sprintf("Moved to %s", msg.Category), footerSuccess)
		return m, nil
	case core.CreateFinished:
		if msg.Err != nil {
			m.say(failure("create the session", msg.Err), footerError)
			return m, nil
		}
		if len(msg.Warnings) > 0 {
			m.createNotice = &msg
			m.say("", footerNormal)
			return m, nil
		}
		return m, tea.Quit
	case core.RecoveryFinished:
		m.recoveryResult(msg)
		return m, nil
	case core.StoppedRead:
		if entry, ok := m.selectedEntry(); ok && entry.Session.Ref() == msg.Entry.Session.Ref() {
			m.openRecovery(entry, msg.Agents)
		}
		return m, nil
	case core.ResumeFinished:
		switch {
		case msg.Err != nil:
			m.say(failure("resume the agent", msg.Err), footerError)
		case len(msg.Result.Warnings) > 0:
			m.say("Agent resumed with warning: "+strings.Join(msg.Result.Warnings, "; "), footerWarning)
		default:
			m.say("Agent resumed in "+cmp.Or(msg.Result.SessionName, msg.In), footerSuccess)
		}
		return m, nil
	case core.RestartFinished:
		switch {
		case msg.Err != nil:
			m.say(failure("restart the agent", msg.Err), footerError)
		case len(msg.Result.Warnings) > 0:
			m.say("Agent resumed with warning: "+strings.Join(msg.Result.Warnings, "; "), footerWarning)
		default:
			m.say("Agent restarted and resumed", footerSuccess)
		}
		return m, nil
	case core.ForkFinished:
		if msg.Err != nil {
			m.say(failure("fork the agent", msg.Err), footerError)
			return m, nil
		}
		return m, tea.Quit
	}
	return m, nil
}

func (m Model) updateKey(msg tea.KeyPressMsg) (Model, tea.Cmd) {
	mode := m.core.Mode()
	action, bound := m.keymap.Lookup(mode, msg.String())
	if key, merged := escaped(msg); merged && !bound {
		m.core.TypeFilter(false)
		return m.updateKey(key)
	}
	if !bound {
		if typed(&m.query, msg, mode == core.ModeInsert) {
			cmd := m.selectFiltered()
			return m, cmd
		}
		return m, nil
	}
	if m.core.Blocked(action) {
		return m, nil
	}

	switch action {
	case core.SelectionUp:
		m.move(-1)
		return m, m.lookupSelected()
	case core.SelectionDown:
		m.move(1)
		return m, m.lookupSelected()
	case core.SelectionFirst:
		m.move(-m.cursor)
		return m, m.lookupSelected()
	case core.SelectionLast:
		m.move(len(m.entries()))
		return m, m.lookupSelected()
	case core.FilterFocus:
		m.core.TypeFilter(true)
	case core.FilterLeave:
		m.core.TypeFilter(false)
	case core.ScreenSwitch:
		return m.openAutomations()
	case core.InboxToggle:
		return m.openInbox()
	case core.CategoryNext:
		return m, m.moveCategory(1)
	case core.CategoryPrev:
		return m, m.moveCategory(-1)
	case core.WindowsToggle:
		entry, ok := m.selectedEntry()
		if !ok {
			return m, nil
		}
		m.core.ToggleWindows(entry.Session)
		m.reconcileSelection(core.EntryKey{Ref: entry.Session.Ref()})
	case core.WindowsToggleAll:
		selected := m.selected
		m.core.ToggleAllWindows(m.visibleRows())
		m.reconcileSelection(selected)
	case core.HelpToggle:
		m.openHelp()
	case core.PreviewScrollUp:
		m.scrollPreview(1)
	case core.PreviewScrollDown:
		m.scrollPreview(-1)
	case core.PreviewToggle:
		return m.togglePreview()
	case core.PreviewText:
		return m.togglePreviewText()
	case core.AgentCopyReply:
		return m.copyReply()
	case core.AgentReply:
		return m.openReply()
	case core.AgentFork:
		return m.openFork()
	case core.SessionRecover:
		if entry, ok := m.selectedEntry(); ok {
			return m, run(m.core.StoppedOf(entry))
		}
		return m, nil
	case core.AgentRestart:
		entry, ok := m.selectedEntry()
		if !ok {
			return m, nil
		}
		task, err := m.core.RestartAgent(entry)
		if err != nil {
			m.say(failure("restart the agent", err), footerError)
			return m, nil
		}
		m.say("Restarting the agent…", footerProgress)
		return m, run(task)
	case core.SessionRestore:
		// An empty server has no row, and its own host is the one to restore.
		host := ""
		if row, ok := m.selectedRow(); ok {
			host = row.Host
		}
		if policy := m.core.CapabilitiesOf(host); policy != nil && !policy.RestoreSnapshots {
			m.say("Restore snapshots are disabled on this host", footerWarning)
			return m, nil
		}
		m.say("Restoring sessions…", footerProgress)
		return m, run(m.core.Restore(host))
	case core.MetadataRefresh:
		task := m.core.RefreshMetadata()
		if task != nil {
			m.say("Refreshing metadata for all sessions…", footerProgress)
		}
		return m, run(task)
	case core.SortCycle:
		selected := m.selected
		task := m.core.CycleSort()
		m.reconcileSelection(selected)
		return m, run(task)
	case core.ReviewOpen:
		row, ok := m.selectedRow()
		if !ok {
			return m, nil
		}
		if !m.core.Enriched(row.Ref()) {
			m.say("Looking up the review…", footerProgress)
			return m, m.lookupSelected()
		}
		if !row.Metadata.Review.Found() {
			m.say("The session has no review", footerNormal)
			return m, nil
		}
		return m, run(m.core.OpenReview(row.Metadata.Review.URL))
	case core.SessionCreate:
		return m.openCreateForm()
	case core.FacetMenu:
		return m.openFacetMenu(), nil
	case core.SessionsGroup:
		task := m.core.CycleGroup(core.ScreenSessions)
		m.reconcileSelection(m.selected)
		return m, run(task)
	case core.SessionLabel:
		if row, ok := m.selectedRow(); ok {
			m.labelText = ""
			m.say("", footerNormal)
			m.core.EditLabels(row)
		}
	case core.SessionReassignCategory:
		row, ok := m.selectedRow()
		if !ok {
			return m, nil
		}
		m.core.ChooseCategory(row)
		m.say("", footerNormal)
	case core.FilterBackspace:
		if backspaced(&m.query) {
			cmd := m.selectFiltered()
			return m, cmd
		}
	case core.SessionChanges:
		return m.openChanges("")
	case core.SessionSwitch:
		entry, ok := m.selectedEntry()
		if !ok {
			return m, nil
		}
		return m, run(m.core.Switch(entry))
	case core.PickerClose:
		return m, tea.Quit
	case core.SessionRemove:
		entry, ok := m.selectedEntry()
		if !ok {
			return m, nil
		}
		if entry.Window != nil {
			m.say("Select the session's own row to remove it", footerNormal)
			return m, nil
		}
		m.core.AskRemoveSession(entry.Session)
		m.say("", footerNormal)
	}
	return m, nil
}

// togglePreview shows or hides the preview.
func (m Model) togglePreview() (Model, tea.Cmd) {
	m.previewScroll = 0
	task := m.core.TogglePreview()
	m.previewLoop++
	m.clampViewport()
	if !m.core.PreviewShown() {
		return m, run(task)
	}
	return m, tea.Batch(run(task), m.loadPreview(), m.tickPreview())
}

// togglePreviewText switches the preview between the terminal and the agent's
// last reply.
func (m Model) togglePreviewText() (Model, tea.Cmd) {
	m.previewScroll = 0
	task := m.core.TogglePreviewText()
	return m, tea.Batch(run(task), m.loadPreview())
}

// openReply opens the reply bar on the selected row's agent, or answers it
// when it waits.
func (m Model) openReply() (Model, tea.Cmd) {
	entry, ok := m.selectedEntry()
	if !ok {
		return m, nil
	}
	if task, ok := m.core.OpenAnswer(entry); ok {
		m.answerScroll = 0
		m.say("", footerNormal)
		// The screen refreshes while answering, the preview shown or not.
		m.previewLoop++
		return m, tea.Batch(run(task), m.tickPreview())
	}
	if err := m.core.OpenReply(entry); err != nil {
		m.say("Cannot reply: "+err.Error(), footerWarning)
		return m, nil
	}
	m.say("", footerNormal)
	return m, nil
}

// escaped is the key of an Esc and a key a terminal merged into one alt key,
// as tmux does with keys typed within its escape-time.
func escaped(msg tea.KeyPressMsg) (tea.KeyPressMsg, bool) {
	key := msg.Key()
	if key.Mod&tea.ModAlt == 0 {
		return msg, false
	}
	key.Mod &^= tea.ModAlt
	if key.Text == "" && unicode.IsPrint(key.Code) {
		key.Text = string(key.Code)
		if key.Mod&tea.ModShift != 0 && key.ShiftedCode != 0 {
			key.Text, key.Mod = string(key.ShiftedCode), key.Mod&^tea.ModShift
		}
	}
	return tea.KeyPressMsg(key), true
}

// step moves the selection of the list on show.
func (m Model) step(delta int) (Model, tea.Cmd) {
	if m.core.Screen() == core.ScreenInbox {
		m.moveInbox(m.inbox.cursor + delta)
		return m, nil
	}
	m.move(delta)
	return m, m.lookupSelected()
}

// updateReply edits the open reply; the selection still moves, and the
// reply goes to the agent of the row selected when it is sent.
func (m Model) updateReply(msg tea.KeyPressMsg) (Model, tea.Cmd) {
	m.say("", footerNormal)
	action, bound := m.keymap.Lookup(core.ModeReply, msg.String())
	switch action {
	case core.SelectionUp:
		return m.step(-1)
	case core.SelectionDown:
		return m.step(1)
	case core.PreviewScrollUp:
		m.scrollPreview(1)
		return m, nil
	case core.PreviewScrollDown:
		m.scrollPreview(-1)
		return m, nil
	}
	text := ""
	if !bound {
		if text = msg.Key().Text; text == "" {
			return m, nil
		}
	}
	entry, _ := m.selectedEntry()
	task, err := m.core.ReplyInput(action, text, entry)
	m.clampViewport()
	if err != nil {
		m.say(err.Error(), footerWarning)
		return m, nil
	}
	if task != nil {
		m.say("Sending…", footerProgress)
	}
	return m, run(task)
}

// updateAnswer passes a key to the agent being answered, but the one that
// stops answering.
func (m Model) updateAnswer(msg tea.KeyPressMsg) (Model, tea.Cmd) {
	action, _ := m.keymap.Lookup(core.ModeAnswer, msg.String())
	switch action {
	case core.AnswerLeave:
		m.core.CloseAnswer()
		m.say("Stopped answering", footerNormal)
		m.previewLoop++
		if m.core.PreviewShown() {
			return m, tea.Batch(m.loadPreview(), m.tickPreview())
		}
		return m, nil
	case core.PreviewScrollUp:
		m.scrollAnswer(1)
		return m, nil
	case core.PreviewScrollDown:
		m.scrollAnswer(-1)
		return m, nil
	}
	keys := answerKeys(msg)
	if len(keys) == 0 {
		return m, nil
	}
	m.say("", footerNormal)
	return m, run(m.core.AnswerKeys(keys...))
}

func (m *Model) scrollAnswer(pages int) {
	answering, _ := m.core.Answer()
	rows := m.answerHeight() - 2
	hidden := max(len(m.answerLines(answering, m.width))-rows, 0)
	m.answerScroll = min(max(min(m.answerScroll, hidden)+pages*max(rows-1, 1), 0), hidden)
}

// answerNames are the keys passed to an agent by their agent.input names.
var answerNames = map[string]string{
	"enter": "Enter", "esc": "Escape", "tab": "Tab", "shift+tab": "BTab", "space": "Space", "backspace": "BSpace",
	"up": "Up", "down": "Down", "left": "Left", "right": "Right", "home": "Home", "end": "End", "pgup": "PageUp", "pgdown": "PageDown",
}

// answerKeys are what a key press is to the agent being answered, as
// agent.input names keys; none for a control key, which it never passes on.
func answerKeys(msg tea.KeyPressMsg) []string {
	var keys []string
	if unmerged, merged := escaped(msg); merged {
		keys, msg = []string{"Escape"}, unmerged
	}
	if name, ok := answerNames[msg.String()]; ok {
		return append(keys, name)
	}
	key := msg.Key()
	if key.Text == "" || key.Mod&^tea.ModShift != 0 {
		return nil
	}
	for _, r := range key.Text {
		keys = append(keys, string(r))
	}
	return keys
}

// sayAnswer shows what an answer's latest event means.
func (m *Model) sayAnswer(note core.AnswerNote) {
	switch note.Kind {
	case core.NoteUnchanged:
		m.say("The screen did not change", footerNormal)
	case core.NoteMovedOn:
		m.say("The agent's screen changed; look again. Keys pressed since were dropped", footerWarning)
	case core.NoteNoLongerWaits:
		m.say(note.Agent+" no longer waits; stopped answering", footerNormal)
	case core.NoteUnreadable:
		m.say(failure("read the agent's screen", note.Err), footerError)
	case core.NoteFailed:
		m.say(failure("answer the agent", note.Err), footerError)
	}
}

// typable is pasted text as agent.input types it: on one line, without the
// control characters it refuses, so a trailing newline submits nothing.
func typable(pasted string) string {
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsPrint(r) {
			return r
		}
		return ' '
	}, pasted))
}

// answering reports whether a waiting agent is being answered.
func (m Model) answering() bool {
	_, open := m.core.Answer()
	return open
}

// updateHelp scrolls or closes the help view; the view clamps the scroll.
func (m Model) updateHelp(msg tea.KeyPressMsg) (Model, tea.Cmd) {
	action, _ := m.keymap.Lookup(core.ModeHelp, msg.String())
	switch action {
	case core.SelectionUp:
		m.helpOffset = max(m.helpOffset-1, 0)
	case core.SelectionDown:
		m.helpOffset = min(m.helpOffset+1, max(len(m.helpLines(m.width))-m.helpPage(), 0))
	case core.HelpToggle:
		m.core.CloseHelp()
	}
	return m, nil
}

// openHelp opens the help view at its top.
func (m *Model) openHelp() {
	m.core.OpenHelp()
	m.helpOffset = 0
}

// updateConfirm answers whether to remove the Session or automation it names.
func (m Model) updateConfirm(msg tea.KeyPressMsg) (Model, tea.Cmd) {
	action, _ := m.keymap.Lookup(core.ModeConfirm, msg.String())
	switch action {
	case core.ConfirmKeep:
		m.core.KeepPending()
	case core.ConfirmRemove:
		pending, _ := m.core.Pending()
		task := m.core.ConfirmPending()
		switch {
		case task == nil:
			return m, nil
		case pending.Automation != nil:
			m.say("Removing "+pending.Automation.Address+"…", footerProgress)
		default:
			m.setRemovalFooter(len(m.core.Removing()))
		}
		return m, run(task)
	}
	return m, nil
}

// confirmQuestion is what the status line asks of a removal waiting to be
// confirmed.
func (m Model) confirmQuestion() string {
	pending, _ := m.core.Pending()
	if pending.Automation != nil {
		return "Remove " + pending.Automation.Address + "? It will not run again."
	}
	if pending.Session != nil {
		return m.removalQuestion(*pending.Session)
	}
	return ""
}

// scrollPreview pages the preview back (pages above zero) or forward, no
// further than its oldest line or its newest.
func (m *Model) scrollPreview(pages int) {
	entry, ok := m.selectedEntry()
	if !ok {
		return
	}
	_, box := m.layout(m.listLen())
	width := m.previewWidth()
	rows := box - 2 - len(m.previewFacts(entry, width+4, box))
	if rows < 2 {
		return
	}
	hidden := len(m.previewLines(entry, width)) - rows
	m.previewScroll = min(max(m.previewScroll+pages*(rows-1), 0), max(hidden, 0))
}

// replyOutcome says how far a reply got while it was followed.
func replyOutcome(sent core.ReplySent) (string, footerTone) {
	to := sent.Kind + " in " + sent.Session
	switch {
	case errors.Is(sent.Err, context.DeadlineExceeded):
		return failure("send the reply", sent.Err) + "; it may be queued already, so check before r sends it again", footerError
	case sent.Err != nil:
		return failure("send the reply", sent.Err) + "; r brings it back", footerError
	case sent.Following != nil:
		return failure("follow the reply to "+to, sent.Following) + "; `muxsy agent wait " + sent.Send.ID + "` follows it", footerWarning
	case sent.Send.State == api.SendSubmitted:
		return "Sent to " + to, footerSuccess
	case sent.Send.State == api.SendHeld:
		return "Queued for " + to + " (" + sent.Send.Reason + "); it goes in once it can", footerWarning
	case sent.Send.State == api.SendIndeterminate:
		return "The reply may not have reached " + to + ": " + sent.Send.Reason, footerWarning
	case sent.Send.State == api.SendDropped:
		return "The reply was not delivered to " + to + ": " + sent.Send.Reason, footerError
	}
	return "Still delivering to " + to + "; `muxsy agent wait " + sent.Send.ID + "` follows it", footerWarning
}

func (m Model) updateCategoryChooser(msg tea.KeyPressMsg) (Model, tea.Cmd) {
	action, _ := m.keymap.Lookup(core.ModeCategoryChooser, msg.String())
	switch action {
	case core.ChooserCancel:
		m.core.CancelChoice()
	case core.ChooserPrev:
		m.core.MoveChoice(-1)
	case core.ChooserNext:
		m.core.MoveChoice(1)
	case core.ChooserAssign:
		m.say("Moving category…", footerProgress)
		return m, run(m.core.AssignChoice())
	}
	return m, nil
}

func (m Model) lookupSelected() tea.Cmd {
	row, ok := m.selectedRow()
	if !ok || m.core.Enriched(row.Ref()) {
		return nil
	}
	return run(m.core.Enrich(row, false))
}

func (m *Model) selectFiltered() tea.Cmd {
	previous := m.selected.Ref
	m.selectFirst()
	if m.selected.Ref == previous {
		return nil
	}
	return m.lookupSelected()
}

func (m *Model) selectFirst() {
	entries := m.entries()
	m.cursor, m.offset = 0, 0
	if len(entries) == 0 {
		m.selected = core.EntryKey{}
		return
	}
	m.selected, m.selectedGroup = entries[0].Key(), entries[0].Group
}

// reconcileSelection selects preferred again, or the row of its Session when
// its window is no longer listed, else the row now under the cursor.
func (m *Model) reconcileSelection(preferred core.EntryKey) {
	entries := m.entries()
	if len(entries) == 0 {
		m.selected, m.cursor, m.offset = core.EntryKey{}, 0, 0
		return
	}
	for _, wanted := range []core.EntryKey{preferred, {Ref: preferred.Ref}} {
		found := -1
		for i, entry := range entries {
			// The same row under another group only stands in for this one.
			if entry.Key() == wanted && (found < 0 || entry.Group == m.selectedGroup) {
				found = i
			}
		}
		if found >= 0 {
			m.selected, m.selectedGroup, m.cursor = wanted, entries[found].Group, found
			m.clampViewport()
			return
		}
	}
	if m.cursor >= len(entries) {
		m.cursor = len(entries) - 1
	}
	if m.cursor < 0 {
		m.cursor = 0
	}
	m.selected, m.selectedGroup = entries[m.cursor].Key(), entries[m.cursor].Group
	m.clampViewport()
}

func (m *Model) move(delta int) {
	entries := m.entries()
	if len(entries) == 0 {
		return
	}
	m.cursor += delta
	if m.cursor < 0 {
		m.cursor = 0
	}
	if m.cursor >= len(entries) {
		m.cursor = len(entries) - 1
	}
	m.selected, m.selectedGroup = entries[m.cursor].Key(), entries[m.cursor].Group
	m.clampViewport()
}

func (m *Model) moveCategory(delta int) tea.Cmd {
	task := m.core.MoveCategory(delta)
	m.selectFirst()
	return run(task)
}

func (m *Model) clampViewport() {
	if m.core.Screen() == core.ScreenInbox {
		m.clampInbox()
	}
	lines := sessionLines(m.entries())
	page, _ := m.layout(len(lines))
	m.offset = scrolledTo(lines, m.cursor, m.offset, page)
}

// The chrome is the header, the filter, the column headings, the status
// line and the key line. The preview is drawn only when it has room for
// minPreviewHeight rows, borders included, beside as many for the list.
const (
	chromeHeight     = 5
	minPreviewHeight = 6
)

// listLen is how many lines the list on show has, which sizes the preview
// under it.
func (m Model) listLen() int {
	if m.core.Screen() == core.ScreenInbox {
		return len(m.inboxLines(m.inboxRows()))
	}
	return len(sessionLines(m.entries()))
}

// besideWidth is the narrowest popup that puts the preview beside the list
// rather than under it: below it, a table and a terminal side by side are
// each too narrow to read.
const besideWidth = 120

// columns splits the width between the list and, beside it, the preview,
// with a column between; preview is zero when the preview sits under the
// list or is hidden. The automations screen keeps its details under its list.
func (m Model) columns() (list, preview int) {
	width := m.width
	if width <= 0 {
		width = 80
	}
	shown := m.core.PreviewShown()
	space := m.height - chromeHeight - m.extraStatusRows()
	if !shown || width < besideWidth || space < minPreviewHeight || m.core.Screen() == core.ScreenAutomations {
		return width, 0
	}
	list = width * 9 / 20
	return list, width - list - 1
}

// layout splits the rows under the chrome between the list and the
// preview's box: under the list, the list gets the rows of its entries up to
// half of them; beside it, the list gets every row and the box their height
// and the column headings'. box is zero when the preview is hidden or has no
// room.
func (m Model) layout(entries int) (page, box int) {
	shown := m.core.PreviewShown()
	if _, preview := m.columns(); preview > 0 {
		space := m.height - chromeHeight - m.extraStatusRows()
		return space, space + 1
	}
	if m.core.Screen() == core.ScreenInbox {
		return m.inboxSplit(entries, shown)
	}
	return m.split(entries, shown)
}

// beside sets right to the right of left, which is padded or cut to
// leftWidth, a column apart.
func beside(left []string, leftWidth int, right []string) []string {
	lines := make([]string, max(len(left), len(right)))
	for index := range lines {
		line := ""
		if index < len(left) {
			line = ansi.Truncate(left[index], leftWidth, "")
		}
		// A style the row left open must not run into the preview.
		line += "\x1b[0m" + strings.Repeat(" ", max(leftWidth-ansi.StringWidth(line), 0)) + " "
		if index < len(right) {
			line += right[index]
		}
		lines[index] = line
	}
	return lines
}

// inboxSplit divides the rows under the chrome between the inbox's lines and
// the preview under it. The list is what the inbox is for, so it takes up to
// two thirds, leaving the preview its minimum, where the sessions' list takes
// at most half.
func (m Model) inboxSplit(lines int, shown bool) (page, box int) {
	space := m.height - chromeHeight - m.extraStatusRows()
	if space < 1 {
		return 1, 0
	}
	if !shown || space < 2*minPreviewHeight {
		return space, 0
	}
	page = min(max(lines, 1), space*2/3, space-minPreviewHeight)
	return page, space - page
}

// extraStatusRows are the rows beyond one that the status line takes: the
// reply bar grows as the reply wraps.
func (m Model) extraStatusRows() int {
	if m.core.Mode() != core.ModeReply {
		return 0
	}
	draft, _ := m.core.Draft()
	width := m.width
	if width <= 0 {
		width = 80
	}
	return len(m.replyBar(draft, width)) - 1
}

// split divides the rows under the chrome between a list of rows rows and,
// when shown, a box under it.
func (m Model) split(rows int, shown bool) (page, box int) {
	space := m.height - chromeHeight - m.extraStatusRows()
	if space < 1 {
		return 1, 0
	}
	if !shown || space < 2*minPreviewHeight {
		return space, 0
	}
	page = min(max(rows, 1), space/2)
	return page, space - page
}

// typed adds the text of a key no binding takes to query while typing into
// it, and reports whether it did.
func typed(query *string, msg tea.KeyPressMsg, typing bool) bool {
	text := msg.Key().Text
	if text == "" || !typing {
		return false
	}
	*query += text
	return true
}

// backspaced deletes query's last character, and reports whether it had one.
func backspaced(query *string) bool {
	if *query == "" {
		return false
	}
	_, size := utf8.DecodeLastRuneInString(*query)
	*query = (*query)[:len(*query)-size]
	return true
}

// visibleRows are the Sessions the filter shows.
func (m Model) visibleRows() []api.Session {
	return core.FilterRows(m.core.SessionRows(), m.query, m.core.Tag)
}

// entries are the rows listed: each Session the filter shows, and the
// windows unfolded under it.
func (m Model) entries() []core.Entry {
	return m.sessionEntries()
}

func (m Model) selectedEntry() (core.Entry, bool) {
	if m.core.Screen() == core.ScreenInbox {
		return m.inboxEntry()
	}
	entries := m.entries()
	if m.cursor < 0 || m.cursor >= len(entries) {
		return core.Entry{}, false
	}
	return entries[m.cursor], true
}

// selectionKey names the selected row across updates: a new one has its pane
// read.
func (m Model) selectionKey() core.EntryKey {
	if m.core.Screen() == core.ScreenInbox {
		entry, _ := m.inboxEntry()
		return entry.Key()
	}
	return m.selected
}

// selectedRow is the selected row's Session, the one a window row is under.
func (m Model) selectedRow() (api.Session, bool) {
	entry, ok := m.selectedEntry()
	return entry.Session, ok
}

// hostWarning names every remote Host whose link is down.
func (m Model) hostWarning() string {
	var failures []string
	for _, state := range m.core.HostStates() {
		if state.Err != "" {
			failures = append(failures, string(state.Name)+": "+state.Err)
		}
	}
	if len(failures) == 0 {
		return ""
	}
	return strings.Join(failures, "; ")
}

func (m *Model) setRemovalFooter(count int) {
	if count == 1 {
		m.say("Removing 1 session…", footerProgress)
	} else {
		m.say(fmt.Sprintf("Removing %d sessions…", count), footerProgress)
	}
}

var _ tea.Model = Model{}
