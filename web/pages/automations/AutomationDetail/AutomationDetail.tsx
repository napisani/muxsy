import { lazy, Suspense, useEffect, useState } from "react";
import { Clock, Effect, Schema } from "effect";
import {
  LOCAL_HOST,
  Method,
  automationRunResultSchema,
  automationRunsSchema,
  type Automation,
  type AutomationRun,
  type Session,
} from "../../../api/contracts.ts";
import { close, href, routeOf } from "../../../app/route.ts";
import { mountEffect, useRunEffect } from "../../../hooks/effectTasks.ts";
import type { CallProblem } from "../../../api/rpc.ts";
import { useDaemon, useDaemonStore } from "../../../hooks/useDaemon.ts";
import {
  creatorText,
  does,
  durationLabel,
  hostName,
  nextText,
  runSummary,
  sourceLabel,
  stateLabel,
  targetFields,
  trigger,
} from "../automations.ts";
import { hostOf, place, sessionKey } from "../../../model/present.ts";
import styles from "./AutomationDetail.module.css";

const DurationChart = lazy(() => import("./DurationChart.tsx"));

type Outcome =
  | { state: "idle" }
  | { state: "busy" }
  | { state: "done"; message: string }
  | { state: "failed"; message: string };

type Runs =
  | { state: "loading" }
  | { state: "ready"; runs: readonly AutomationRun[]; overflow: boolean }
  | { state: "error"; problem: string };

function setupFields(job: Automation): [string, string][] {
  return [
    ["Revision", job.revision ?? ""],
    ["Editor", job.editor?.agent ?? job.editor?.kind ?? ""],
    ["Time zone", job.time_zone ?? ""],
    ["Expected", job.expect ?? ""],
    ["Setup", job.setup_notes?.join(" ") ?? ""],
  ];
}

// definitionOf says what an automation is, a field to a line, as the
// picker's definition view does.
function definitionOf(automation: Automation, now: number): [string, string][] {
  const next = nextText(automation, now);

  let state = automation.pause
    ? `paused (${automation.pause})`
    : "running on its trigger";

  if (automation.failures) {
    state += ` · ${automation.failures} ${automation.failures === 1 ? "failure" : "failures"} in a row`;
  }

  let edit = "";

  if (automation.source === "config") {
    edit = `Edit init.lua on ${automation.host === LOCAL_HOST ? "this host" : automation.host}.`;
  } else if (automation.source === "plugin") {
    edit = "Edit the schedule in the plugin’s backend.lua.";
  } else if (automation.source === "runtime") {
    edit =
      "Use muxsy automation update with the current revision. Existing runs keep their instructions.";
  }

  const fields: [string, string][] = [
    ["Source", sourceLabel(automation.source)],
    ["Edit", edit],
    ...setupFields(automation),
    [
      "When",
      next === "—"
        ? trigger(automation)
        : `${trigger(automation)} (next ${next})`,
    ],
    ["Does", does(automation)],
    ...targetFields(automation),
    [
      "Closes",
      automation.close_after
        ? `${automation.close_after} after its agent finishes`
        : "",
    ],
    ["Prompt", automation.prompt ?? ""],
    [
      "Policy",
      `cap ${automation.cap} an hour · timeout ${automation.timeout} · missed runs: ${automation.missed}`,
    ],
    ["From", creatorText(automation)],
    ["State", state],
    [
      "Last run",
      automation.last_run ? runSummary(automation.last_run, now) : "",
    ],
  ];

  return fields.filter(([, value]) => value !== "");
}

function useRuns(address: string, work: boolean): Runs {
  const store = useDaemonStore();
  const { automations: changes, connection } = useDaemon();

  const [result, setResult] = useState<{
    address: string;
    work: boolean;
    runs: Runs;
  }>();

  useEffect(() => {
    if (connection.state !== "live") {
      return;
    }

    const setRuns = (runs: Runs) => setResult({ address, work, runs });

    return mountEffect(
      store
        .call(
          Method.automationRuns,
          work
            ? { automation: address, view: "work" }
            : { automation: address },
          automationRunsSchema,
        )
        .pipe(
          Effect.match({
            onSuccess: ({ runs, work_overflow }) =>
              setRuns({
                state: "ready",
                runs,
                overflow: Boolean(work_overflow),
              }),
            onFailure: ({ message }) =>
              setRuns({ state: "error", problem: message }),
          }),
        ),
    );
  }, [address, work, store, changes, connection.state]);

  if (result?.address !== address || result.work !== work) {
    return { state: "loading" };
  }

  return result.runs;
}

const phases = new Map([
  ["waiting_input", "Needs you · Waiting for input"],
  ["waiting_approval", "Needs you · Waiting for approval"],
  ["blocked", "Agent blocked"],
  ["working", "Agent working"],
  ["queued", "Queued"],
  ["delivery_failed", "Delivery failed"],
  ["remote", "Remote handoff · Status unavailable here"],
  ["ended", "Agent finished"],
]);

function turnTime(started?: string, ended?: string) {
  if (!started) {
    return "";
  }

  if (ended) {
    return " · " + durationLabel(Date.parse(ended) - Date.parse(started));
  }

  return " · Started " + new Date(started).toLocaleString();
}

function WorkStatus({
  call,
  session,
}: {
  call: AutomationRun["calls"][number];
  session: Session | undefined;
}) {
  const { work, report } = call;

  if (!work) {
    return null;
  }

  const phase = phases.get(work.phase) ?? "Status unknown";

  return (
    <>
      {" · "}
      {phase}
      {work.agent ? " · " + work.agent : ""}
      {turnTime(work.started, work.ended)}
      {work.observed_wait && !work.phase.startsWith("waiting_")
        ? " · Wait observed"
        : ""}
      {report ? (
        <>
          <br />
          Agent reports {report.state}: {report.summary}
          {report.ref ? " · " + report.ref : ""} · Not independently checked
        </>
      ) : null}
      {!report && work.phase === "ended" ? " · Result not reported" : ""}
      {session ? (
        <>
          {" "}
          · <a href={href("sessions", sessionKey(session))}>Open session</a>
        </>
      ) : null}
    </>
  );
}

function RunList({
  runs,
  now,
  host,
}: {
  runs: Runs;
  now: number;
  host: string;
}) {
  const { list, self } = useDaemon();

  if (runs.state !== "ready") {
    return (
      <p className={styles.note}>
        {runs.state === "error"
          ? `Could not read the runs: ${runs.problem}`
          : "Loading…"}
      </p>
    );
  }

  if (runs.runs.length === 0) {
    return <p className={styles.note}>No runs yet.</p>;
  }

  const owner = host === self ? LOCAL_HOST : host;
  const locate = place(list?.all.filter((s) => !s.hidden) ?? []);
  const sessions = new Map<string, Session>();

  for (const agent of list?.agents ?? []) {
    if (hostOf(agent.host) === owner && agent.state !== "exited") {
      const session = locate(agent);

      if (session) {
        sessions.set(agent.id, session);
      }
    }
  }

  return (
    <ol className={styles.runs}>
      {runs.overflow ? (
        <li>Some unresolved work exceeded the retention limit.</li>
      ) : null}
      {runs.runs.toReversed().map((run) => (
        <li key={run.id}>
          <p>
            <time dateTime={run.started}>
              {new Date(run.started).toLocaleString([], {
                weekday: "short",
                hour: "2-digit",
                minute: "2-digit",
              })}
            </time>{" "}
            {run.id} · {runSummary(run, now)}
            {run.revision ? " · " + run.revision : ""}
          </p>
          {run.expect ? <p>Expected: {run.expect}</p> : null}
          {run.calls.map((call, index) => (
            <p key={`${run.id}-${index}`} className={styles.call}>
              {[
                call.fn,
                call.target,
                call.send,
                call.error,
                call.exit === undefined ? "" : `exit ${call.exit}`,
              ]
                .filter(Boolean)
                .join(" ")}
              <WorkStatus
                call={call}
                session={sessions.get(call.work?.agent ?? "")}
              />
            </p>
          ))}
        </li>
      ))}
    </ol>
  );
}

function LastFailure({ automation }: { automation: Automation }) {
  const run = automation.last_run;

  if (run?.outcome !== "failed") {
    return null;
  }

  const session = automation.target?.session;
  const reason = run.reason || run.calls.find((call) => call.error)?.error;

  return (
    <div className={styles.failure} role="status">
      <p className={styles.problem}>
        Last run failed{reason ? `: ${reason}` : "."}
      </p>
      {session &&
      !automation.target?.dir &&
      /session|agent/i.test(reason ?? "") ? (
        <p>
          Open <a href={href("sessions")}>Sessions</a>. If “{session}” has no
          agent on{" "}
          {automation.host === LOCAL_HOST ? "this host" : automation.host},
          start one there before retrying.
        </p>
      ) : (
        <p>Check Runs for the failed step before retrying.</p>
      )}
    </div>
  );
}

// AutomationDetail is one automation: pause or resume it, run it now or
// remove it, and read its definition or its latest runs.
export function AutomationDetail({
  automation,
  now,
  onChanged,
}: {
  automation: Automation;
  now: number;
  onChanged: () => void;
}) {
  const store = useDaemonStore();
  const { self } = useDaemon();

  const [view, setView] = useState<"definition" | "runs" | "work">(
    "definition",
  );

  const [outcome, setOutcome] = useState<Outcome>({ state: "idle" });
  const [confirming, setConfirming] = useState(false);
  const runs = useRuns(automation.address, view === "work");
  const paused = automation.pause !== undefined && automation.pause !== "";

  const removalHint =
    automation.source === "plugin"
      ? "Remove this schedule in backend.lua"
      : "init.lua defines it; remove it there";

  const fromConfig = automation.source !== "runtime";

  const run = useRunEffect();

  function act(what: string, action: Effect.Effect<string, CallProblem>) {
    setConfirming(false);
    setOutcome({ state: "busy" });
    run(
      action.pipe(
        Effect.match({
          onSuccess: (message) => {
            setOutcome({ state: "done", message });
            onChanged();
          },
          onFailure: ({ message }) =>
            setOutcome({
              state: "failed",
              message: `Could not ${what}: ${message}`,
            }),
        }),
      ),
    );
  }

  const target = { automation: automation.address };

  const toggle = () =>
    act(
      paused ? "resume it" : "pause it",
      store
        .call(
          Method.automationSet,
          { ...target, paused: !paused },
          Schema.Unknown,
        )
        .pipe(Effect.as(paused ? "Resumed." : "Paused.")),
    );

  const runNow = () =>
    act(
      "run it",
      Effect.gen(function* () {
        const result = yield* store.call(
          Method.automationRun,
          target,
          automationRunResultSchema,
        );

        const now = yield* Clock.currentTimeMillis;

        return result.ended
          ? `Ran: ${runSummary(result, now)}`
          : "Started a run; Runs shows how it comes out.";
      }),
    );

  const remove = () =>
    act(
      "remove it",
      store.call(Method.automationRemove, target, Schema.Unknown).pipe(
        Effect.map(() => {
          const current = routeOf(location.hash);

          if (
            current.view === "automations" &&
            current.selected === automation.address
          ) {
            close("automations");
          }

          return "Removed.";
        }),
      ),
    );

  return (
    <div className={styles.panel}>
      <header className={styles.head}>
        <h2>{automation.name}</h2>
        <p className={styles.owner}>{hostName(automation.host, self)}</p>
        <p>
          {stateLabel(automation)} · {trigger(automation)}
        </p>
        <LastFailure automation={automation} />
        <div
          className={styles.actions}
          role="group"
          aria-label="Automation actions"
        >
          <button
            type="button"
            disabled={outcome.state === "busy"}
            onClick={() => void toggle()}
          >
            {paused ? "Resume" : "Pause"}
          </button>
          <button
            type="button"
            disabled={outcome.state === "busy"}
            onClick={() => void runNow()}
          >
            Run now
          </button>
          {confirming ? (
            <span
              className={styles.confirm}
              role="alertdialog"
              aria-label={`Remove ${automation.address}?`}
            >
              Remove {automation.address}?
              <button
                type="button"
                className={styles.danger}
                onClick={() => void remove()}
              >
                Remove
              </button>
              <button type="button" onClick={() => setConfirming(false)}>
                Keep
              </button>
            </span>
          ) : (
            <button
              type="button"
              disabled={outcome.state === "busy" || fromConfig}
              title={fromConfig ? removalHint : undefined}
              onClick={() => setConfirming(true)}
            >
              Remove…
            </button>
          )}
        </div>
        {outcome.state === "idle" ? null : (
          <p
            className={
              outcome.state === "failed" ? styles.problem : styles.note
            }
            role="status"
          >
            {outcome.state === "busy" ? "Working…" : outcome.message}
          </p>
        )}
        {runs.state === "ready" && runs.runs.length > 0 ? (
          <Suspense fallback={<p className={styles.note}>Loading chart…</p>}>
            <DurationChart runs={runs.runs} now={now} />
          </Suspense>
        ) : null}
        <div className={styles.views} role="group" aria-label="View">
          <button
            type="button"
            aria-pressed={view === "definition"}
            onClick={() => setView("definition")}
          >
            Definition
          </button>
          <button
            type="button"
            aria-pressed={view === "runs"}
            onClick={() => setView("runs")}
          >
            Runs
          </button>
          <button
            type="button"
            aria-pressed={view === "work"}
            onClick={() => setView("work")}
          >
            Work
          </button>
        </div>
      </header>
      <div className={styles.body}>
        {view !== "definition" ? (
          <RunList runs={runs} now={now} host={automation.host} />
        ) : (
          <>
            <dl className={styles.definition}>
              {definitionOf(automation, now).map(([name, value]) => (
                <div key={name}>
                  <dt>{name}</dt>
                  <dd>{value}</dd>
                </div>
              ))}
            </dl>
            {automation.run && automation.run !== "function" ? (
              <section aria-label="Program">
                <h3 className={styles.heading}>Program</h3>
                <pre className={styles.program}>{automation.run}</pre>
              </section>
            ) : null}
          </>
        )}
      </div>
    </div>
  );
}
