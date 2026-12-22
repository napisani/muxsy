import { SourceLinks } from "../../../components/SourceLinks.tsx";
import { type ReactNode, useId, useState } from "react";
import { Effect, Schema } from "effect";
import { LIFECYCLE_TIMEOUT_MS, Method, removedSchema, type Session } from "../../../api/contracts.ts";
import { AgentViewSwitch } from "../../../components/AgentPanel/AgentViewSwitch.tsx";
import type { useAgentView } from "../../../components/AgentPanel/useAgentView.ts";
import { Icon } from "../../../components/Icon/Icon.tsx";
import { close } from "../../../app/route.ts";
import { useRunEffect } from "../../../hooks/effectTasks.ts";
import type { CallProblem } from "../../../api/rpc.ts";
import { useDaemon, useDaemonStore } from "../../../hooks/useDaemon.ts";
import { displayName, hostOf, qualified } from "../../../model/present.ts";
import { categoriesOf, resolveCategory } from "../sessions.ts";
import styles from "./SessionActions.module.css";

type Outcome = { state: "idle" } | { state: "busy"; what: string } | { state: "done"; message: string } | { state: "failed"; message: string };

class RemovalProblem extends Schema.TaggedError<RemovalProblem>()("RemovalProblem", { message: Schema.String }) {}

type MenuProps = {
  changes?: string;
  view?: ReturnType<typeof useAgentView>;
  marks?: ReactNode;
};

function SessionMenu({ changes, view, marks, onClose, children, compact }: MenuProps & { compact: boolean; onClose: () => void; children: ReactNode }) {
  const id = useId();

  return (
    <div className={compact ? styles.toolbar : styles.manage}>
      <SourceLinks changes={changes} />
      <button type="button" aria-label="Session actions" title="Session actions" popoverTarget={id}>
        <Icon name="sliders" />{compact ? null : "Session"}
      </button>
      <div className={styles.popover} id={id} popover="auto" onToggle={(event) => {
        if (event.newState === "closed") {
          onClose();
        }
      }}>
        {view ? <AgentViewSwitch {...view} popoverTarget={id} /> : null}
        <div className={styles.agent}><h3>Agent</h3>{marks}</div>
        <h3>Session</h3>
        {children}
      </div>
    </div>
  );
}

export function SessionActions({ session, compact, onRemoved = () => close("sessions") }: { session: Session; compact?: MenuProps; onRemoved?: () => void }) {
  const store = useDaemonStore();
  const { list } = useDaemon();
  const [outcome, setOutcome] = useState<Outcome>({ state: "idle" });
  const [confirming, setConfirming] = useState(false);
  const host = hostOf(session.host);
  const name = displayName(session.name);
  const tabs = categoriesOf(list?.categories ?? []);
  const category = resolveCategory(tabs, session.category);
  const busy = outcome.state === "busy";

  const run = useRunEffect();

  function act(what: string, action: Effect.Effect<string, CallProblem | RemovalProblem>) {
    setOutcome({ state: "busy", what });
    run(action.pipe(Effect.match({
      onSuccess: (message) => setOutcome({ state: "done", message }),
      onFailure: ({ message }) => setOutcome({ state: "failed", message: `Could not ${what}: ${message}` }),
    })));
  }

  const remove = () => {
    setConfirming(false);
    act(`remove ${name}`, Effect.gen(function*() {
      const removed = yield* store.call(Method.remove, { session: { host: session.host, id: session.id }, name: session.name }, removedSchema, LIFECYCLE_TIMEOUT_MS);

      if (removed.failure) {
        return yield* new RemovalProblem({ message: removed.failure });
      }

      onRemoved();

      return [`Removed ${name}.`, ...removed.warnings].join(" ");
    }));
  };

  const move = (to: string) => act(`move ${name}`, store.call(Method.set, { session: qualified(host, session.short_id ?? session.id), setting: "category", value: to }, Schema.Unknown).pipe(
    Effect.as(`Moved ${name} to ${to || "the first category"}.`),
  ));

  const refresh = () => act("refresh session metadata", store.call(
    Method.refreshMetadata, {}, Schema.Struct({ failed: Schema.Number, already_running: Schema.Boolean }), LIFECYCLE_TIMEOUT_MS,
  ).pipe(Effect.map((result) => {
    if (result.already_running) {
      return "A metadata refresh is already running.";
    }

    return result.failed ? `Metadata refresh failed for ${result.failed} session${result.failed === 1 ? "" : "s"}.` : "Refreshed metadata for all sessions.";
  })));

  const refreshButton = <button type="button" disabled={busy} onClick={() => void refresh()}>Refresh all session metadata</button>;

  const removal = confirming
    ? (
      <span className={styles.confirm} role="alertdialog" aria-label={`Remove ${name}?`}>
        Remove {name} and what runs in it?
        <button type="button" className={styles.danger} onClick={() => void remove()}>Remove</button>
        <button type="button" onClick={() => setConfirming(false)}>Keep</button>
      </span>
    )
    : <button type="button" className={styles.remove} disabled={busy} onClick={() => setConfirming(true)}>Remove…</button>;

  return <>
    <SessionMenu {...compact} compact={Boolean(compact)} onClose={() => setConfirming(false)}>
      <div className={styles.row} role="group" aria-label="Session actions">
        {tabs.length > 1
          ? (
            <label className={styles.category}>
              <span>Category</span>
              <select value={category} disabled={busy} onChange={(event) => void move(event.target.value)}>
                {tabs.map((tab) => <option key={tab} value={tab}>{tab}</option>)}
              </select>
            </label>
          )
          : null}
        {refreshButton}
        {removal}
      </div>
    </SessionMenu>
    {outcome.state === "idle"
      ? null
      : (
        <p className={outcome.state === "failed" ? styles.problem : styles.note} role="status">
          {outcome.state === "busy" ? `Working to ${outcome.what}…` : outcome.message}
        </p>
      )}
  </>;
}
