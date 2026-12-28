import type { Visual } from "./walkthrough.ts";

function repeated(what: string, values: readonly string[]): string[] {
  return [
    ...new Set(
      values.filter((value, index) => values.indexOf(value) !== index),
    ),
  ].map((value) => `${what} "${value}" is used twice.`);
}

function gridProblems(
  boxes: readonly { id: string; at: readonly [number, number] }[],
  lines: readonly { from: string; to: string }[],
): string[] {
  return [
    ...repeated(
      "ID",
      boxes.map(({ id }) => id),
    ),
    ...repeated(
      "Cell",
      boxes.map(({ at }) => at.join()),
    ),
    ...unknownEnds(boxes, lines),
  ];
}

function unknownEnds(
  boxes: readonly { id: string }[],
  lines: readonly { from: string; to: string }[],
): string[] {
  const ids = new Set(boxes.map(({ id }) => id));

  return lines.flatMap(({ from, to }) =>
    from !== to && ids.has(from) && ids.has(to)
      ? []
      : [`${from} → ${to} needs two different known IDs.`],
  );
}

/** Why a drawing would leave out or misplace something, which the schema cannot say. */
export function drawingProblems(visual: Visual, steps: number): string[] {
  switch (visual.kind) {
    case "flow":
      return [
        ...gridProblems(visual.nodes, visual.edges),
        ...visual.nodes.flatMap(({ id, step = 1 }) =>
          step > steps ? [`"${id}" opens step ${step} of ${steps}.`] : [],
        ),
      ];
    case "entities":
      return gridProblems(visual.boxes, visual.links);
    case "sequence":
      return [
        ...repeated(
          "ID",
          visual.lanes.map(({ id }) => id),
        ),
        ...unknownEnds(visual.lanes, visual.messages),
      ];
    case "table":
      return visual.rows.some((row) => row.length !== visual.head.length)
        ? ["Every row needs one cell per heading."]
        : [];
    case "code":
      return [];
  }
}
