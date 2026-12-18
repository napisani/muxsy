import { useState } from "react";
import { Bar, BarChart, ResponsiveContainer, YAxis } from "recharts";
import type { AutomationRun } from "../../../api/contracts.ts";
import { durationLabel, durationMs } from "../automations.ts";
import styles from "./AutomationDetail.module.css";

const colors = new Map([
  ["done", "var(--color-lamp-done)"],
  ["skipped", "var(--color-text-faint)"],
  ["failed", "var(--color-lamp-fail)"],
  ["interrupted", "var(--color-lamp-ask)"],
  ["running", "var(--color-lamp-work)"],
]);

const date: Intl.DateTimeFormatOptions = { month: "short", day: "numeric", hour: "numeric", minute: "2-digit", second: "2-digit" };

export default function DurationChart({ runs, now }: { runs: readonly AutomationRun[]; now: number }) {
  const [inspected, setInspected] = useState<string>();

  const data = runs.map((run) => {
    const outcome = run.outcome || "running";

    return {
      run, outcome, duration: durationMs(run, now), fill: colors.get(outcome),
      stroke: run.id === inspected ? "var(--color-text-strong)" : "none",
    };
  });

  const peak = Math.max(...data.map((point) => point.duration));
  const index = data.findIndex(({ run }) => run.id === inspected);
  const selected = data[index] ?? data.at(-1);

  if (!selected) {
    return null;
  }

  const { run, outcome, duration } = selected;
  const description = [new Date(run.started).toLocaleString(undefined, date), outcome, durationLabel(duration), run.reason].filter(Boolean).join(" · ");

  return (
    <figure className={styles.history} aria-label="Automation duration">
      <figcaption>
        <strong>Automation duration</strong>
        <span>{data.length} {data.length === 1 ? "run" : "runs"} · max {durationLabel(peak)}</span>
      </figcaption>
      <div className={styles.plot} style={{ maxWidth: `${data.length * 34}px` }}>
        <ResponsiveContainer width="100%" height="100%">
          <BarChart data={data} accessibilityLayer={false} aria-hidden="true" margin={{ top: 0, left: 0, right: 0, bottom: 0 }}>
            <YAxis hide domain={[0, Math.max(1, peak)]} />
            <Bar dataKey="duration" isAnimationActive={false} minPointSize={3} />
          </BarChart>
        </ResponsiveContainer>
        {data.length > 1 ? (
          <input type="range" min={0} max={data.length - 1} value={index < 0 ? data.length - 1 : index}
            aria-label="Inspect run, oldest to newest" aria-valuetext={description}
            onChange={(event) => setInspected(data[event.currentTarget.valueAsNumber]?.run.id)}
            onFocus={() => setInspected(run.id)}
            onPointerMove={(event) => {
              if (event.pointerType === "mouse") {
                const { left, width } = event.currentTarget.getBoundingClientRect();
                setInspected(data[Math.floor((event.clientX - left) * data.length / width)]?.run.id);
              }
            }}
            onPointerLeave={(event) => {
              if (event.pointerType === "mouse" && !event.currentTarget.matches(":focus-visible")) {
                setInspected(undefined);
              }
            }}
            onBlur={() => setInspected(undefined)} />
        ) : null}
      </div>
      <div className={styles.legend}>
        {[...colors].map(([label, color]) => {
          const count = data.filter((point) => point.outcome === label).length;

          return count > 0 ? <span key={label}><i style={{ backgroundColor: color }} />{count} {label}</span> : null;
        })}
      </div>
      <p>{index < 0 ? "Latest: " : ""}{description}</p>
    </figure>
  );
}
