package picker

import (
	"fmt"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/ui/picker/core"
	"github.com/napisani/muxsy/internal/ui/picker/icons"
	"github.com/napisani/muxsy/internal/ui/picker/sortorder"
	"github.com/napisani/muxsy/internal/ui/picker/theme"
)

var testStyles = theme.CatppuccinMocha().Styles()

func TestNamesOutlastHostAndProject(t *testing.T) {
	const name = "review-payments-reconciliation"
	const host = "lengthy-build-server"
	list := inboxList()
	list.All[0].Name, list.All[0].Host, list.Agents[0].Host = name, host, host
	list.All[0].Metadata.Project = "payments-reconciliation"
	model := newModelFromSnapshot(list, &fakeActions{})
	model.width, model.height = 74, 22
	for _, page := range []string{"Sessions", "Inbox"} {
		content := plain(model.View().Content)
		if !strings.Contains(content, name) || strings.Contains(content, host) {
			t.Errorf("%s did not prioritize Session: %s", page, content)
		}
		if page == "Inbox" && !strings.Contains(content, "…/a%1") {
			t.Fatalf("the abbreviated host hid the run ID: %s", content)
		}
		model, _ = keys(t, model, key("I"))
	}
}

func TestViewPlacesFilterAboveExplicitColumns(t *testing.T) {
	row, agent := withAgent(Row{Host: api.LocalHost, ID: "$1", Name: "alpha"}, "%1", api.AgentSettled, api.OutcomeOK)
	model := newModelWithAgents([]Row{row}, []api.Agent{agent}, &fakeActions{})
	model.width, model.height, model.query = 72, 12, "alp"
	model.core.TypeFilter(true)
	content := plain(model.View().Content)
	filterAt := strings.Index(content, "/ alp▌")
	columnsAt := strings.Index(content, "JUMP")
	if filterAt < 0 || columnsAt < 0 || filterAt >= columnsAt {
		t.Fatalf("filter and columns in wrong order:\n%s", content)
	}
	for _, want := range []string{"muxsy · 1 session · 1 agent", "SESSION", "STATE", "alpha", "✅", "⏎ switch"} {
		if !strings.Contains(content, want) {
			t.Fatalf("view missing %q:\n%s", want, content)
		}
	}
}

func TestTheFilterLineShowsTheCountAndSort(t *testing.T) {
	model := newModelWithSort([]Row{{Host: api.LocalHost, ID: "$1", Name: "alpha"}}, []string{"Active", "PR", "Parked"}, sortorder.ByReview, &fakeActions{})
	model.width, model.height = 50, 12
	filter := strings.Split(plain(model.View().Content), "\n")[1]
	if !strings.HasSuffix(filter, "1 of 1 · sort: review") || lipgloss.Width(filter) > model.width {
		t.Fatalf("filter=%q width=%d", filter, lipgloss.Width(filter))
	}
}

func TestTheStatusLineShowsTheSelectedSessionsAlert(t *testing.T) {
	model := newModel([]Row{{Host: api.LocalHost, ID: "$1", Name: "alpha", Alert: "CI needs attention"}}, &fakeActions{})
	model.width, model.height = 80, 12
	lines := strings.Split(plain(model.View().Content), "\n")
	if status := lines[len(lines)-2]; !strings.Contains(status, "🔔 CI needs attention") {
		t.Fatalf("status line does not show the alert:\n%s", strings.Join(lines, "\n"))
	}
}

func TestTheHeaderSumsUpAndShowsTheCategoryTabs(t *testing.T) {
	model := newModelWithCategories([]Row{{Host: api.LocalHost, ID: "$1", Name: "active"}, {Host: api.LocalHost, ID: "$2", Name: "pr", Category: "PR"}}, []string{"Active", "PR", "Parked"}, &fakeActions{})
	model.width, model.height = 72, 12
	header := strings.Split(plain(model.View().Content), "\n")[0]
	if !strings.HasPrefix(header, "muxsy · 2 sessions") || !strings.HasSuffix(header, " Active  PR  Parked ") {
		t.Fatalf("header=%q", header)
	}
	model.width = 30
	if header := strings.Split(plain(model.View().Content), "\n")[0]; strings.Contains(header, "Parked") || !strings.HasPrefix(header, "muxsy") {
		t.Fatalf("narrow header=%q", header)
	}
}

func TestStateIsTheLeftmostDataColumn(t *testing.T) {
	row, agent := withAgent(Row{Host: api.LocalHost, ID: "$1", Name: "alpha"}, "%1", api.AgentSettled, api.OutcomeOK)
	model := newModelWithAgents([]Row{row}, []api.Agent{agent}, &fakeActions{})
	model.width, model.height = 72, 12
	content := model.View().Content
	heading := ""
	for _, line := range strings.Split(content, "\n") {
		if strings.Contains(line, "STATE") && strings.Contains(line, "JUMP") {
			heading = line
			break
		}
	}
	if heading == "" || !(strings.Index(heading, "STATE") < strings.Index(heading, "JUMP") && strings.Index(heading, "JUMP") < strings.Index(heading, "SESSION")) {
		t.Fatalf("unexpected column order: %q", heading)
	}
}

func TestMetadataColumnsNeverExceedLongestSessionName(t *testing.T) {
	sessionWidth, projectWidth, prWidth, _ := tableWidths([]string{"short"}, []Row{{Name: "short", Metadata: api.Metadata{Project: "project-name-far-too-long", Review: api.LineReview{ID: "123456", Label: "#123456"}}}}, []string{""}, 80, 5, 6, 0)
	if projectWidth > sessionWidth || prWidth > sessionWidth {
		t.Fatalf("widths session=%d project=%d pr=%d", sessionWidth, projectWidth, prWidth)
	}
}

func TestStateColumnUsesMinimumVisibleWidth(t *testing.T) {
	row, agent := withAgent(Row{Host: api.LocalHost, ID: "$1", Name: "alpha"}, "%1", api.AgentSettled, api.OutcomeOK)
	model := newModelWithAgents([]Row{row}, []api.Agent{agent}, &fakeActions{})
	if got := model.stateColumnWidth(model.core.Rows()); got != len("STATE") {
		t.Fatalf("short state width = %d, want %d", got, len("STATE"))
	}
	model.core.Remove(model.core.Rows()[0])
	if got := model.displayStatus(model.core.Rows()[0]); got != icons.Removing {
		t.Fatalf("removing status = %q", got)
	}
	if got := model.stateColumnWidth(model.core.Rows()); got != len("STATE") {
		t.Fatalf("removing state width = %d", got)
	}
	busy := Row{Host: api.LocalHost, ID: "$2", Name: "busy", Alert: "look"}
	var agents []api.Agent
	for index, state := range []api.AgentState{api.AgentWorking, api.AgentAwaitingApproval, api.AgentAwaitingInput, api.AgentUnknown} {
		busy, agent = withAgent(busy, fmt.Sprintf("%%%d", index+1), state, "")
		agents = append(agents, agent)
	}
	for index, outcome := range []api.AgentOutcome{api.OutcomeOK, api.OutcomeAborted, api.OutcomeErrored} {
		busy, agent = withAgent(busy, fmt.Sprintf("%%%d", index+5), api.AgentSettled, outcome)
		agents = append(agents, agent)
	}
	model = newModelWithAgents([]Row{busy}, agents, &fakeActions{})
	if shown := model.displayStatus(model.core.Rows()[0]); lipgloss.Width(shown) <= 16 {
		t.Fatalf("status %q is too narrow to test the cap", shown)
	}
	if got := model.stateColumnWidth(model.core.Rows()); got != 16 {
		t.Fatalf("long state width = %d, want cap 16", got)
	}
}

func TestPullRequestDisplayUsesNerdFontStatusIcons(t *testing.T) {
	for _, test := range []struct {
		name string
		pr   api.LineReview
		want string
	}{
		{
			name: "open",
			pr:   api.LineReview{ID: "7", Label: "#7", State: api.ReviewOpen},
			want: " #7",
		},
		{
			name: "draft",
			pr:   api.LineReview{ID: "7", Label: "#7", State: api.ReviewDraft},
			want: " #7",
		},
		{
			name: "merged",
			pr:   api.LineReview{ID: "7", Label: "#7", State: api.ReviewMerged},
			want: " #7",
		},
		{
			name: "closed",
			pr:   api.LineReview{ID: "7", Label: "#7", State: api.ReviewClosed},
			want: " #7",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := reviewDisplay(test.pr, "", ""); got != test.want {
				t.Fatalf("display=%q want=%q", got, test.want)
			}
		})
	}
}

func TestPullRequestDisplayIncludesCheckAndReviewStatus(t *testing.T) {
	for _, test := range []struct {
		name   string
		checks api.Checks
		review api.Verdict
		want   string
	}{
		{
			name:   "passing and approved",
			checks: api.ChecksPassing,
			review: api.VerdictApproved,
			want:   " #7 C✓ R✓",
		},
		{
			name:   "failing and changes requested",
			checks: api.ChecksFailing,
			review: api.VerdictChangesRequested,
			want:   " #7 C✗ R!",
		},
		{
			name:   "pending and review required",
			checks: api.ChecksPending,
			review: api.VerdictNeeded,
			want:   " #7 C… R?",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			pr := api.LineReview{ID: "7", Label: "#7", State: api.ReviewOpen, Checks: test.checks, Verdict: test.review}
			if got := reviewDisplay(pr, "", ""); got != test.want {
				t.Fatalf("display=%q want=%q", got, test.want)
			}
		})
	}
}

func TestPullRequestDisplayIncludesStackPosition(t *testing.T) {
	pr := api.LineReview{ID: "7", Label: "#7", State: api.ReviewOpen, Stack: &api.ReviewStack{Position: 2, Total: 4, Root: ""}}
	if got, want := reviewDisplay(pr, "", ""), " #7  2/4"; got != want {
		t.Fatalf("display=%q want=%q", got, want)
	}
	if got := stackIndicator(api.LineReview{ID: "7", Label: "#7", Stack: &api.ReviewStack{Position: 1, Total: 1, Root: ""}}, ""); got != "" {
		t.Fatalf("single pull request stack indicator=%q", got)
	}
}

func TestTheStatusLineShowsTheSelectedPullRequestsStatus(t *testing.T) {
	model := newModel([]Row{{
		ID: "$1", Name: "alpha",
		Metadata: api.Metadata{Review: api.LineReview{ID: "7", Label: "#7", Title: "Fix cache", Checks: api.ChecksPassing, Verdict: api.VerdictApproved, Stack: &api.ReviewStack{Position: 2, Total: 4, Root: ""}}},
	}}, &fakeActions{})
	model.width, model.height = 100, 12
	content := plain(model.View().Content)
	if !strings.Contains(content, "#7 "+icons.Stack+" 2/4 C✓ R✓ Fix cache") {
		t.Fatalf("the status line does not show the review's status:\n%s", content)
	}
}

func TestPullRequestStatusColors(t *testing.T) {
	for _, test := range []struct {
		name  string
		pr    api.LineReview
		style lipgloss.Style
	}{
		{
			name:  "open",
			pr:    api.LineReview{State: api.ReviewOpen},
			style: testStyles.Review.Open,
		},
		{
			name:  "draft",
			pr:    api.LineReview{State: api.ReviewDraft},
			style: testStyles.Review.Draft,
		},
		{
			name:  "merged",
			pr:    api.LineReview{State: api.ReviewMerged},
			style: testStyles.Review.Merged,
		},
		{
			name:  "closed",
			pr:    api.LineReview{State: api.ReviewClosed},
			style: testStyles.Review.Closed,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := reviewStyle(test.pr, testStyles).GetForeground(); !reflect.DeepEqual(got, test.style.GetForeground()) {
				t.Fatalf("color=%v want=%v", got, test.style.GetForeground())
			}
		})
	}
}

func TestCheckAndReviewIndicatorColors(t *testing.T) {
	for _, test := range []struct {
		name  string
		text  string
		style lipgloss.Style
	}{
		{
			name:  "checks passing",
			text:  "C✓",
			style: testStyles.Success,
		},
		{
			name:  "checks pending",
			text:  "C…",
			style: testStyles.Warning,
		},
		{
			name:  "checks failing",
			text:  "C✗",
			style: testStyles.Error,
		},
		{
			name:  "review approved",
			text:  "R✓",
			style: testStyles.Success,
		},
		{
			name:  "review required",
			text:  "R?",
			style: testStyles.Warning,
		},
		{
			name:  "changes requested",
			text:  "R!",
			style: testStyles.Error,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			var text string
			var style lipgloss.Style
			if strings.HasPrefix(test.text, "C") {
				status := map[string]api.Checks{"C✓": api.ChecksPassing, "C…": api.ChecksPending, "C✗": api.ChecksFailing}[test.text]
				text, style = checkIndicator(status, testStyles)
			} else {
				status := map[string]api.Verdict{"R✓": api.VerdictApproved, "R?": api.VerdictNeeded, "R!": api.VerdictChangesRequested}[test.text]
				text, style = verdictIndicator(status, testStyles)
			}
			if text != test.text || !reflect.DeepEqual(style.GetForeground(), test.style.GetForeground()) {
				t.Fatalf("indicator=%q color=%v", text, style.GetForeground())
			}
		})
	}
}

func TestProjectColorsAreDistinctAndIndependentOfRowOrder(t *testing.T) {
	rows := []Row{
		{Metadata: api.Metadata{Project: "loancrate"}},
		{Metadata: api.Metadata{Project: "muxsy"}},
		{Metadata: api.Metadata{Project: "proctmux"}},
	}
	forward := projectStyleAssignments(rows, testStyles)
	reverse := projectStyleAssignments([]Row{rows[2], rows[1], rows[0]}, testStyles)
	for project, style := range forward {
		if !reflect.DeepEqual(style.GetForeground(), reverse[project].GetForeground()) {
			t.Fatalf("%s changed color with row order", project)
		}
		for other, otherStyle := range forward {
			if project != other && reflect.DeepEqual(style.GetForeground(), otherStyle.GetForeground()) {
				t.Fatalf("%s and %s received the same color", project, other)
			}
		}
	}
}

func TestProjectAndPRColumnsAlignAcrossDifferentSessionLengths(t *testing.T) {
	const (
		stateWidth   = 5
		jumpWidth    = 6
		sessionWidth = 24
		projectWidth = 12
		prWidth      = 7
		totalWidth   = 60
	)
	widths := columnWidths{state: stateWidth, jump: jumpWidth, session: sessionWidth, project: projectWidth, review: prWidth, total: totalWidth}
	long := renderColumnsWithReview("", "", "ff", "", "a-very-long-session-name", "project-a", "#123", widths)
	short := renderColumnsWithReview("", "", "fj", "", "short", "project-b", "#9", widths)
	for _, column := range []struct{ longValue, shortValue string }{{"project-a", "project-b"}, {"#123", "#9"}} {
		if strings.Index(long, column.longValue) != strings.Index(short, column.shortValue) {
			t.Fatalf("column shifted across rows:\nlong:  %q\nshort: %q", long, short)
		}
	}
}

func TestSelectionMarkerUsesReservedColumn(t *testing.T) {
	selected := renderColumns(">", "done", "ff", "alpha", 5, 6, 20, 35)
	unselected := renderColumns("", "done", "ff", "alpha", 5, 6, 20, 35)
	if strings.Index(selected, "alpha") != strings.Index(unselected, "alpha") {
		t.Fatalf("session alignment shifted: selected=%q unselected=%q", selected, unselected)
	}
}

func TestViewShowsRemovingAndNoMatches(t *testing.T) {
	model := newModel([]Row{{Host: api.LocalHost, ID: "$1", Name: "alpha"}}, &fakeActions{})
	model.width, model.height = 60, 10
	model.core.Remove(model.core.Rows()[0])
	if content := model.View().Content; !strings.Contains(content, icons.Removing) || strings.Contains(content, "removing…") {
		t.Fatalf("view missing trash-can removal state:\n%s", content)
	}
	model.query = "missing"
	if content := model.View().Content; !strings.Contains(content, "No matching sessions") {
		t.Fatalf("view missing empty state:\n%s", content)
	}
}

func TestViewTruncatesToTerminalWidth(t *testing.T) {
	for _, terminalWidth := range []int{36, 12} {
		model := newModel([]Row{{Host: api.LocalHost, ID: "$1", Name: " a-very-long-session-name-that-must-be-truncated", Alert: "a long-running alert"}}, &fakeActions{})
		model.width, model.height = terminalWidth, 10
		for _, line := range strings.Split(model.View().Content, "\n") {
			if width := lipgloss.Width(line); width > model.width {
				t.Fatalf("terminal=%d line width=%d: %q", model.width, width, line)
			}
		}
	}
}

func TestFitCellPreservesGraphemeClusters(t *testing.T) {
	got := fitCell("👨‍👩‍👧‍👦family", 3)
	if got != "👨‍👩‍👧‍👦…" {
		t.Fatalf("fitCell split grapheme: %q", got)
	}
}

func TestViewportFollowsSelectionAndResize(t *testing.T) {
	rows := make([]Row, 8)
	for i := range rows {
		rows[i] = Row{Host: api.LocalHost, ID: string(rune('a' + i)), Name: string(rune('a' + i))}
	}
	model := newModel(rows, &fakeActions{})
	updated, _ := model.Update(tea.WindowSizeMsg{Width: 60, Height: 9})
	model = asModel(t, updated)
	for range 6 {
		updated, _ = model.Update(special(tea.KeyDown))
		model = asModel(t, updated)
	}
	if model.offset == 0 {
		t.Fatalf("offset=%d, want viewport to scroll", model.offset)
	}
	updated, _ = model.Update(tea.WindowSizeMsg{Width: 60, Height: 20})
	model = asModel(t, updated)
	if model.offset != 0 {
		t.Fatalf("offset=%d after growing viewport, want 0", model.offset)
	}
}

func stackRow(id, project string, number, position, total, root int) Row {
	return Row{ID: id, Name: "session-" + id + "-name", Metadata: api.Metadata{Project: project, Review: api.LineReview{ID: strconv.Itoa(number), Label: "#" + strconv.Itoa(number), State: api.ReviewOpen, Stack: &api.ReviewStack{Position: position, Total: total, Root: strconv.Itoa(root)}}}}
}

func stylesWithStackRamp(length int) theme.Styles {
	palette := theme.CatppuccinMocha().Palette
	palette.Stacks = nil
	for index := 0; index < length; index++ {
		palette.Stacks = append(palette.Stacks, fmt.Sprintf("#%02x%02x%02x", index+1, index+1, index+1))
	}
	return theme.Theme{Name: "ramp", Palette: palette}.Styles()
}

func TestStackMarksAreShapeAndColorModuloBeforeTheFirstCycleEnds(t *testing.T) {
	styles := theme.CatppuccinMocha().Styles()
	var rows []Row
	for root := 1; root <= len(icons.StackShapes())*styles.Stack.Len(); root++ {
		rows = append(rows, stackRow(fmt.Sprintf("$%d", root), "repo", root, 1, 2, root))
	}
	marks := stackMarkAssignments(rows, styles)
	for index, row := range rows {
		mark := marks[core.StackKeyOf(row.Metadata.Project, row.Metadata.Review)]
		if want := icons.StackShapes()[index%len(icons.StackShapes())]; mark.shape != want {
			t.Fatalf("stack %d shape=%q want=%q", index, mark.shape, want)
		}
		if want := styles.Stack.Style(index).GetForeground(); !reflect.DeepEqual(mark.style.GetForeground(), want) {
			t.Fatalf("stack %d color=%v want=%v", index, mark.style.GetForeground(), want)
		}
	}
}

func TestStackMarksTolerateAnEmptyStackRamp(t *testing.T) {
	rows := []Row{stackRow("$1", "repo", 1, 1, 2, 1), stackRow("$2", "repo", 2, 1, 2, 2)}
	if marks := stackMarkAssignments(rows, stylesWithStackRamp(0)); len(marks) != 2 {
		t.Fatalf("got %d marks, want 2", len(marks))
	}
}

func TestViewShowsStackShapeBesideFraction(t *testing.T) {
	model := newModel([]Row{
		stackRow("$1", "repo", 10, 1, 2, 10),
		stackRow("$2", "repo", 11, 2, 2, 10),
		stackRow("$3", "repo", 20, 1, 2, 20),
	}, &fakeActions{})
	model.width, model.height = 120, 14
	content := model.View().Content
	marks := stackMarkAssignments(model.core.Rows(), testStyles)
	first := marks[core.StackKey{Project: "repo", Root: "10"}].shape
	second := marks[core.StackKey{Project: "repo", Root: "20"}].shape
	if first == second {
		t.Fatalf("families share shape %q", first)
	}
	for _, want := range []string{first + " 1/2", first + " 2/2", second + " 1/2"} {
		if !strings.Contains(stripANSI(content), want) {
			t.Fatalf("view missing %q:\n%s", want, content)
		}
	}
}

var ansiSequence = regexp.MustCompile("\x1b\\[[0-9;:]*[A-Za-z]")

func stripANSI(value string) string { return ansiSequence.ReplaceAllString(value, "") }

// uniquePalette gives every role its own color, none shared with a built-in
// theme, so output can be traced back to the role that drew it.
func uniquePalette() (theme.Palette, map[string]string) {
	next := 0
	roles := map[string]string{}
	color := func(role string) string {
		next++
		hex := fmt.Sprintf("#00%02x%02x", next, 255-next)
		roles[role] = hex
		return hex
	}
	ramp := func(role string) []string {
		return []string{color(role + "0"), color(role + "1")}
	}
	return theme.Palette{
		Header: color("header"), Filter: color("filter"), Heading: color("heading"),
		Selected: color("selected"), Footer: color("footer"), Error: color("error"),
		Success: color("success"), Warning: color("warning"), Stale: color("stale"),
		ReviewOpen: color("pr open"), ReviewDraft: color("pr draft"),
		ReviewMerged: color("pr merged"), ReviewClosed: color("pr closed"),
		Projects: ramp("project"), Hosts: ramp("host"), Stacks: ramp("stack"),
	}, roles
}

func hexSequence(t *testing.T, hex, prefix string) *regexp.Regexp {
	t.Helper()
	var red, green, blue int
	if _, err := fmt.Sscanf(hex, "#%02x%02x%02x", &red, &green, &blue); err != nil {
		t.Fatal(err)
	}
	return regexp.MustCompile(fmt.Sprintf(`[\[;]%s;2;%d;%d;%d[;m]`, prefix, red, green, blue))
}

func TestInjectedStylesReachEveryRenderedRole(t *testing.T) {
	palette, roles := uniquePalette()
	custom := theme.Theme{Name: "unique", Palette: palette}.Styles()

	pr := func(id string, state api.ReviewState, checks api.Checks, review api.Verdict, root int) Row {
		return Row{Host: api.LocalHost, ID: id, Name: "session-name-long-" + id, Metadata: api.Metadata{Project: "project" + id, Review: api.LineReview{ID: strconv.Itoa(root), Label: "#" + strconv.Itoa(root), State: state, Checks: checks, Verdict: review, Stack: &api.ReviewStack{Position: 1, Total: 2, Root: strconv.Itoa(root)}}}}
	}
	rows := []Row{
		pr("$1", api.ReviewOpen, api.ChecksPassing, api.VerdictApproved, 1),
		pr("$2", api.ReviewMerged, api.ChecksFailing, api.VerdictChangesRequested, 2),
		pr("$3", api.ReviewClosed, api.ChecksPending, api.VerdictNeeded, 3),
		pr("$4", api.ReviewDraft, api.ChecksNone, api.VerdictNone, 4),
		{Host: "box", ID: "$5", Name: "stale", Freshness: api.Stale},
		{Host: "box", ID: "$6", Name: "remote"},
		{Host: "box2", ID: "$7", Name: "remote-two"},
	}

	screens := []string{}
	fake := &fakeActions{HostRepos: map[string][]api.Repo{"box": {{Name: "app", Root: "/app"}}}}
	model := newModelFromSnapshot(api.SessionList{All: rows, HostStates: linked("box", "box2")}, fake).WithStyles(custom)
	model.width, model.height = 140, 24
	model.selected = core.EntryKey{Ref: rows[0].Ref()}
	screens = append(screens, model.View().Content)
	model.core.ChooseCategory(api.Session{})
	screens = append(screens, model.View().Content)
	model.core.CancelChoice()
	for _, tone := range []footerTone{footerWarning, footerError} {
		model.footer, model.footerTone = "message", tone
		screens = append(screens, model.View().Content)
	}
	model.footer, model.footerTone = "", footerNormal
	for _, task := range model.core.OpenCreateForm("box", "app") {
		model.core.Apply(task())
	}
	screens = append(screens, model.View().Content)
	model.core.FormInput(core.FormNext, "")
	screens = append(screens, model.View().Content)
	output := strings.Join(screens, "\n")

	for role, hex := range roles {
		prefix := "38"
		if role == "selected" {
			prefix = "48"
		}
		if !hexSequence(t, hex, prefix).MatchString(output) {
			t.Errorf("role %q (%s) never reached the rendered output", role, hex)
		}
	}
	for _, builtin := range []string{"#89b4fa", "#cba6f7", "#6c7086", "#27314f", "#f38ba8", "#a6e3a1", "#f9e2af", "#585b70", "#9399b2", "#f5c2e7", "#94e2d5", "#fab387"} {
		for _, prefix := range []string{"38", "48"} {
			if hexSequence(t, builtin, prefix).MatchString(output) {
				t.Errorf("default color %s leaked into a view with injected styles", builtin)
			}
		}
	}
}

func TestViewDefaultsToKanagawaDragon(t *testing.T) {
	row, agent := withAgent(Row{Host: api.LocalHost, ID: "$1", Name: "alpha"}, "%1", api.AgentSettled, api.OutcomeOK)
	unset := newModelWithAgents([]Row{row}, []api.Agent{agent}, &fakeActions{})
	explicit := newModelWithAgents([]Row{row}, []api.Agent{agent}, &fakeActions{}).WithStyles(theme.KanagawaDragon().Styles())
	unset.width, explicit.width = 80, 80
	if got, want := unset.View().Content, explicit.View().Content; got != want {
		t.Fatalf("default view differs from Kanagawa Dragon:\n%q\n%q", got, want)
	}
}
