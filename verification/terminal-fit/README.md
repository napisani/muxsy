# A released fit must stay released

Run `sh verification/verify.sh terminal-fit` from muxsy. The checked model
has two streams sharing a window and at most one unanswered request for
window facts. Both streams can hold completed fits. With the generation
check removed, TLC finds **request → release → late reply**: a resize would
pin the window with nobody asking for that size.

| Step | Implementation and observable result |
|---|---|
| Request | The browser's `TerminalStream.fit(size)` sends a fit. The daemon delivers it to the stream; tmux `terminal.Fit` increments its generation and asks for window facts. No resize has been issued yet. |
| Release | A fit with no dimensions reaches `Fit` with a zero size. It advances the generation and gives up this stream's hold; only the last holder sends an unset. |
| Disconnect | The stream ends; `terminal.finish` drops its hold. The model abstracts cleanup at completion, not the timing of socket closure. |
| Complete | The control-mode callback may apply a resize under the shared backend lock only for the current request on a live stream. With at most one request pending, “still wanted” represents the generation match. |

`TestALateFitReplyCannotRepinAReleasedWindow` delivers the control reply
after release and observes both the command stream and the holder count.
`TestAFitGivenBackAtOnceLeavesTheWindowAndOnlyTheLastHolderUnpinsIt` reads
the real tmux window option with two streams. Run with `--e2e` to include
`TestTheLiveTerminalTypesIntoAPaneAndFitsIt`: the browser, daemon and tmux
are wired together, but the browser test does not force the late reply.

`WindowCommands.tla` checks a different promise: after both command queues
drain, the window is manual exactly when a stream holds a fit. The bounds are
two streams, one window and at most two pending commands per stream.
`Independent.cfg` lets different connections apply commands out of order;
`Ordered.cfg` waits for application before issuing the next change (10 states).
In `terminal.applyFit` the backend lock spans the tmux command's return.
`TestADelayedReleaseCannotUndoAnotherConnectionsFit` stalls one control
connection, fits from another, releases the stall, then reads the real option.

Neither model proves size arithmetic, eventual completion, recovery after
daemon death, or behavior when a tmux command fails.
