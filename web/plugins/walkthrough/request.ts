import type { Walkthrough } from "./walkthrough.ts";

/** What the agent is shown to copy. */
export const example: Walkthrough = {
  kind: "walkthrough",
  title: "Retries",
  summary: "What the change does for the person using it.",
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
      why: "The idea and the reason for it.",
      check: "Optional: a real doubt to verify.",
      notes: [
        {
          path: "call.go",
          start: 12,
          quote: "const tries = 3\nconst wait = time.Second",
          text: "What the code cannot say.",
        },
      ],
    },
  ],
};

/** Everything an agent needs to publish, so that it works without the muxsy-walkthrough skill. */
export const instructions = `Read every changed file first. Then publish the walkthrough as a muxsy widget, with widget_open or \`muxsy widget\`: a title, a line of html such as "<p>Open More, then Guide.</p>", and up to 32 KiB of data in this format:

${JSON.stringify(example)}

- comparison is worktree (uncommitted work against HEAD), published (what this branch's open review has, such as its pull request) or everything (that plus local work).
- steps follow the ideas, not the file list: the core change first, wiring and tests last with "supporting": true. Titles state what is now true.
- quote copies whole lines from the file, which begin at line start. They must be in the diff, within 12 lines of an edit. For removed lines, add "side": "before" and use the old file's lines.
- overview, and a list of visuals on a step, are optional drawings with a kind and a label. flow: nodes, edges. sequence: lanes [{id, label, detail?, path?}], messages [{from, to, text}]. entities: boxes [{id, label, at, fields: [[name, type]], path?}], links [{from, to, label?}]. table: head [cell], rows [[cell]]. code: lang, text. at is [column, row] from 0, up to [11, 29]; no line may cross a box. Keep labels under 40 characters.

To replace a walkthrough, pass its widget id with the new data. Say which files you left out.`;

export const request = (topic: string) =>
  `Walk me through ${topic ? `this: ${topic}` : "the current changes."}\n\n${instructions}`;
