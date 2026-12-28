package picker

import (
	"cmp"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/NimbleMarkets/ntcharts/v2/canvas/runes"

	"github.com/napisani/muxsy/api"
	"github.com/napisani/muxsy/internal/ui/present"
)

func runDuration(run api.AutomationRun, now time.Time) time.Duration {
	if run.Started.IsZero() {
		return 0
	}
	end := run.Ended
	if end.IsZero() {
		end = now
	}
	return max(end.Sub(run.Started), 0)
}

func durationLabel(d time.Duration) string {
	switch {
	case d == 0:
		return "0s"
	case d < time.Millisecond:
		return "<1ms"
	case d < time.Second:
		return d.Round(time.Millisecond).String()
	case d < time.Minute:
		return d.Round(10 * time.Millisecond).String()
	default:
		return d.Round(time.Second).String()
	}
}

func (m Model) inspectedRun(runs []api.AutomationRun) int {
	if m.auto.inspected != "" {
		for i, r := range runs {
			if r.ID == m.auto.inspected {
				return i
			}
		}
	}
	return len(runs) - 1
}

type runPlot struct {
	title           string
	top             float64
	middle, maximum string
	bars            []runBar
}

// Both clients round up to an even number of steps so the midpoint is exact.
func scaledPlot(title string, peak float64, tokens bool) runPlot {
	unit, suffix := 1.0, "ms"
	switch {
	case tokens:
		suffix = ""
		if peak >= 1000 {
			unit, suffix = 1000, "k"
		}
	case peak >= 3600000:
		unit, suffix = 3600000, "h"
	case peak >= 60000:
		unit, suffix = 60000, "m"
	case peak >= 1000:
		unit, suffix = 1000, "s"
	}
	step := math.Pow10(int(math.Floor(math.Log10(max(peak/unit/2, 1)))))
	half := math.Ceil(max(peak/unit, 1)/(step*2)) * step
	label := func(value float64) string { return strconv.FormatFloat(value, 'f', -1, 64) + suffix }
	return runPlot{title: title, top: half * 2 * unit, maximum: label(half * 2), middle: label(half)}
}

type runBar struct {
	value       float64
	style       lipgloss.Style
	output      float64
	outputStyle lipgloss.Style
}

// A partial top cell has room for only one color against the terminal
// background. Keep the total height and use the larger segment's color.
func (b runBar) cell(scale float64, row, width int) string {
	top := (b.value + b.output) * scale
	if top > 0 {
		top = max(top, 0.125)
	}
	filled := min(1, top-float64(row))
	if filled <= 0 {
		return strings.Repeat(" ", width)
	}
	style := b.style
	input := b.value*scale - float64(row)
	if b.output > 0 && input < filled {
		switch {
		case filled == 1 && input >= 0.0625:
			style = style.Background(b.outputStyle.GetForeground())
			filled = input
		case input < filled/2:
			style = b.outputStyle
		}
	}
	block := runes.LowerBlockElementFromFloat64(filled)
	if block == runes.Null {
		return strings.Repeat(" ", width)
	}
	return style.Render(strings.Repeat(string(block), width))
}

func (p runPlot) draw(height, step, axis int) []string {
	lines := make([]string, height)
	gap := min(step-1, 1)
	for i := range lines {
		tick := ""
		switch {
		case i == 0:
			tick = p.maximum
		case i == height-1:
			tick = "0"
		case i == height/2:
			tick = p.middle
		}
		var line strings.Builder
		fmt.Fprintf(&line, "%*s │", axis, tick)
		for j, bar := range p.bars {
			if j > 0 && gap > 0 {
				line.WriteByte(' ')
			}
			line.WriteString(bar.cell(float64(height)/p.top, height-1-i, step-gap))
		}
		lines[i] = line.String()
	}
	return lines
}

func (m Model) durationChart(runs []api.AutomationRun, width, box int) []string {
	styles := m.activeStyles()
	now := m.now()
	var peak time.Duration
	var longest, most int64
	timed, measured := false, false
	for _, run := range runs {
		peak = max(peak, runDuration(run, now))
		if w := run.AgentWork; w != nil {
			timed = true
			longest = max(longest, w.DurationMS)
			if t := w.Tokens; t != nil {
				measured = true
				most = max(most, t.Input+t.Output)
			}
		}
	}
	if !timed {
		return m.programChart(runs, width, box, peak, now)
	}
	times := scaledPlot("Agent time", float64(longest), false)
	tokens := scaledPlot("Tokens", float64(most), true)
	times.bars = make([]runBar, len(runs))
	tokens.bars = make([]runBar, len(runs))
	for i, run := range runs {
		w := run.AgentWork
		if w == nil {
			continue
		}
		times.bars[i] = runBar{value: float64(w.DurationMS), style: styles.AgentTime}
		if usage := w.Tokens; usage != nil {
			tokens.bars[i] = runBar{value: float64(usage.Input), style: styles.InputTokens, output: float64(usage.Output), outputStyle: styles.Warning}
		}
	}
	plots := []runPlot{times}
	axis := len(times.maximum)
	if measured {
		plots = append(plots, tokens)
		axis = max(axis, len(tokens.maximum))
	}
	step := max(1, min(3, (width-axis-2)/len(runs)))
	height := min(4, max(1, (box-5)/len(plots)-1))
	selected := m.inspectedRun(runs)
	r := runs[selected]
	title := fmt.Sprintf("%d/%d · %s · %s · automation %s", selected+1, len(runs), r.Started.Local().Format("Jan 02 15:04"), cmp.Or(string(r.Outcome), "running"), durationLabel(runDuration(r, now)))
	details := present.AgentWork(r.AgentWork)
	if measured && (r.AgentWork == nil || r.AgentWork.Tokens == nil) {
		details += " · tokens —"
	}
	lines := []string{styles.Heading.Render(fitCell(present.Printable(title), width))}
	compact := box < 5+2*len(plots)
	if compact {
		lines = append(lines, details)
	}
	for _, plot := range plots {
		label := plot.title
		if plot.title == "Tokens" {
			label += "  " + styles.InputTokens.Render("input") + " + " + styles.Warning.Render("output")
		}
		if height == 1 {
			label += "  0–" + plot.maximum
		}
		lines = append(lines, label)
		lines = append(lines, plot.draw(height, step, axis)...)
	}
	marker := strings.Repeat(" ", axis+2)
	for i, run := range runs {
		mark := " "
		switch {
		case i == selected:
			mark = "▲"
		case run.Outcome == api.RunFailed:
			mark = "×"
		case run.Outcome == api.RunSkipped:
			mark = "·"
		case run.AgentWork == nil || (measured && run.AgentWork.Tokens == nil):
			mark = "—"
		}
		marker += mark + strings.Repeat(" ", step-1)
	}
	lines = append(lines, styles.Heading.Render(marker))
	if !compact {
		lines = append(lines, details)
	}
	return lines
}

func (m Model) programChart(runs []api.AutomationRun, width, box int, peak time.Duration, now time.Time) []string {
	styles := m.activeStyles()
	colors := map[api.RunOutcome]lipgloss.Style{
		api.RunDone: styles.Success, api.RunFailed: styles.Error, api.RunSkipped: styles.Stale,
		api.RunInterrupted: styles.Warning, "": styles.Filter,
	}
	counts := make(map[api.RunOutcome]int)
	for _, run := range runs {
		counts[run.Outcome]++
	}
	var legend []string
	for _, outcome := range []api.RunOutcome{api.RunDone, api.RunSkipped, api.RunFailed, api.RunInterrupted, ""} {
		if counts[outcome] == 0 {
			continue
		}
		name := string(outcome)
		if name == "" {
			name = "running"
		}
		legend = append(legend, colors[outcome].Render(fmt.Sprintf("%d %s", counts[outcome], name)))
	}

	height := min(3, max(1, (box-6)/3))
	scale := "max " + durationLabel(peak)
	summary := strings.Join(legend, "  ")
	available := width
	if height == 1 {
		available -= lipgloss.Width(scale + "    " + summary)
	}
	plot := scaledPlot("Automation duration", float64(peak)/float64(time.Millisecond), false)
	for _, run := range runs {
		// A skipped run still occupies a column even if its clock reads zero.
		plot.bars = append(plot.bars, runBar{value: max(float64(runDuration(run, now))/float64(time.Millisecond), plot.top/float64(8*height)), style: colors[run.Outcome]})
	}
	axis := len(plot.maximum)
	step := max(1, min(3, (available-axis-2)/len(runs)))
	bars := plot.draw(height, step, axis)
	if height == 1 && m.auto.inspected == "" {
		return []string{bars[0] + "  " + scale + "  " + summary}
	}
	label := fmt.Sprintf("Automation duration · last %d · %s", len(runs), scale)
	if lipgloss.Width(label) > width {
		label = "Duration · " + scale
	}
	lines := append([]string{styles.Heading.Render(label)}, bars...)
	if m.auto.inspected != "" {
		i := m.inspectedRun(runs)
		selection := fmt.Sprintf("%d/%d · %s", i+1, len(runs), present.Printable(runSummary(runs[i], now)))
		lines[0] = fitCell(selection, width)
		lines = append(lines, strings.Repeat(" ", axis+2+i*step)+"▲")
	}
	return append(lines, summary)
}
