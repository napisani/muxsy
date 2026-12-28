package theme

const kanagawaDragonName = "kanagawa-dragon"

// These values match the Kanagawa Dragon theme used by Pi in the dotfiles.
const (
	dragonText      = "#dcd7ba"
	dragonMuted     = "#a6a69c"
	dragonRed       = "#ff5d62"
	dragonGreen     = "#98bb6c"
	dragonGold      = "#ff9e3b"
	dragonOrange    = "#ffa066"
	dragonBlue      = "#7fb4ca"
	dragonPurple    = "#c4a7e7"
	dragonAqua      = "#a3d4d5"
	dragonSelection = "#2d4f67"
)

// KanagawaDragon is the default picker theme.
func KanagawaDragon() Theme {
	return Theme{Name: kanagawaDragonName, Palette: Palette{
		Header:   dragonPurple,
		Filter:   dragonAqua,
		Heading:  dragonMuted,
		Selected: dragonSelection,
		Footer:   dragonMuted,
		Text:     dragonText,
		Key:      dragonPurple,
		Error:    dragonRed,
		Success:  dragonGreen,
		Warning:  dragonGold,
		Stale:    dragonMuted,

		AgentTime:   dragonAqua,
		InputTokens: dragonBlue,

		PullRequestOpen:   dragonGreen,
		PullRequestDraft:  dragonMuted,
		PullRequestMerged: dragonPurple,
		PullRequestClosed: dragonRed,

		Projects: []string{dragonPurple, dragonGreen, dragonBlue, dragonGold, dragonAqua, dragonRed, dragonOrange, dragonText},
		Hosts:    []string{dragonAqua, dragonOrange, dragonPurple, dragonGreen, dragonBlue, dragonText},
		Stacks:   []string{dragonRed, dragonGold, dragonGreen, dragonAqua, dragonBlue, dragonPurple},
	}}
}
