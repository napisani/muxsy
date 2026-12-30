# Chat history: the conversation, not only the last reply

Status: **built December 29, 2026** in protocol 5.1, for every agent at once.
[ADR 0051](../adr/0051-a-conversation-is-read-from-the-agents-own-record.md) records
the decision, and [Agents](../architecture/agents.md) the result. Two things differ
from the design below:

- OpenCode is asked through `opencode api`, its own command, not its plugin. That was
  checked with OpenCode 2.7.0 and a mock model.
- The daemon does not keep its place in each file. Reading the latest page from the
  end took at most half a second on real files, so it keeps each page until the
  file changes, and clients that ask together share one reading.

Text view shows an agent's last reply. It should show the conversation: what
you said, what the agent answered, and what it did in between. It must not read
the screen or guess at prose to do so.

## What the agents already keep

muxsy knows each run's session file from the agent's own hooks, and reads the
last reply from it. The same files hold the conversation as records with a
sender. Checked on December 29, 2026 on the author's Mac, by record type only:

| Agent | Source | What was found |
|---|---|---|
| Pi | session file, JSON lines | 150 newest files: every message has a role and a parent |
| Claude Code | session file, JSON lines | the same; 4,413 prompts and 7,160 answers, of which one answer was off the current branch |
| Codex | session file, JSON lines | one file: messages with a role, tool calls apart from them |
| Devin | session file, one JSON document | the recorded fixture: steps with a `source` |
| Antigravity | session file, JSON lines | what muxsy reads today: `USER_INPUT` and `PLANNER_RESPONSE` steps |
| OpenCode | no file; its `api` command | messages with a type, tool calls inside them, a cursor between pages |
| Devin Cloud | nothing on this machine | it keeps the last reply its screen shows |

Files are large: 1 MB is usual, 24 MB happens and one Pi file is 585 MB. Reading
that one takes 1.4 seconds. In 31 recent Pi files, the last ten prompts
and all that followed them take 1.5 MB at the median and 7 MB at most, so a page
is read from the end.

## Design

**A turn is what a client shows**: one prompt, the steps the agent took, and its
answer.

```go
// Turn is a prompt and what came of it, in words any agent has.
type Turn struct {
    ID     string    // the prompt's own ID in the agent's record
    From   Sender    // a person, a widget, another agent or an automation
    Prompt string
    Steps  []Step    // tool calls and what was said between them, in order
    Answer string    // empty while the turn runs, and when it was cut off
    Began, Ended time.Time
}

// Historian is an optional group of agents.Program.
type Historian interface {
    // Turns reads the page of turns that ends at before, or at the latest.
    Turns(ctx context.Context, record Record, before Cursor, limit int) (Page, error)
}
```

- **One reader per agent**, in the agent's package, as `LastReply` is. Shared
  code scans a file backward and follows each record's parent, so an abandoned
  branch after a rewind is left out. A program without a `Historian` keeps
  today's view.
- **Records it does not know are skipped.** A file that is not empty but holds
  no message it knows is an error that names the agent's version, and the client
  shows the last reply with that reason. It never shows a guess.
- **`agent.history`** (protocol 5.1) takes an agent, a cursor and a limit, and
  runs on the agent's own host, like `agent.read`. The same capability allows
  both. A text over 64 KB is cut and says so.
- **Only new records are read again.** The daemon keeps where it stopped in each
  file. A client asks for the latest page when the list says that the agent
  changed, and every two seconds while a turn runs.
- **Who sent it** comes from muxsy's send ledger when the prompt was one of its
  sends. Any other prompt was typed in the terminal.

This is for reading. It is not a [verified record of executions](last-n-turns.md),
and nothing counts or compares turns with it.

## What people see

The conversation takes the place of the last reply in **Text**, opening at the
end. Your messages, the answers and a folded line for the steps between them:

```text
                          ┌ Fix the flaky login test ┐
▸ Worked 4m · 23 steps
The test raced the session cookie. I wait for …
                                            Copy · 10:42
```

- The queue stays above the message box. A message moves into the conversation
  when its turn begins.
- Scrolling up loads older turns. A question the agent asks stays at the end.
- Selecting text to annotate works on any answer, not only the last.
- The picker's preview shows the same turns with `t`.

## Tests

Each reader has recorded files, with a rewind, a compaction, a turn cut off and a
record type nobody knows. The fake agents write the same records, so the
end-to-end test of the chat runs once per agent. The opt-in conformance tests
compare them with the real programs.

## Order of work

1. `Turn`, `agent.history`, and the readers for Pi and Claude, which are the
   agents in daily use here.
2. The conversation in Text, on desktop and phone.
3. Codex, Devin and Antigravity, then OpenCode through its plugin.
4. The picker's preview.

Not part of this: searching past conversations, editing or rewinding them, and
streaming an answer word by word.

## Decided

- A folded line shows between messages.
- Every agent was built at once.
