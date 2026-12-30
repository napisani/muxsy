import type { DiffPlace } from "@muxsy/sdk";
import { Schema } from "effect";

const Text = Schema.NonEmptyString;
const Index = Schema.Int.check(Schema.isGreaterThanOrEqualTo(0));
const Count = Schema.Int.check(Schema.isGreaterThan(0));
const Path = Schema.optional(Text);

/** Column, then row, both from 0. Drawing takes room for every cell up to these. */
const Cell = Schema.Tuple([
  Index.check(Schema.isLessThanOrEqualTo(11)),
  Index.check(Schema.isLessThanOrEqualTo(29)),
]);

const Flow = Schema.Struct({
  kind: Schema.Literal("flow"),
  label: Text,
  nodes: Schema.NonEmptyArray(
    Schema.Struct({
      id: Text,
      label: Text,
      at: Cell,
      detail: Schema.optional(Text),
      tone: Schema.optional(Schema.Literals(["good", "bad"])),
      path: Path,
      step: Schema.optional(Count),
    }),
  ),
  edges: Schema.Array(
    Schema.Struct({
      from: Text,
      to: Text,
      label: Schema.optional(Text),
      both: Schema.optional(Schema.Boolean),
    }),
  ),
});

const Sequence = Schema.Struct({
  kind: Schema.Literal("sequence"),
  label: Text,
  lanes: Schema.NonEmptyArray(
    Schema.Struct({
      id: Text,
      label: Text,
      detail: Schema.optional(Text),
      path: Path,
    }),
  ),
  messages: Schema.NonEmptyArray(
    Schema.Struct({
      from: Text,
      to: Text,
      text: Text,
      tone: Schema.optional(Schema.Literals(["good", "bad"])),
    }),
  ),
});

const Entities = Schema.Struct({
  kind: Schema.Literal("entities"),
  label: Text,
  boxes: Schema.NonEmptyArray(
    Schema.Struct({
      id: Text,
      label: Text,
      at: Cell,
      fields: Schema.Array(Schema.Tuple([Schema.String, Schema.String])),
      path: Path,
    }),
  ),
  links: Schema.Array(
    Schema.Struct({
      from: Text,
      to: Text,
      label: Schema.optional(Text),
      ends: Schema.optional(Schema.Tuple([Schema.String, Schema.String])),
    }),
  ),
});

const Table = Schema.Struct({
  kind: Schema.Literal("table"),
  label: Text,
  head: Schema.NonEmptyArray(Schema.String),
  rows: Schema.Array(Schema.Array(Schema.String)),
});

const Code = Schema.Struct({
  kind: Schema.Literal("code"),
  label: Text,
  lang: Text,
  text: Text,
});

export const Visual = Schema.Union([Flow, Sequence, Entities, Table, Code]);

export type Visual = typeof Visual.Type;

export type VisualOf<K extends Visual["kind"]> = Extract<Visual, { kind: K }>;

const Note = Schema.Struct({
  path: Text,
  side: Schema.optional(Schema.Literals(["before", "after"])),
  start: Count,
  /** The lines the note is about, as they were when it was written. */
  quote: Text,
  text: Text,
});

/** What an agent passes as a widget's data. The request tells it the format (request.ts). */
export const Walkthrough = Schema.Struct({
  kind: Schema.Literal("walkthrough"),
  title: Text,
  summary: Text,
  comparison: Schema.Literals(["worktree", "published", "everything"]),
  overview: Schema.optional(Visual),
  steps: Schema.NonEmptyArray(
    Schema.Struct({
      title: Text,
      why: Text,
      check: Schema.optional(Text),
      supporting: Schema.optional(Schema.Boolean),
      visuals: Schema.optional(Schema.Array(Visual)),
      notes: Schema.NonEmptyArray(Note),
    }),
  ),
});

export type Walkthrough = typeof Walkthrough.Type;

export type Step = Walkthrough["steps"][number];

export type Note = typeof Note.Type;

type Numbered = { text: string; before?: number; after?: number };

type Hunks = readonly { lines: readonly Numbered[] }[];

/** Trailing space is easily lost when an agent copies a line. */
const quoted = (text: string) => text.trimEnd();

function sideLines(lines: readonly Numbered[], side: DiffPlace["side"]) {
  return lines.flatMap((line, at) => {
    const number = line[side];

    return number === undefined
      ? []
      : [{ at, number, text: quoted(line.text) }];
  });
}

/** Finds a note's lines in the current diff. Lines that moved are followed only when one place matches. */
export function locate(
  hunks: Hunks,
  { side = "after", start, quote }: Pick<Note, "side" | "start" | "quote">,
): DiffPlace | undefined {
  const wanted = quote.replace(/\n$/, "").split("\n").map(quoted);
  const places: { place: DiffPlace; number: number }[] = [];

  for (const [hunk, { lines }] of hunks.entries()) {
    const own = sideLines(lines, side);

    for (const [index, { at, number }] of own.entries()) {
      const last = own[index + wanted.length - 1];

      if (
        last &&
        wanted.every((text, line) => text === own[index + line]?.text)
      ) {
        places.push({
          place: { hunk, first: at, last: last.at, side },
          number,
        });
      }
    }
  }

  const found =
    places.find(({ number }) => number === start) ??
    (places.length === 1 ? places[0] : undefined);

  return found?.place;
}

/** One-based numbers of the steps with a note on this file. */
export function stepsOn(
  steps: readonly { notes: readonly { path: string }[] }[],
  path: string,
): number[] {
  return steps.flatMap(({ notes }, index) =>
    notes.some((note) => note.path === path) ? [index + 1] : [],
  );
}

/** Names the steps that have a note on each file. */
export function stepTags(
  tour: Walkthrough,
  files: readonly { path: string }[],
) {
  return new Map(
    files.flatMap(({ path }) => {
      const steps = stepsOn(tour.steps, path);

      return steps.length
        ? [
            [
              path,
              { text: steps.join(" "), label: `In step ${steps.join(", ")}` },
            ] as const,
          ]
        : [];
    }),
  );
}

/** Files the walkthrough leaves out. */
export function uncovered<File extends { path: string }>(
  tour: Walkthrough,
  files: readonly File[],
): File[] {
  return files.filter((file) => !stepsOn(tour.steps, file.path).length);
}
