import { lazy, Suspense, useEffect, useState } from "react";
import { Clock, Effect, Schema } from "effect";
import {
  LOCAL_HOST,
  Method,
  automationRunResultSchema,
  automationRunsSchema,
  type Automation,
  type AutomationRun,
} from "../../../api/contracts.ts";
import { close, href, routeOf } from "../../../app/route.ts";
import { mountEffect, useRunEffect } from "../../../hooks/effectTasks.ts";
import type { CallProblem } from "../../../api/rpc.ts";
import { useDaemon, useDaemonStore } from "../../../hooks/useDaemon.ts";
import {
  creatorText,
  does,
  hostName,
  nextText,
  runSummary,
  sourceLabel,
  stateLabel,
  targetFields,
  trigger,
} from "../automations.ts";
import styles from "./AutomationDetail.module.css";

const DurationChart = lazy(() => import("./DurationChart.tsx"));

type Outcome =
  | { state: "idle" }
  | { state: "busy" }
  | { state: "done"; message: string }
  | { state: "failed"; message: string };

type Runs =
  | { state: "loading" }
  | { state: "ready"; runs: readonly AutomationRun[] }
  | { state: "error"; problem: string };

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
      "Save the definition, then remove and recreate with muxsy automation add or the API.";
  }

  const fields: [string, string][] = [
    ["Source", sourceLabel(automation.source)],
    ["Edit", edit],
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

function useRuns(address: string): Runs {
  const store = useDaemonStore();
  const { automations: changes, connection } = useDaemon();
  const [runs, setRuns] = useState<Runs>({ state: "loading" });
  useEffect(() => {
    if (connection.state !== "live") {
      return;
    }

    return mountEffect(
      store
        .call(
          Method.automationRuns,
          { automation: address },
          automationRunsSchema,
        )
        .pipe(
          Effect.match({
            onSuccess: ({ runs }) => setRuns({ state: "ready", runs }),
            onFailure: ({ message }) =>
              setRuns({ state: "error", problem: message }),
          }),
        ),
    );
  }, [address, store, changes, connection.state]);

  return runs;
}

function RunList({ runs, now }: { runs: Runs; now: number }) {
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

  return (
    <ol className={styles.runs}>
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
            {runSummary(run, now)}
          </p>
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
  const [view, setView] = useState<"definition" | "runs">("definition");
  const [outcome, setOutcome] = useState<Outcome>({ state: "idle" });
  const [confirming, setConfirming] = useState(false);
  const runs = useRuns(automation.address);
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
        </div>
      </header>
      <div className={styles.body}>
        {view === "runs" ? (
          <RunList runs={runs} now={now} />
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
