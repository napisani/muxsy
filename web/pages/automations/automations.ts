// An automation in words, as the picker's automations screen says it
// (present.Trigger, present.Does, and the screen's state, next and last
// columns).
import type { Automation, AutomationRun } from "../../api/contracts.ts";
import { ago } from "../../model/present.ts";

const DAY_MS = 24 * 60 * 60 * 1000;

// trigger is when an automation runs.
export function trigger(automation: Automation): string {
  const event = automation.event;
  if (event) {
    return ["on", event.on, event.session, event.kind, event.outcome].filter(Boolean).join(" ");
  }
  const schedule = automation.schedule;
  if (!schedule) {
    return "";
  }
  if (schedule.every) {
    return `every ${schedule.every}`;
  }
  if (schedule.daily) {
    return schedule.weekdays.length > 0 ? `daily ${schedule.daily} ${schedule.weekdays.join(",")}` : `daily ${schedule.daily}`;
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
  const due = automation.next_due ? Date.parse(automation.next_due) : Number.NaN;
  if (automation.pause || Number.isNaN(due) || due <= 0) {
    return "—";
  }
  if (due <= now) {
    return "due";
  }
  if (due - now < DAY_MS) {
    return `in ${ago(new Date(now).toISOString(), due)}`;
  }
  return new Date(due).toLocaleString([], { weekday: "short", hour: "2-digit", minute: "2-digit" });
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

// lastText is how a run came out, and how long ago it started.
export function lastText(run: AutomationRun | undefined, now: number): string {
  if (!run) {
    return "never";
  }
  if (!run.ended) {
    return "running";
  }
  const age = ago(run.started, now);
  return `${outcomeMark(run.outcome)} ${run.outcome ?? ""} ${age === "now" ? "just now" : `${age} ago`}`;
}

// runSummary is one run in a line: how it came out, when and why.
export function runSummary(run: AutomationRun, now: number): string {
  return [lastText(run, now), run.trigger, run.reason].filter(Boolean).join(" · ");
}

// creatorText is where an automation came from.
export function creatorText(automation: Automation): string {
  const creator = automation.creator;
  if (automation.source === "config") {
    return `init.lua on ${automation.host}`;
  }
  if (creator.kind === "agent") {
    return [`agent ${creator.agent ?? ""}`, creator.agent_kind ? `(${creator.agent_kind})` : "", creator.session ? `in ${creator.session}` : ""].filter(Boolean).join(" ");
  }
  return creator.pairing ? `a person on ${creator.pairing}` : "a person";
}

// targetText is the session a prompt goes to and how its agent starts.
export function targetText(automation: Automation): string {
  const target = automation.target;
  if (!target) {
    return "";
  }
  const parts: [string, string | undefined][] = [
    ["session", target.session], ["new", target.new], ["dir", target.dir], ["agent", target.kind],
    ["model", target.model], ["effort", target.effort], ["worktree", target.worktree], ["profile", target.profile],
  ];
  return parts.filter(([, value]) => value).map(([name, value]) => `${name} ${value ?? ""}`).join(" · ");
}

// matches keeps the automations whose address, trigger or deed holds query,
// as the picker's filter does.
export function matches(automation: Automation, query: string): boolean {
  const lower = query.trim().toLowerCase();
  return !lower || [automation.address, trigger(automation), does(automation)].join(" ").toLowerCase().includes(lower);
}
