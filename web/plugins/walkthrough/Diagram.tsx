import {
  Row,
  sourceStyles,
  useCodeMarkup,
  type Gutters,
  type Line,
} from "@muxsy/sdk";
import {
  useId,
  useMemo,
  useState,
  type KeyboardEvent,
  type ReactNode,
} from "react";
import styles from "./diagram.module.css";
import { drawingProblems } from "./drawing.ts";
import type { Visual, VisualOf } from "./walkthrough.ts";

export type Follow = {
  path: (path: string) => void;
  step: (step: number) => void;
};

type Box = { x: number; y: number; width: number; height: number };

const wide = (text = "") => text.length * 7.4;

function Canvas({
  width,
  height,
  label,
  children,
}: {
  width: number;
  height: number;
  label: string;
  children: (arrow: string) => ReactNode;
}) {
  const id = useId();

  return (
    <div className={styles.canvas}>
      <svg
        viewBox={`-2 -12 ${width + 14} ${height + 16}`}
        style={{
          maxWidth: width + 14,
          minWidth: Math.min(width, Math.max(width * 0.82, 280)),
        }}
        role="group"
        aria-label={label}
      >
        <defs>
          <marker
            id={id}
            viewBox="0 0 8 8"
            refX="7"
            refY="4"
            markerWidth="7"
            markerHeight="7"
            orient="auto-start-reverse"
          >
            <path className={styles.head} d="M0 0 8 4 0 8z" />
          </marker>
        </defs>
        {children(`url(#${id})`)}
      </svg>
    </div>
  );
}

function Link({
  action,
  label,
  className,
  children,
}: {
  action?: () => void;
  label: string;
  className?: string;
  children: ReactNode;
}) {
  if (!action) {
    return <g className={className}>{children}</g>;
  }

  function keys(event: KeyboardEvent) {
    if (event.key === "Enter" || event.key === " ") {
      event.preventDefault();
      action?.();
    }
  }

  return (
    <g
      className={`${styles.link} ${className ?? ""}`}
      role="button"
      tabIndex={0}
      aria-label={label}
      onClick={action}
      onKeyDown={keys}
    >
      {children}
    </g>
  );
}

function flowLine(from: Box, to: Box) {
  if (from.y === to.y) {
    const right = to.x > from.x;
    const start = right ? from.x + from.width : from.x;
    const end = right ? to.x : to.x + to.width;
    const y = from.y + from.height / 2;

    return {
      d: `M${start} ${y}H${end}`,
      x: (start + end) / 2,
      y: y - 7,
      anchor: "middle" as const,
    };
  }

  const down = to.y > from.y;
  const x = to.x + to.width / 2;
  const end = down ? to.y : to.y + to.height;

  if (from.x === to.x) {
    const start = down ? from.y + from.height : from.y;

    return {
      d: `M${x} ${start}V${end}`,
      x: x + 8,
      y: (start + end) / 2 + 4,
      anchor: "start" as const,
    };
  }

  const y = from.y + from.height / 2;
  const start = to.x > from.x ? from.x + from.width : from.x;

  return {
    d: `M${start} ${y}H${x}V${end}`,
    x: (start + x) / 2,
    y: y - 7,
    anchor: "middle" as const,
  };
}

function Flow({
  visual,
  current,
  follow,
}: {
  visual: VisualOf<"flow">;
  current?: number;
  follow: Follow;
}) {
  const width = Math.max(
    120,
    ...visual.nodes.map(
      ({ label, detail }) => Math.max(wide(label), wide(detail) * 0.92) + 28,
    ),
  );

  const height = visual.nodes.some(({ detail }) => detail) ? 54 : 42;

  const gapX = Math.max(
    52,
    ...visual.edges.map(({ label }) => wide(label) * 0.92 + 28),
  );

  const gapY = 40;

  const boxes = new Map(
    visual.nodes.map(({ id, at: [column, row] }) => [
      id,
      { x: column * (width + gapX), y: row * (height + gapY), width, height },
    ]),
  );

  const all = [...boxes.values()];

  return (
    <Canvas
      label={visual.label}
      width={Math.max(...all.map(({ x }) => x)) + width}
      height={Math.max(...all.map(({ y }) => y)) + height}
    >
      {(arrow) => (
        <>
          {visual.edges.map(({ from, to, label, both }, index) => {
            const start = boxes.get(from);
            const end = boxes.get(to);

            if (!start || !end) {
              return null;
            }

            const line = flowLine(start, end);

            return (
              <g key={index}>
                <path
                  className={styles.line}
                  d={line.d}
                  markerEnd={arrow}
                  markerStart={both ? arrow : undefined}
                />
                <text
                  className={styles.minor}
                  x={line.x}
                  y={line.y}
                  textAnchor={line.anchor}
                >
                  {label}
                </text>
              </g>
            );
          })}
          {visual.nodes.map(({ id, label, detail, tone, path, step }) => {
            const { x, y } = boxes.get(id) ?? { x: 0, y: 0 };
            let action: (() => void) | undefined;

            if (step) {
              action = () => follow.step(step);
            } else if (path) {
              action = () => follow.path(path);
            }

            return (
              <Link
                key={id}
                action={action}
                label={step ? `Step ${step}: ${label}` : `${label}, show code`}
                className={
                  step && step === current ? styles.current : undefined
                }
              >
                <rect
                  className={styles.box}
                  data-tone={tone}
                  x={x}
                  y={y}
                  width={width}
                  height={height}
                  rx={7}
                />
                <text
                  className={styles.name}
                  x={x + width / 2}
                  y={y + height / 2 + (detail ? -3 : 5)}
                  textAnchor="middle"
                >
                  {label}
                </text>
                {detail ? (
                  <text
                    className={styles.minor}
                    x={x + width / 2}
                    y={y + height / 2 + 14}
                    textAnchor="middle"
                  >
                    {detail}
                  </text>
                ) : null}
                {step ? (
                  <>
                    <rect
                      className={styles.box}
                      x={x + width - 13}
                      y={y - 9}
                      width={20}
                      height={20}
                      rx={5}
                    />
                    <text
                      className={styles.minor}
                      x={x + width - 3}
                      y={y + 5}
                      textAnchor="middle"
                    >
                      {step}
                    </text>
                  </>
                ) : null}
              </Link>
            );
          })}
        </>
      )}
    </Canvas>
  );
}

function Sequence({
  visual,
  follow,
}: {
  visual: VisualOf<"sequence">;
  follow: Follow;
}) {
  const width = Math.max(
    120,
    ...visual.lanes.map(
      ({ label, detail }) => Math.max(wide(label), wide(detail) * 0.92) + 28,
    ),
  );

  const at = new Map(visual.lanes.map(({ id }, index) => [id, index]));

  const longest = Math.max(
    ...visual.messages.map(
      ({ from, to, text }) =>
        (wide(text) + 24) /
        Math.abs((at.get(from) ?? 0) - (at.get(to) ?? 1) || 1),
    ),
  );

  const gap = Math.max(width + 32, longest);
  const height = 60 + visual.messages.length * 38;
  const x = (id: string) => width / 2 + (at.get(id) ?? 0) * gap;

  return (
    <Canvas
      label={visual.label}
      width={width + (visual.lanes.length - 1) * gap}
      height={height}
    >
      {(arrow) => (
        <>
          {visual.lanes.map(({ id, label, detail, path }) => (
            <Link
              key={id}
              label={`${label}, show code`}
              action={path ? () => follow.path(path) : undefined}
            >
              <path className={styles.life} d={`M${x(id)} 46V${height}`} />
              <rect
                className={styles.box}
                x={x(id) - width / 2}
                y={0}
                width={width}
                height={46}
                rx={7}
              />
              <text
                className={styles.name}
                x={x(id)}
                y={detail ? 20 : 28}
                textAnchor="middle"
              >
                {label}
              </text>
              <text
                className={styles.minor}
                x={x(id)}
                y={37}
                textAnchor="middle"
              >
                {detail}
              </text>
            </Link>
          ))}
          {visual.messages.map(({ from, to, text, tone }, index) => {
            const y = 82 + index * 38;

            return (
              <g key={index}>
                <path
                  className={styles.line}
                  data-tone={tone}
                  d={`M${x(from)} ${y}H${x(to)}`}
                  markerEnd={arrow}
                />
                <text x={(x(from) + x(to)) / 2} y={y - 7} textAnchor="middle">
                  {text}
                </text>
              </g>
            );
          })}
        </>
      )}
    </Canvas>
  );
}

function entityLine(from: Box, to: Box) {
  if (from.x === to.x) {
    const down = to.y > from.y;
    const x = from.x + Math.min(from.width, to.width) / 2;
    const start = down ? from.y + from.height : from.y;
    const end = down ? to.y : to.y + to.height;

    return {
      d: `M${x} ${start}V${end}`,
      middle: [x + 8, (start + end) / 2 + 4],
      ends: [
        [x + 8, start + 14],
        [x + 8, end - 6],
      ],
      middleAnchor: "start",
      endAnchors: ["start", "start"],
    } as const;
  }

  const right = to.x > from.x;
  const start = right ? from.x + from.width : from.x;
  const end = right ? to.x : to.x + to.width;
  const turn = right ? start + 26 : start - 26;
  const y = from.y + Math.min(from.height, 60) / 2 + 12;
  // Lines from different rows meet the box at different heights.
  const target = Math.max(to.y + 16, Math.min(y, to.y + to.height - 10));
  const near = right ? 5 : -5;

  return {
    d: `M${start} ${y}H${turn}V${target}H${end}`,
    middle: [(turn + end) / 2, target - 7],
    ends: [
      [start + near, y - 6],
      [end - near, target - 6],
    ],
    middleAnchor: "middle",
    endAnchors: right
      ? (["start", "end"] as const)
      : (["end", "start"] as const),
  } as const;
}

function sizes(count: number, entries: readonly (readonly [number, number])[]) {
  return Array.from({ length: count }, (_, index) =>
    Math.max(
      0,
      ...entries.flatMap(([at, size]) => (at === index ? [size] : [])),
    ),
  );
}

const total = (values: readonly number[], gap: number) =>
  values.reduce((sum, value) => sum + value + gap, 0);

function Entities({
  visual,
  follow,
}: {
  visual: VisualOf<"entities">;
  follow: Follow;
}) {
  const tall = (fields: readonly unknown[]) =>
    fields.length ? 40 + fields.length * 20 : 32;

  const gapX = Math.max(
    76,
    ...visual.links.map(({ label, ends }) =>
      Math.max(wide(label) + 60, wide(ends?.join("")) + 40),
    ),
  );

  const gapY = 40;

  const columns = sizes(
    Math.max(...visual.boxes.map(({ at }) => at[0])) + 1,
    visual.boxes.map(({ label, at, fields }) => [
      at[0],
      Math.max(
        120,
        wide(label) + 24,
        ...fields.map(([name, type]) => wide(name) + wide(type) + 36),
      ),
    ]),
  );

  const rows = sizes(
    Math.max(...visual.boxes.map(({ at }) => at[1])) + 1,
    visual.boxes.map(({ at, fields }) => [at[1], tall(fields)]),
  );

  const boxes = new Map(
    visual.boxes.map(({ id, at: [column, row], fields }) => [
      id,
      {
        x: total(columns.slice(0, column), gapX),
        y: total(rows.slice(0, row), gapY),
        width: columns[column] ?? 0,
        height: tall(fields),
      },
    ]),
  );

  return (
    <Canvas
      label={visual.label}
      width={total(columns, gapX) - gapX}
      height={total(rows, gapY) - gapY}
    >
      {(arrow) => (
        <>
          {visual.links.map(({ from, to, label, ends }, index) => {
            const start = boxes.get(from);
            const end = boxes.get(to);

            if (!start || !end) {
              return null;
            }

            const line = entityLine(start, end);
            const [first, last] = line.endAnchors;

            return (
              <g key={index}>
                <path
                  className={styles.line}
                  d={line.d}
                  markerEnd={ends ? undefined : arrow}
                />
                <text
                  className={styles.minor}
                  x={line.middle[0]}
                  y={line.middle[1]}
                  textAnchor={line.middleAnchor}
                >
                  {label}
                </text>
                <text
                  className={styles.minor}
                  x={line.ends[0][0]}
                  y={line.ends[0][1]}
                  textAnchor={first}
                >
                  {ends?.[0]}
                </text>
                <text
                  className={styles.minor}
                  x={line.ends[1][0]}
                  y={line.ends[1][1]}
                  textAnchor={last}
                >
                  {ends?.[1]}
                </text>
              </g>
            );
          })}
          {visual.boxes.map(({ id, label, fields, path }) => {
            const { x, y, width, height } = boxes.get(id) ?? {
              x: 0,
              y: 0,
              width: 0,
              height: 0,
            };

            return (
              <Link
                key={id}
                label={`${label}, show code`}
                action={path ? () => follow.path(path) : undefined}
              >
                <rect
                  className={styles.box}
                  x={x}
                  y={y}
                  width={width}
                  height={height}
                  rx={7}
                />
                <text className={styles.name} x={x + 10} y={y + 21}>
                  {label}
                </text>
                {fields.length ? (
                  <path
                    className={styles.divide}
                    d={`M${x} ${y + 31}H${x + width}`}
                  />
                ) : null}
                {fields.map(([name, type], index) => (
                  <g key={index}>
                    <text
                      className={styles.field}
                      x={x + 10}
                      y={y + 50 + index * 20}
                    >
                      {name}
                    </text>
                    <text
                      className={styles.minor}
                      x={x + width - 10}
                      y={y + 50 + index * 20}
                      textAnchor="end"
                    >
                      {type}
                    </text>
                  </g>
                ))}
              </Link>
            );
          })}
        </>
      )}
    </Canvas>
  );
}

const kinds = { "+": "added", "-": "deleted" } as const;
const still: Gutters = { enabled: false, pick: () => {} };

function CodeSample({ visual: { lang, text } }: { visual: VisualOf<"code"> }) {
  const view = useMemo(
    () => [
      {
        lines: text.split("\n").map((row, index): Line => {
          const mark = row[0];

          return mark === "+" || mark === "-"
            ? { kind: kinds[mark], text: row.slice(1), after: index + 1 }
            : { kind: "same", text: row, after: index + 1 };
        }),
      },
    ],
    [text],
  );

  const { markup } = useCodeMarkup(`sample.${lang}`, view, false);

  return (
    <div className={sourceStyles.patchRows} data-wrap="true">
      {view[0]?.lines.map((line, index) => (
        <Row
          key={index}
          line={line}
          side="after"
          hunk={0}
          gutters={still}
          markup={markup}
        />
      ))}
    </div>
  );
}

function Drawing({
  visual,
  current,
  follow,
}: {
  visual: Visual;
  current?: number;
  follow: Follow;
}) {
  switch (visual.kind) {
    case "flow":
      return <Flow visual={visual} current={current} follow={follow} />;
    case "sequence":
      return <Sequence visual={visual} follow={follow} />;
    case "entities":
      return <Entities visual={visual} follow={follow} />;
    case "code":
      return <CodeSample visual={visual} />;
    case "table":
      return (
        <div className={styles.canvas}>
          <table>
            <thead>
              <tr>
                {visual.head.map((cell, at) => (
                  <th key={at}>{cell}</th>
                ))}
              </tr>
            </thead>
            <tbody>
              {visual.rows.map((row, index) => (
                <tr key={index}>
                  {row.map((cell, at) => (
                    <td key={at}>{cell}</td>
                  ))}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      );
  }
}

/** Drawings of one step, one at a time. Boxes that name a file or step can be followed. */
export function Diagrams({
  visuals,
  steps,
  current,
  follow,
}: {
  visuals: readonly Visual[];
  /** How many steps a box can open. */
  steps: number;
  current?: number;
  follow: Follow;
}) {
  const [selected, select] = useState(0);
  const visual = visuals[selected] ?? visuals[0];

  if (!visual) {
    return null;
  }

  const problems = drawingProblems(visual, steps);

  return (
    <figure className={styles.figure}>
      <figcaption>
        {visuals.length > 1 ? (
          visuals.map(({ label }, index) => (
            <button
              type="button"
              key={index}
              aria-pressed={visual === visuals[index]}
              onClick={() => select(index)}
            >
              {label}
            </button>
          ))
        ) : (
          <span>{visual.label}</span>
        )}
      </figcaption>
      {problems.length ? (
        <div className={styles.canvas} role="status">
          <p>This drawing cannot be shown.</p>
          <ul>
            {problems.map((problem) => (
              <li key={problem}>{problem}</li>
            ))}
          </ul>
        </div>
      ) : (
        <Drawing
          key={selected}
          visual={visual}
          current={current}
          follow={follow}
        />
      )}
    </figure>
  );
}
