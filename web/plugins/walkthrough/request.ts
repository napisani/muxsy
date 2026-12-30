import type { Walkthrough } from "./walkthrough.ts";

/** What the agent is shown to copy. */
export const example: Walkthrough = {
  kind: "walkthrough",
  title: "Retries",
  summary:
    "A call that fails is now tried again before anyone sees an error. Most failures here pass within a second.",
  comparison: "worktree",
  overview: {
    kind: "flow",
    label: "How it connects",
    nodes: [
      { id: "call", label: "Call", detail: "call.go", at: [0, 0], step: 1 },
      { id: "log", label: "Log", at: [1, 0], path: "log.go" },
    ],
    edges: [{ from: "call", to: "log", label: "failure" }],
  },
  steps: [
    {
      title: "A call tries three times",
      why: "The service drops about one call in fifty. One failure used to end the whole import, so a call now gets two more chances.",
      check:
        "A call that writes could run twice. I did not find where the service ignores a repeat.",
      notes: [
        {
          path: "call.go",
          start: 12,
          quote: "const tries = 3\nconst wait = time.Second",
          text: "Three tries take at most two seconds. The page gives up after five, so more tries would not help.",
        },
      ],
    },
  ],
};

/** How to write it, for a reader new to the change. The muxsy-walkthrough skill has the same rules. */
export const writing = `- Start with the point. The summary's first sentence says what someone can now do, or what no longer goes wrong. Two or three sentences in all, with no file or function names.
- Give each step one idea. In why, say what the problem was, then what the change does about it, in one to three short sentences. Split a step that needs more.
- Start each note with what its lines do or decide, then say why that matters or what breaks without it. One to three short sentences. Don't read the code aloud or repeat the step.
- Say who or what acts, and what it does. Write "the server rejects a request without a token", not "the admission gate enforces token presence".
- Use everyday words. Explain a technical or project term in the sentence that first needs it. Call each thing by one name throughout, the one the code or the screen uses.
- Be specific: the number, the name, the case that failed. A short example of before and after beats a general claim.
- Let each step stand alone. Name the thing again instead of writing "as above" or "the former".
- Keep a cause or condition the reader needs, and say what you did not check. Cut everything else: openings such as "This step", recaps, asides, metaphors and words such as "simply" or "robust".
- Keep sentences short. Use periods, not dashes or semicolons, and split a sentence that needs more than two commas.
- Write plain text, not Markdown, with a blank line between paragraphs.`;

export const lastCheck =
  "Then read only the titles in order. They should tell the story of the change to someone who has not seen it. Rewrite any that need the code to make sense.";

/** Everything an agent needs to publish, so that it works without the muxsy-walkthrough skill. */
export const instructions = `Read every changed file first. Then publish the walkthrough as a muxsy widget, with widget_open or \`muxsy widget\`: a title, a line of html such as "<p>Open More, then Guide.</p>", and up to 256 KiB of data in this format:

${JSON.stringify(example)}

- comparison is worktree (uncommitted work against HEAD), published (what this branch's open review has, such as its pull request) or everything (that plus local work).
- steps follow the ideas, not the file list: the core change first, wiring and tests last with "supporting": true. Three to eight steps suit most changes. Titles state what is now true.
- quote copies whole lines from the file, which begin at line start. They must be in the diff, within 12 lines of an edit. For removed lines, add "side": "before" and use the old file's lines.
- check is optional: a real doubt the reader should verify.
- overview, and a list of visuals on a step, are optional drawings with a kind and a label. flow: nodes, edges. sequence: lanes [{id, label, detail?, path?}], messages [{from, to, text}]. entities: boxes [{id, label, at, fields: [[name, type]], path?}], links [{from, to, label?}]. table: head [cell], rows [[cell]]. code: lang, text. at is [column, row] from 0, up to [11, 29]; no line may cross a box. Keep labels under 40 characters.

Write for someone who has not seen the change and reads one step at a time:

${writing}

${lastCheck}

To replace a walkthrough, pass its widget id with the new data. Say which files you left out.`;

export const request = (topic: string) =>
  `Walk me through ${topic ? `this: ${topic}` : "the current changes."}\n\n${instructions}`;
