# A click in a widget sends

`muxsy.send` in a widget queues a message to the agent shown with it, with no
review step. Widgets used to propose text that a person added to their draft
and then sent, which took three clicks and made a widget feel like a form for
filling in another form.

An agent writes the widget's code, so a button can send something other than
its label says. We accept that: the message shows in the queue and in the
agent's session, and an agent can already do whatever its user can (ADR 0013).
A widget still cannot start or keep up a conversation by itself. Its bootstrap
sends only right after a trusted click or key press, once for each. The widget
shares that realm, so the bootstrap keeps its port and every built-in it relies
on out of the widget's reach, and the page checks for a recent click itself.
The sandbox is unchanged.

A widget belongs to its Session, not to the run that opened it. Any agent there
can revise it, and its messages go to the agent on screen.

Everything meant for an agent waits in one queue, the Sends of ADR 0011. The
message box empties once the daemon has the message, so there is no second,
browser-side queue to disagree with it. Only a person removes a queued message:
an agent must not cancel what its user asked of another.
