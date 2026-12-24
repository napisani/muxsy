# A program that reports nothing is followed from its screen

`devin --cloud` drives a Devin Cloud session from a local terminal. The
session's hooks run on its own machine, and the CLI keeps no transcript and
names the session only as it exits, so nothing reaches this host but the
screen. ADR 0010 rejected screen-only state for programs that can report;
this one cannot, so muxsy follows it from the screen alone
(`agents.ScreenOnly`), as the kind `devin-cloud`.

Its `ScreenWatcher` runs the whole turn: busy starts a turn, and a status
line drawn under the latest prompt ends it, `ok` or `aborted`. The latest
prompt row, kept in the agent's `Prompt`, counts a turn that began and ended
between two reads. The answer drawn under it is the turn's reply, held in
memory only. A typed send asks for a read once a second until its turn is
seen, so the 5-second poll does not leave the delivery window. An agent of
such a program is the process its pane runs, since no report names its own,
so what that process starts is the agent's, not a person's.

What follows from reporting nothing: muxsy tracks only a session it started,
cannot resume, fork or restart one, hears no approval or question beyond a
dialog it sees standing still (`blocked`), and loses the reply on a daemon
restart.

Rejected:
- Leaving the cloud mode out: a session muxsy starts and waits on is still
  worth having without approvals or resume.
- Parsing the CLI's logs for the session id: an undocumented format, read
  outside the pane.
