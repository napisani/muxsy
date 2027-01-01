// An automation in words, as the picker's automations screen says it
// (present.Trigger, present.Does, and the screen's state, next and last
// columns).
import {
  LOCAL_HOST,
  type Automation,
  type AutomationRun,
} from "../../api/contracts.ts";
import { ago, compareText } from "../../model/present.ts";

const DAY_MS = 24 * 60 * 60 * 1000;

export function hostName(host: string, self?: string): string {
  return host === LOCAL_HOST ? (self ?? host) : host;
}

export function hostGroups(jobs: Automation[], self?: string) {
  const groups = Map.groupBy(jobs, (job) => hostName(job.host, self));

  return [...groups]
    .map(([host, rows]) => ({
      host,
      current: host === LOCAL_HOST || host === self,
      rows: rows.toSorted((a, b) => compareText(a.name, b.name)),
    }))
    .sort(
      (a, b) =>
        Number(b.current) - Number(a.current) || compareText(a.host, b.host),
    );
}

export function durationMs(run: AutomationRun, now: number): number {
  const elapsed =
    (run.ended ? Date.parse(run.ended) : now) - Date.parse(run.started);

  return Number.isFinite(elapsed) ? Math.max(0, elapsed) : 0;
}

function units(peak: number, tokens: boolean): [number, string] {
  if (tokens) {
    return peak >= 1000 ? [1000, "k"] : [1, ""];
  }

  if (peak >= 3_600_000) {
    return [3_600_000, "h"];
  }

  if (peak >= 60_000) {
    return [60_000, "m"];
  }

  return peak >= 1000 ? [1000, "s"] : [1, "ms"];
}

// Match the picker's scaledPlot: round up in pairs so the middle tick is exact.
export function chartScale(peak: number, tokens: boolean) {
  const [unit, suffix] = units(peak, tokens);
  const step = 10 ** Math.floor(Math.log10(Math.max(peak / unit / 2, 1)));
  const half = Math.ceil(Math.max(peak / unit, 1) / (2 * step)) * step * unit;

  return {
    half,
    label: (value: number) => (value === 0 ? "0" : value / unit + suffix),
  };
}

export function durationLabel(ms: number): string {
  if (ms < 1000) {
    return ms === 0 ? "0s" : `${ms}ms`;
  }

  if (ms < 60_000) {
    return `${Math.round(ms / 10) / 100}s`;
  }

  const seconds = Math.round(ms / 1000);

  return `${Math.floor(seconds / 60)}m ${seconds % 60}s`;
}

// trigger is when an automation runs.
export function trigger(automation: Automation): string {
  const event = automation.event;

  if (event) {
    return ["on", event.on, event.session, event.kind, event.outcome]
      .filter(Boolean)
      .join(" ");
  }

  const schedule = automation.schedule;

  if (!schedule) {
    return "";
  }

  if (schedule.every) {
    return `every ${schedule.every}`;
  }

  if (schedule.daily) {
    return schedule.weekdays.length > 0
      ? `daily ${schedule.daily} ${schedule.weekdays.join(",")}`
      : `daily ${schedule.daily}`;
  }

  return `at ${schedule.at ?? ""}`;
}

// does is what an automation does each run, in a few words.
export function does(automation: Automation): string {
  if (automation.run === "function") {
    return "runs its init.lua program";
  }

  if (automation.run) {
    return "runs a program";
  }

  if (automation.target?.new) {
    return `prompts a new ${automation.target.new}`;
  }

  return automation.target ? `prompts ${automation.target.session ?? ""}` : "";
}

function running(run: AutomationRun | undefined): boolean {
  return run !== undefined && run.started !== "" && !run.ended;
}

export function sourceLabel(source: Automation["source"]): string {
  switch (source) {
    case "config":
      return "Config";
    case "plugin":
      return "Plugin";
    case "runtime":
      return "Runtime";
    default:
      return "—";
  }
}

// stateLabel is where an automation stands, in a word or two.
export function stateLabel(automation: Automation): string {
  if (running(automation.last_run)) {
    return "⟳ running";
  }

  switch (automation.pause ?? "") {
    case "":
      return "▶ on";
    case "user":
      return "⏸ paused";
    case "cap":
      return "⏸ at cap";
    case "failing":
      return "✗ failing";
  }

  return `◌ ${automation.pause ?? ""}`;
}

// nextText is when a scheduled automation is next due.
export function nextText(automation: Automation, now: number): string {
  const due = automation.next_due
    ? Date.parse(automation.next_due)
    : Number.NaN;

  if (automation.pause || Number.isNaN(due) || due <= 0) {
    return "—";
  }

  if (due <= now) {
    return "due";
  }

  if (due - now < DAY_MS) {
    return `in ${ago(new Date(now).toISOString(), due)}`;
  }

  return new Date(due).toLocaleString([], {
    weekday: "short",
    hour: "2-digit",
    minute: "2-digit",
  });
}

function outcomeMark(outcome: string | undefined): string {
  switch (outcome) {
    case "done":
      return "✓";
    case "skipped":
      return "⤼";
    case "failed":
      return "✗";
  }

  return "⚠";
}

export function programOutcome(outcome: string | undefined): string {
  return outcome === "done" ? "program finished" : outcome || "running";
}

// lastText is how a run came out, and how long ago it started.
export function lastText(run: AutomationRun | undefined, now: number): string {
  if (!run) {
    return "never";
  }

  if (!run.ended) {
    return "running";
  }

  const age = ago(run.started, now);

  return `${outcomeMark(run.outcome)} ${programOutcome(run.outcome)} ${age === "now" ? "just now" : `${age} ago`}`;
}

export function workLabel(run: AutomationRun): string {
  const work = run.agent_work;

  if (!work) {
    return "";
  }

  const label = "Agent time " + durationLabel(work.duration_ms);
  const usage = work.tokens;

  return usage
    ? label +
        ` · ${(usage.input + usage.output).toLocaleString()} tokens (${usage.input.toLocaleString()} in, ${usage.output.toLocaleString()} out)`
    : label;
}

// runSummary is one run in a line: how it came out, when and why.
export function runSummary(run: AutomationRun, now: number): string {
  return [
    lastText(run, now),
    run.trigger,
    durationLabel(durationMs(run, now)),
    workLabel(run),
    run.reason,
  ]
    .filter(Boolean)
    .join(" · ");
}

// creatorText is where an automation came from.
export function creatorText(automation: Automation): string {
  const creator = automation.creator;

  if (automation.source === "config") {
    return `init.lua on ${automation.host}`;
  }

  if (automation.source === "plugin") {
    return "plugin on " + automation.host;
  }

  if (creator.kind === "agent") {
    return [
      `agent ${creator.agent ?? ""}`,
      creator.agent_kind ? `(${creator.agent_kind})` : "",
      creator.session ? `in ${creator.session}` : "",
    ]
      .filter(Boolean)
      .join(" ");
  }

  return creator.pairing ? `a person on ${creator.pairing}` : "a person";
}

export function targetFields(automation: Automation): [string, string][] {
  const target = automation.target;

  if (!target) {
    return automation.run
      ? [["Launch", "The Lua program decides whether and how to start agents."]]
      : [];
  }

  let launch =
    "Uses the existing agent, or starts one with these settings if needed.";

  if (target.new) {
    launch = "Starts a new agent each run.";
  } else if (!target.dir) {
    launch = "Requires an existing agent (no directory set).";
  }

  const fields: [string, string][] = [
    [
      "Target",
      target.new
        ? `New session: ${target.new}`
        : `Session: ${target.session ?? ""}`,
    ],
    ["Agent", target.kind || "Host default"],
    ["Model", target.model || "Default"],
    ["Effort", target.effort || "Default"],
    ["Directory", target.dir ?? ""],
    ["Worktree", target.worktree ?? ""],
    ["Profile", target.profile ?? ""],
    ["Launch", launch],
  ];

  return fields.filter(([, value]) => value !== "");
}

// matches keeps the automations whose address, trigger or deed holds query,
// as the picker's filter does.
export function matches(
  automation: Automation,
  query: string,
  self?: string,
): boolean {
  const lower = query.trim().toLowerCase();

  return (
    !lower ||
    [
      hostName(automation.host, self),
      automation.address,
      trigger(automation),
      does(automation),
    ]
      .join(" ")
      .toLowerCase()
      .includes(lower)
  );
}
