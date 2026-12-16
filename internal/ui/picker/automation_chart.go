package picker

import (
	"fmt"
	"strings"
	"time"

	"charm.land/lipgloss/v2"
	"github.com/NimbleMarkets/ntcharts/v2/barchart"

	"github.com/napisani/muxsy/api"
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

func (m Model) durationChart(runs []api.AutomationRun, width, box int) []string {
	styles := m.activeStyles()
	colors := map[api.RunOutcome]lipgloss.Style{
		api.RunDone: styles.Success, api.RunFailed: styles.Error, api.RunSkipped: styles.Stale,
		api.RunInterrupted: styles.Warning, "": styles.Filter,
	}
	now := m.now()
	var peak time.Duration
	counts := make(map[api.RunOutcome]int)
	for _, run := range runs {
		peak = max(peak, runDuration(run, now))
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
	// ntcharts rounds down to whole cells. Reserve at least one per run.
	chartWidth, gap := len(runs), 0
	if available >= 2*len(runs)-1 {
		chartWidth, gap = 2*len(runs)-1, 1
	}
	if available >= 3*len(runs)-1 {
		chartWidth = 3*len(runs) - 1
	}
	chart := barchart.New(chartWidth, height, barchart.WithNoAxis(), barchart.WithBarGap(gap))
	for _, run := range runs {
		// Reserve an eighth of a terminal cell even for a policy skip at 0s.
		value := float64(runDuration(run, now)) / max(float64(peak), 1)
		bar := barchart.BarValue{Value: max(value, 1/float64(8*height)), Style: colors[run.Outcome]}
		chart.Push(barchart.BarData{Values: []barchart.BarValue{bar}})
	}
	chart.Draw()
	bars := strings.Split(chart.View(), "\n")
	if height == 1 {
		return []string{bars[0] + "  " + scale + "  " + summary}
	}
	label := fmt.Sprintf("Automation duration · last %d · %s", len(runs), scale)
	if lipgloss.Width(label) > width {
		label = "Duration · " + scale
	}
	lines := append([]string{styles.Heading.Render(label)}, bars...)
	return append(lines, summary)
}
