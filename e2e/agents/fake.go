package agents

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/charmbracelet/x/ansi"
	"golang.org/x/term"
)

// The scenario a prompt asks of a fake, by the directives in its text:
//
//	[slow 3s]  work three seconds before answering
//	[ask]      ask approval for an action first: Enter or 1 approves, Escape denies
//	[question] ask which file to use first: Up and Down move, Enter or a
//	           digit chooses, Escape declines
//	[dialog]   first show a dialog the program reports nothing of, as a
//	           plugin's would, answered as a question is
//
// A fake started in a directory holding .fake-trust first asks whether to
// trust it, and reports nothing of the question or its answer.
//
//	[fail]     end the turn with an error
//	[shell C]  run sh -c C first, as an agent's shell tool would: a child of
//	           the agent's process
//
// Anything else gets the answer "ok: " and the prompt's first line, without
// the directives, then what a question or dialog chose, as "(chose X)", and
// what a command printed, as "(shell: ...)" on one line.
var directive = regexp.MustCompile(`\[(slow [0-9.]+s|ask|question|dialog|fail|shell [^\]]+)\]`)

// What a question, a dialog and the question on starting in a directory
// holding .fake-trust ask.
var (
	QuestionDialog = Dialog{Question: "Which file should I use?", Options: []string{"probe.txt", "other.txt", "skip"}}
	PluginDialog   = Dialog{Question: "Deploy: where to?", Options: []string{"staging", "production"}}
	TrustDialog    = Dialog{Question: "Do you trust this folder?", Options: []string{"Yes, I trust this folder", "No, exit"}}
)

// State is where a fake's session stands.
type State int

const (
	Idle State = iota
	Working
	// Asking is an approval dialog on screen; Questioning a question;
	// Choosing a dialog the program reports nothing of.
	Asking
	Questioning
	Choosing
)

// Dialog is what a question or a dialog asks, its options, and the one the
// cursor is on.
type Dialog struct {
	Question string
	Options  []string
	Cursor   int
}

// Line is one row of a fake's conversation.
type Line struct {
	Kind LineKind
	Text string
}

type LineKind int

const (
	Prompt LineKind = iota
	Reply
	// Done ends a turn, however it ended; Note is anything else the program
	// prints, such as a denial.
	Done
	Note
)

// Event is a moment the real program reports to muxsy: through its hooks,
// or its extension.
type Event struct {
	Name string
	// Turn names the turn, in the program's own form.
	Turn   string
	Prompt string
	Tool   string
	// Reply is the turn's answer, on its end.
	Reply string
}

// The events the engine reports; each program maps them to its own.
const (
	EventStart     = "start"
	EventSubmit    = "submit"
	EventTool      = "tool"
	EventAsk       = "ask"
	EventApproved  = "approved"
	EventDenied    = "denied"
	EventQuestion  = "question"
	EventAnswered  = "answered"
	EventReply     = "reply"
	EventFail      = "fail"
	EventInterrupt = "interrupt"
	EventExit      = "exit"
)

// Program is what each fake does its own way.
type Program struct {
	Name string
	// Draw is the screen for the session as it stands: rows, and the
	// cursor's column and row.
	Draw func(s *Session) (rows []string, x, y int)
	// Report tells muxsy of an event as the real program does.
	Report func(s *Session, event Event)
	// Record appends to the session file what role, "user" or "assistant",
	// said, or for "tool" the shell command the turn ran.
	Record func(s *Session, role, text string)
	// Interrupted changes the session as the real program does when Escape
	// interrupts a turn; the engine reports the interrupt first.
	Interrupted func(s *Session)
	// Command answers a command that prints and exits, as listing models
	// does, and reports whether args are one; nil answers none.
	Command   func(args []string) (string, bool)
	Resume    func(args []string) (id, transcript string)
	QuitText  string
	QuitCtrlD int
	// Think is how long a turn shows itself working before it does anything
	// its prompt asks, as a cloud session's does while its machine starts.
	Think time.Duration
}

// Session is one run of a fake.
type Session struct {
	program Program
	// ID is the program's session id; Dir the directory it runs in; Turns
	// counts the turns submitted.
	ID         string
	Dir        string
	ResumeFile string
	Turns      int
	// Cols and Rows are the terminal's size.
	Cols, Rows int

	drawing sync.Mutex
	mu      sync.Mutex
	// Draft is what is typed in the composer.
	Draft   []rune
	Log     []Line
	State   State
	Started time.Time
	// Exiting is a first Ctrl-C on an empty composer, which a second
	// confirms.
	Exiting bool
	// Choice is the dialog on screen; Frame counts the spinner's frames,
	// which turn while the session works, as each real program's do.
	Choice Dialog
	Frame  int
	// answers takes the option a dialog's answer chose, -1 for none;
	// interrupts the Escape that interrupts a turn.
	answers    chan int
	interrupts chan struct{}
	// ending is closed once a turn whose end was reported leaves the session
	// idle.
	ending chan struct{}
	out    *os.File
	exited chan struct{}
}

// Run is a fake's main: it records its arguments, reports the session's
// start, and runs until the user exits it. It fails only when it cannot
// take the terminal.
func Run(program Program) error {
	if program.Command != nil {
		if out, ok := program.Command(os.Args[1:]); ok {
			_, err := fmt.Fprint(os.Stdout, out)
			return err
		}
	}
	recordArgs(program.Name)
	session := &Session{
		program: program, ID: NewID(), State: Idle, out: os.Stdout,
		answers: make(chan int, 1), interrupts: make(chan struct{}, 1), exited: make(chan struct{}),
	}
	if program.Resume != nil {
		if id, transcript := program.Resume(os.Args[1:]); id != "" {
			session.ID, session.ResumeFile = id, transcript
		}
	}
	session.Dir, _ = os.Getwd()
	session.measure()
	saved, err := term.MakeRaw(int(os.Stdin.Fd()))
	if err != nil {
		return err
	}
	restore := func() { _ = term.Restore(int(os.Stdin.Fd()), saved) }
	defer restore()
	// Bracketed paste, as the real programs enable it.
	fmt.Fprint(session.out, "\x1b[?2004h")
	program.Report(session, Event{Name: EventStart})
	session.draw()
	if _, err := os.Stat(filepath.Join(session.Dir, ".fake-trust")); err == nil {
		go session.trust()
	}
	keys := make(chan key)
	go readKeys(os.Stdin, keys)
	resized := make(chan os.Signal, 1)
	signal.Notify(resized, syscall.SIGWINCH)
	for {
		select {
		case <-resized:
			session.measure()
			session.draw()
		case <-session.exited:
			fmt.Fprint(session.out, "\x1b[?2004l\x1b[2J\x1b[H")
			return nil
		case k, ok := <-keys:
			if !ok {
				return nil
			}
			session.press(k)
		}
	}
}

// measure reads the terminal's size.
func (s *Session) measure() {
	cols, rows, _ := term.GetSize(int(os.Stdout.Fd()))
	if cols == 0 {
		cols, rows = 120, 40
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Cols, s.Rows = cols, rows
}

// NewID is a session or turn id.
func NewID() string {
	random := make([]byte, 8)
	_, _ = rand.Read(random)
	return hex.EncodeToString(random)
}

// recordArgs keeps the fake's arguments where a test can read them:
// $MUXSY_E2E_AGENTS/<program>.<pid>.json.
func recordArgs(name string) {
	dir := os.Getenv("MUXSY_E2E_AGENTS")
	if dir == "" {
		return
	}
	data, _ := json.Marshal(os.Args[1:])
	_ = os.MkdirAll(dir, 0o700)
	_ = os.WriteFile(filepath.Join(dir, name+"."+strconv.Itoa(os.Getpid())+".json"), data, 0o600)
}

// press handles one key.
func (s *Session) press(k key) {
	s.mu.Lock()
	ending := s.ending
	s.mu.Unlock()
	if ending != nil {
		<-ending
	}
	s.mu.Lock()
	state := s.State
	s.mu.Unlock()
	switch {
	case state == Asking:
		switch k.name {
		case "enter", "1":
			s.answers <- 0
		case "escape":
			s.answers <- -1
		}
		return
	case state == Questioning || state == Choosing:
		s.choose(k)
		return
	case state == Working:
		if k.name == "escape" {
			select {
			case s.interrupts <- struct{}{}:
			default:
			}
		}
		return
	}
	s.mu.Lock()
	switch k.name {
	case "enter":
		if len(s.Draft) > 0 {
			prompt := string(s.Draft)
			s.Draft = nil
			s.mu.Unlock()
			if prompt == s.program.QuitText {
				s.program.Report(s, Event{Name: EventExit})
				close(s.exited)
				return
			}
			s.submit(prompt)
			return
		}
	case "ctrl+d":
		if len(s.Draft) == 0 && (s.program.QuitCtrlD == 1 || (s.program.QuitCtrlD == 2 && s.Exiting)) {
			s.mu.Unlock()
			s.program.Report(s, Event{Name: EventExit})
			close(s.exited)
			return
		}
		if len(s.Draft) == 0 && s.program.QuitCtrlD == 2 {
			s.Exiting = true
		}
	case "ctrl+c":
		if len(s.Draft) > 0 {
			s.Draft = nil
		} else if s.Exiting {
			s.mu.Unlock()
			s.program.Report(s, Event{Name: EventExit})
			close(s.exited)
			return
		} else {
			s.Exiting = true
		}
	case "ctrl+u":
		s.Draft = nil
	case "backspace":
		if len(s.Draft) > 0 {
			s.Draft = s.Draft[:len(s.Draft)-1]
		}
	default:
		s.Draft = append(s.Draft, []rune(k.text)...)
		s.Exiting = false
	}
	s.mu.Unlock()
	s.draw()
}

// choose moves a question's or a dialog's cursor, or answers it.
func (s *Session) choose(k key) {
	s.mu.Lock()
	choice := s.Choice
	switch k.name {
	case "up":
		choice.Cursor = max(choice.Cursor-1, 0)
	case "down":
		choice.Cursor = min(choice.Cursor+1, len(choice.Options)-1)
	case "enter":
		s.mu.Unlock()
		s.answers <- choice.Cursor
		return
	case "escape":
		s.mu.Unlock()
		s.answers <- -1
		return
	default:
		if picked, err := strconv.Atoi(k.name); err == nil && picked >= 1 && picked <= len(choice.Options) {
			s.mu.Unlock()
			s.answers <- picked - 1
			return
		}
	}
	s.Choice = choice
	s.mu.Unlock()
	s.draw()
}

// trust asks whether to trust the directory before any prompt, as Claude and
// Codex do in one they have not seen, and reports nothing of it.
func (s *Session) trust() {
	s.mu.Lock()
	s.State, s.Choice = Choosing, TrustDialog
	s.mu.Unlock()
	s.draw()
	<-s.answers
	s.mu.Lock()
	s.State, s.Choice = Idle, Dialog{}
	s.mu.Unlock()
	s.draw()
}

// spin turns the spinner while the turn works, as the real programs do, so
// a still screen means the session waits on something.
func (s *Session) spin() {
	ticker := time.NewTicker(300 * time.Millisecond)
	defer ticker.Stop()
	for range ticker.C {
		s.mu.Lock()
		state := s.State
		if state == Working {
			s.Frame++
		}
		s.mu.Unlock()
		switch state {
		case Idle:
			return
		case Working:
			s.draw()
		}
	}
}

// submit runs a turn for prompt, off the key loop.
func (s *Session) submit(prompt string) {
	s.mu.Lock()
	s.Turns++
	s.Log = append(s.Log, Line{Kind: Prompt, Text: prompt})
	s.State, s.Started = Working, time.Now()
	turn := s.turnID()
	s.mu.Unlock()
	s.program.Record(s, "user", prompt)
	s.program.Report(s, Event{Name: EventSubmit, Turn: turn, Prompt: prompt})
	s.draw()
	go s.turn(turn, prompt)
	go s.spin()
}

// turnID is the current turn's id; the caller holds mu.
func (s *Session) turnID() string { return s.ID + "-" + strconv.Itoa(s.Turns) }

// TurnID is the current turn's id.
func (s *Session) TurnID() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.turnID()
}

func (s *Session) turn(turn, prompt string) {
	select {
	case <-time.After(s.program.Think):
	case <-s.interrupts:
		s.interrupt(turn)
		return
	}
	directives := directive.FindAllStringSubmatch(prompt, -1)
	wait := 300 * time.Millisecond
	chose, ran := "", ""
	for _, found := range directives {
		switch {
		case strings.HasPrefix(found[1], "slow "):
			if seconds, err := time.ParseDuration(strings.TrimPrefix(found[1], "slow ")); err == nil {
				wait = seconds
			}
		case found[1] == "ask":
			s.program.Report(s, Event{Name: EventTool, Turn: turn, Tool: "Write"})
			if s.dialog(Asking, Event{Name: EventAsk, Turn: turn, Tool: "Write"}, Dialog{}) < 0 {
				s.end(Event{Name: EventDenied, Turn: turn, Tool: "Write"})
				s.finish(Line{Kind: Note, Text: "User rejected write to probe.txt"})
				return
			}
			s.program.Report(s, Event{Name: EventApproved, Turn: turn, Tool: "Write"})
		case found[1] == "question":
			if picked := s.dialog(Questioning, Event{Name: EventQuestion, Turn: turn}, QuestionDialog); picked >= 0 {
				chose = QuestionDialog.Options[picked]
			}
			s.program.Report(s, Event{Name: EventAnswered, Turn: turn})
		case found[1] == "dialog":
			if picked := s.dialog(Choosing, Event{}, PluginDialog); picked >= 0 {
				chose = PluginDialog.Options[picked]
			}
		case strings.HasPrefix(found[1], "shell "):
			s.program.Record(s, "tool", strings.TrimPrefix(found[1], "shell "))
			printed, _ := exec.Command("sh", "-c", strings.TrimPrefix(found[1], "shell ")).CombinedOutput()
			ran = strings.Join(strings.Fields(string(printed)), " ")
		}
	}
	select {
	case <-time.After(wait):
	case <-s.interrupts:
		s.interrupt(turn)
		return
	}
	for _, found := range directives {
		if found[1] == "fail" {
			s.end(Event{Name: EventFail, Turn: turn})
			s.finish(Line{Kind: Note, Text: "API Error: the fake was told to fail"})
			return
		}
	}
	reply := "ok: " + strings.TrimSpace(strings.SplitN(directive.ReplaceAllString(prompt, ""), "\n", 2)[0])
	if chose != "" {
		reply += " (chose " + chose + ")"
	}
	if ran != "" {
		reply += " (shell: " + ran + ")"
	}
	s.mu.Lock()
	s.Log = append(s.Log, Line{Kind: Reply, Text: reply})
	s.mu.Unlock()
	s.program.Record(s, "assistant", reply)
	s.end(Event{Name: EventReply, Turn: turn, Reply: reply})
	s.finish()
}

// interrupt ends turn as Escape does.
func (s *Session) interrupt(turn string) {
	s.end(Event{Name: EventInterrupt, Turn: turn})
	s.program.Interrupted(s)
	s.mu.Lock()
	s.rest()
	s.mu.Unlock()
	s.draw()
}

// dialog shows asked as a dialog of state, reports event unless it is none,
// then waits for its answer: the option chosen, or -1 for none.
func (s *Session) dialog(state State, event Event, asked Dialog) int {
	s.mu.Lock()
	s.State, s.Choice = state, asked
	s.mu.Unlock()
	if event.Name != "" {
		s.program.Report(s, event)
	}
	s.draw()
	answer := <-s.answers
	s.mu.Lock()
	s.State, s.Choice = Working, Dialog{}
	s.mu.Unlock()
	s.draw()
	return answer
}

// Asked is the dialog on screen and the spinner's frame, for a program's
// Draw.
func (s *Session) Asked() (Dialog, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return Dialog{Question: s.Choice.Question, Options: slices.Clone(s.Choice.Options), Cursor: s.Choice.Cursor}, s.Frame
}

// Options draws a dialog's options, each marked as mark marks the one the
// cursor is on, numbered from 1.
func Options(dialog Dialog, mark string) []string {
	rows := make([]string, len(dialog.Options))
	blank := strings.Repeat(" ", len([]rune(mark)))
	for index, option := range dialog.Options {
		prefix := blank
		if index == dialog.Cursor {
			prefix = mark
		}
		rows[index] = prefix + " " + strconv.Itoa(index+1) + ". " + option
	}
	return rows
}

// finish ends the turn with its done line after lines.
func (s *Session) finish(lines ...Line) {
	s.mu.Lock()
	elapsed := max(1, int(time.Since(s.Started).Seconds()))
	s.Log = append(s.Log, lines...)
	s.Log = append(s.Log, Line{Kind: Done, Text: strconv.Itoa(elapsed) + "s · done " + time.Now().Format("3:04 PM")})
	s.rest()
	s.mu.Unlock()
	s.draw()
}

// end reports event, which ends the turn. muxsy may type the next message
// as soon as it hears, before the program's last hook returns; a real program
// takes it, so keys pressed from here on wait for rest.
func (s *Session) end(event Event) {
	s.mu.Lock()
	s.ending = make(chan struct{})
	s.mu.Unlock()
	s.program.Report(s, event)
}

// rest leaves the session idle and takes the keys that waited for it; the
// caller holds mu.
func (s *Session) rest() {
	s.State = Idle
	if s.ending != nil {
		close(s.ending)
		s.ending = nil
	}
}

// Snapshot is the session's state, for a program's Draw.
func (s *Session) Snapshot() (draft string, log []Line, state State, exiting bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return string(s.Draft), append([]Line(nil), s.Log...), s.State, s.Exiting
}

// Restore puts prompt back in the composer and takes its line off the
// conversation, as Claude does with a turn interrupted before any output.
func (s *Session) Restore(prompt string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if last := len(s.Log) - 1; last >= 0 && s.Log[last].Kind == Prompt {
		s.Log = s.Log[:last]
	}
	s.Draft = []rune(prompt)
}

// Append adds lines to the conversation.
func (s *Session) Append(lines ...Line) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.Log = append(s.Log, lines...)
}

// draw redraws the whole screen from the program's rows.
func (s *Session) draw() {
	// One frame at a time, or one read before the last change is drawn last.
	s.drawing.Lock()
	defer s.drawing.Unlock()
	rows, x, y := s.program.Draw(s)
	text, x, y := fit(rows, x, y, s.Cols, s.Rows)
	var frame bytes.Buffer
	frame.WriteString("\x1b[H\x1b[2J" + text)
	fmt.Fprintf(&frame, "\x1b[%d;%dH", y+1, x+1)
	s.mu.Lock()
	defer s.mu.Unlock()
	_, _ = s.out.Write(frame.Bytes())
}

// fit is the text that draws rows in a pane, without the first ones it has no
// room for once the terminal wraps the wide ones, and the cursor's place on
// the text it was at. A pane drawn past its end would scroll from under the
// cursor. The terminal does the wrapping, so that a multiplexer can join a
// wrapped row again.
func fit(rows []string, x, y, width, height int) (text string, column, line int) {
	var wrapped, ends []string
	for index, row := range rows {
		if index == y {
			line = len(wrapped) + x/width
		}
		// A prompt's row holds its own line breaks.
		for part := range strings.SplitSeq(row, "\n") {
			for piece := range strings.SplitSeq(ansi.Hardwrap(part, width, true), "\n") {
				wrapped, ends = append(wrapped, piece), append(ends, "")
			}
			ends[len(ends)-1] = "\r\n"
		}
	}
	dropped := max(len(wrapped)-height, 0)
	var out strings.Builder
	for index := dropped; index < len(wrapped); index++ {
		out.WriteString(wrapped[index])
		if index < len(wrapped)-1 {
			out.WriteString(ends[index])
		}
	}
	return out.String(), x % width, max(line-dropped, 0)
}

// Layout fits the conversation above a program's composer rows, scrolling
// older lines away as a terminal does: header rows, as many conversation
// rows as fit, then the bottom rows.
func (s *Session) Layout(header, conversation, bottom []string) []string {
	room := s.Rows - len(header) - len(bottom)
	if room < 0 {
		room = 0
	}
	if len(conversation) > room {
		conversation = conversation[len(conversation)-room:]
	}
	rows := append(append([]string{}, header...), conversation...)
	for len(rows) < s.Rows-len(bottom) {
		rows = append(rows, "")
	}
	return append(rows, bottom...)
}

// AppendRecord appends to the session file at path the line that record gives
// for its place in the file, counted from 1.
func AppendRecord(path string, record func(place int) []byte) {
	_ = os.MkdirAll(filepath.Dir(path), 0o700)
	written, _ := os.ReadFile(path)
	line := record(bytes.Count(written, []byte("\n")) + 1)
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return
	}
	defer file.Close()
	_, _ = file.Write(append(line, '\n'))
}

// RecordLine is a record as its line of a session file.
func RecordLine[T any](record T) []byte {
	line, _ := json.Marshal(record)
	return line
}

// Before is the ID of the record before place, or nil for the first.
func Before(place int) *string {
	if place == 1 {
		return nil
	}
	id := strconv.Itoa(place - 1)
	return &id
}
