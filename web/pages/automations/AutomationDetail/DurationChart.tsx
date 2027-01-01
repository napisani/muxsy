import { useState } from "react";
import {
  Bar,
  BarChart,
  CartesianGrid,
  ResponsiveContainer,
  YAxis,
} from "recharts";
import type { AutomationRun } from "../../../api/contracts.ts";
import {
  chartScale,
  durationLabel,
  durationMs,
  programOutcome,
  workLabel,
} from "../automations.ts";
import styles from "./AutomationDetail.module.css";

const colors = new Map([
  ["done", "var(--color-lamp-done)"],
  ["skipped", "var(--color-text-faint)"],
  ["failed", "var(--color-lamp-fail)"],
  ["interrupted", "var(--color-lamp-ask)"],
  ["running", "var(--color-lamp-work)"],
]);

const metrics = {
  automation: "Automation duration",
  agent: "Agent time",
  tokens: "Tokens",
};

type Metric = keyof typeof metrics;

function point(run: AutomationRun, now: number) {
  const work = run.agent_work;
  const usage = work?.tokens;
  const outcome = run.outcome || "running";

  return {
    id: run.id,
    outcome,
    automation: durationMs(run, now),
    agent: work?.duration_ms,
    tokens: usage && usage.input + usage.output,
    input: usage?.input,
    output: usage?.output,
  };
}

function Plot({
  data,
  metric,
  index,
}: {
  data: ReturnType<typeof point>[];
  metric: Metric;
  index: number;
}) {
  const peak = Math.max(...data.map((d) => d[metric] ?? 0));
  const { half, label } = chartScale(peak, metric === "tokens");
  const value = data[index]?.[metric];

  const format =
    metric === "tokens" ? (n: number) => n.toLocaleString() : durationLabel;

  return (
    <div aria-hidden="true">
      <div className={styles.metric}>
        <strong>{metrics[metric]}</strong>
        <span>{value === undefined ? "—" : format(value)}</span>
      </div>
      <div className={styles.plot}>
        <ResponsiveContainer width="100%" height="100%">
          <BarChart
            data={
              metric === "automation"
                ? data.map((d) => ({ ...d, fill: colors.get(d.outcome) }))
                : data
            }
            accessibilityLayer={false}
            margin={{ top: 8, left: 0, right: 0, bottom: 8 }}
            barCategoryGap="16%"
          >
            <CartesianGrid vertical={false} stroke="var(--color-rule-strong)" />
            <YAxis
              width={52}
              domain={[0, 2 * half]}
              ticks={[0, half, 2 * half]}
              interval={0}
              tickFormatter={label}
              tickLine={false}
              axisLine={false}
              tick={{ fill: "var(--color-text-muted)" }}
            />
            {metric === "tokens" ? (
              <>
                <Bar
                  dataKey="input"
                  stackId="usage"
                  fill="var(--ansi-4)"
                  isAnimationActive={false}
                />
                <Bar
                  dataKey="output"
                  stackId="usage"
                  fill="var(--color-lamp-ask)"
                  isAnimationActive={false}
                />
              </>
            ) : (
              <Bar
                dataKey={metric}
                fill="var(--color-lamp-work)"
                isAnimationActive={false}
                minPointSize={metric === "automation" ? 3 : 0}
              />
            )}
          </BarChart>
        </ResponsiveContainer>
        <div className={styles.columns}>
          {data.map((d, i) => (
            <span
              key={d.id}
              data-selected={index === i}
              style={{ color: colors.get(d.outcome) }}
            >
              {d[metric] === undefined && missing(d.outcome)}
              {d[metric] === 0 && metric !== "automation" && "0"}
            </span>
          ))}
        </div>
      </div>
    </div>
  );
}

function missing(outcome: string) {
  switch (outcome) {
    case "failed":
      return "×";
    case "skipped":
      return "·";
    default:
      return "—";
  }
}

export default function DurationChart({
  runs,
  now,
}: {
  runs: readonly AutomationRun[];
  now: number;
}) {
  const [inspected, setInspected] = useState<string>();
  const found = runs.findIndex((run) => run.id === inspected);
  const index = found < 0 ? runs.length - 1 : found;
  const run = runs[index];

  if (!run) {
    return null;
  }

  function inspect(position: number) {
    setInspected(position === runs.length - 1 ? undefined : runs[position]?.id);
  }

  const data = runs.map((entry) => point(entry, now));
  const timed = data.some((d) => d.agent !== undefined);
  const measured = data.some((d) => d.tokens !== undefined);

  const description = [
    new Date(run.started).toLocaleString(undefined, {
      month: "short",
      day: "numeric",
      hour: "numeric",
      minute: "2-digit",
      second: "2-digit",
    }),
    programOutcome(run.outcome),
    "automation " + durationLabel(durationMs(run, now)),
    timed && (workLabel(run) || "Agent time —"),
    measured && !run.agent_work?.tokens && "tokens —",
    run.reason,
  ]
    .filter(Boolean)
    .join(" · ");

  return (
    <figure className={styles.history} aria-label="Automation run history">
      <div className={styles.plots}>
        <Plot
          data={data}
          metric={timed ? "agent" : "automation"}
          index={index}
        />
        {measured && <Plot data={data} metric="tokens" index={index} />}
        {runs.length > 1 && (
          <input
            type="range"
            min={0}
            max={runs.length - 1}
            value={index}
            aria-label="Inspect run, oldest to newest"
            aria-valuetext={description}
            onChange={(event) => inspect(event.currentTarget.valueAsNumber)}
            onPointerMove={(event) => {
              if (event.pointerType === "mouse") {
                const { left, width } =
                  event.currentTarget.getBoundingClientRect();

                const position = Math.floor(
                  ((event.clientX - left) * runs.length) / width,
                );

                inspect(position);
              }
            }}
          />
        )}
      </div>
      <div className={styles.legend}>
        {measured && (
          <>
            <span>
              <i style={{ backgroundColor: "var(--ansi-4)" }} />
              Input
            </span>
            <span>
              <i style={{ backgroundColor: "var(--color-lamp-ask)" }} />
              Output
            </span>
          </>
        )}
        {[...colors].map(([label, color]) => {
          const count = data.filter((d) => d.outcome === label).length;

          return (
            count > 0 && (
              <span key={label}>
                {!timed && <i style={{ backgroundColor: color }} />}
                {timed && missing(label) !== "—" && (
                  <b style={{ color }}>{missing(label)}</b>
                )}
                {count} {programOutcome(label)}
              </span>
            )
          );
        })}
      </div>
      <figcaption>
        {index + 1}/{runs.length} · {description}
      </figcaption>
    </figure>
  );
}
