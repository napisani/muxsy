---
name: muxsy-walkthrough
description: Publish a guided walkthrough of a change set to muxsy's Guide and Annotated diff views. Use when the user asks to be walked through changes, a diff or a PR in muxsy or the browser, or to update a walkthrough already there. Not for a tour inside an editor.
---

# Walk someone through a change set

Write a walkthrough and publish it as a widget. The user reads it in muxsy's
web UI as a **Guide** (step by step) or an **Annotated diff** (notes on lines).

## 1. Read the whole change

Pick the comparison, then read every changed file in it, not just the stat.

| `comparison` | Covers |
|---|---|
| `worktree` | uncommitted work, including untracked files, against HEAD |
| `published` | this branch's open review, such as its pull request, as pushed |
| `everything` | that, plus local commits and edits |

If the user names what to cover, pick the comparison that holds it and walk
through only that. Say what you left out in the summary. With nothing named,
cover the current changes.

muxsy cannot show commits that are already on the base branch. If that is all
there is, say so instead of publishing.

You are done when you can say why each changed file changed.

## 2. Write the walkthrough

A walkthrough is the `data` of a muxsy widget:

```json
{
  "title": "Checkout retries",
  "html": "<!doctype html><meta name=\"color-scheme\" content=\"light dark\"><p>Open <b>More</b>, then <b>Guide</b>, to read this beside the code.</p>",
  "data": {
    "kind": "walkthrough",
    "title": "Checkout retries",
    "summary": "A payment that fails is now tried again before the customer sees an error. Most failures pass within a second.",
    "comparison": "worktree",
    "overview": { "kind": "flow", "label": "How the pieces connect", "nodes": [
      { "id": "pay", "label": "Pay button", "detail": "checkout.ts", "at": [0, 0], "step": 1 },
      { "id": "queue", "label": "Retry queue", "at": [1, 0], "path": "src/queue.ts" }
    ], "edges": [{ "from": "pay", "to": "queue", "label": "failure" }] },
    "steps": [{
      "title": "A failed payment is tried three times",
      "why": "The payment service drops about one call in fifty. One failure used to lose the order, so a call now gets two more chances.",
      "check": "A payment could be taken twice. I did not find where the service ignores a repeat.",
      "visuals": [],
      "notes": [{
        "path": "src/checkout.ts",
        "start": 19,
        "quote": "for (let tries = 0; tries < 3; tries++) {\n  await pay(order);",
        "text": "Three tries take at most two seconds. The page gives up after five, so more tries would not help."
      }]
    }]
  }
}
```

- **Steps** follow the idea, not the file list. Put the core change first, each
  step building on the last. Mark wiring, tests and renames
  `"supporting": true` and put them last. Three to eight steps suit most changes.
- **Titles** state what is now true ("Two browsers can't overwrite each other"),
  not the topic ("Concurrency").
- **Notes** point at the few lines that decide something. `quote` copies them whole from the
  new file, with their indentation, and `start` is the first one's line number.
  For removed lines, add `"side": "before"` and use the old file. Lines must
  appear in the diff, within 12 lines of an edit.
- **`check`** is for real doubts you found while reading. Leave it out otherwise.

## 3. Write it plainly

Write for someone who has not seen the change and reads one step at a time.

- Start with the point. The summary's first sentence says what someone can now do, or what no longer goes wrong. Two or three sentences in all, with no file or function names.
- Give each step one idea. In why, say what the problem was, then what the change does about it, in one to three short sentences. Split a step that needs more.
- Start each note with what its lines do or decide, then say why that matters or what breaks without it. One to three short sentences. Don't read the code aloud or repeat the step.
- Say who or what acts, and what it does. Write "the server rejects a request without a token", not "the admission gate enforces token presence".
- Use everyday words. Explain a technical or project term in the sentence that first needs it. Call each thing by one name throughout, the one the code or the screen uses.
- Be specific: the number, the name, the case that failed. A short example of before and after beats a general claim.
- Let each step stand alone. Name the thing again instead of writing "as above" or "the former".
- Keep a cause or condition the reader needs, and say what you did not check. Cut everything else: openings such as "This step", recaps, asides, metaphors and words such as "simply" or "robust".
- Keep sentences short. Use periods, not dashes or semicolons, and split a sentence that needs more than two commas.
- Write plain text, not Markdown, with a blank line between paragraphs.

Then read only the titles in order. They should tell the story of the change to someone who has not seen it. Rewrite any that need the code to make sense.

## 4. Draw what prose explains badly

Give a step a visual when its point is a shape, and none when the code is
clearer. Keep labels under 40 characters. A box with a `path` opens that file's
note; in a `flow`, one with a `step` opens that step.

| The point is | `kind` | Fields besides `label` |
|---|---|---|
| decisions, states, how parts connect | `flow` | `nodes` (`id`, `label`, `at`, optional `detail`, `path`, `step`, `tone`: `good` or `bad`), `edges` (`from`, `to`, optional `label`, `both`) |
| who calls whom, in order | `sequence` | `lanes` (`id`, `label`, optional `detail`, `path`), `messages` (`from`, `to`, `text`, optional `tone`) |
| tables, types and their relations | `entities` | `boxes` (`id`, `label`, `at`, `fields`: `[name, type]` pairs, optional `path`), `links` (`from`, `to`, and `label` or `ends` such as `["1", "0..n"]`) |
| values, limits, before and after | `table` | `head`, `rows` |
| SQL, config, a usage example | `code` | `lang`, `text`; start lines with `+` or `-` to show a change |

`at` is `[column, row]` from 0, up to `[11, 29]`. Leave an empty cell where a
line has to pass: nothing stops one from running through a box. A drawing with a
repeated `id` or cell, a line to an unknown `id`, a `step` that doesn't exist or
a table row of the wrong length is replaced by the reason.

## 5. Check, then publish

Nothing checks the notes for you: the page looks for each `quote` in the diff
and tells the reader when it isn't there. Before publishing, check that:

- every `quote` matches the file, and its lines are in the diff
- every changed file has a note, or you can say why it doesn't matter

Pass the JSON to `widget_open`. Without muxsy's MCP tools, save it outside the
checkout, or it becomes one of the changes, and run
`muxsy widget < walkthrough.json`. The data can be up to 256 KiB.

The page compares the checkout your pane is in. To explain a worktree elsewhere,
work from an agent in that worktree.

Keep the returned `id` and `revision`. To update a walkthrough, pass both
with the whole new `data`. For one published earlier, find the `id` with
`widget_read` or `muxsy widget --read`. If the revision changed, read that
id again and reconcile before publishing. Notes follow lines that only
moved, but edited lines need new notes.

Tell the user it is under **More**, in **Guide** and **Annotated diff**, and name
anything you left out.
