package api

// A terminal stream over NoisePath carries the pane's bytes in binary
// messages both ways: what its program prints from the daemon, keys typed into
// it from the client. Text messages carry a TerminalMessage.
const (
	// TerminalSize, from the daemon, is the pane's size in Cols and Rows from
	// here on; a redraw of the whole screen follows it.
	TerminalSize = "size"
	// TerminalEnd, from the daemon, ends the stream for Reason; empty when
	// the pane closed.
	TerminalEnd = "end"
	// TerminalRedraw, from the client, asks for the size and screen again.
	TerminalRedraw = "redraw"
	// TerminalFit, from the client, sizes the pane to Cols and Rows while it
	// types; without them it gives the size back to the pane's clients.
	TerminalFit = "fit"
	// TerminalAlive, from a linked daemon passing a browser's stream on, says
	// that it is still there. The owner ends a peer's stream that falls silent.
	TerminalAlive = "alive"
)

// TerminalMessage is a terminal WebSocket's text message.
type TerminalMessage struct {
	Type   string `json:"type"`
	Cols   int    `json:"cols,omitempty"`
	Rows   int    `json:"rows,omitempty"`
	Reason string `json:"reason,omitempty"`
}
