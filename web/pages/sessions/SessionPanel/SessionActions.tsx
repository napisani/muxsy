import { type ReactNode, useId, useState } from "react";
import { z } from "zod";
import { LIFECYCLE_TIMEOUT_MS, Method, removedSchema, type Session } from "../../../api/contracts.ts";
import { AgentViewSwitch } from "../../../components/AgentPanel/AgentViewSwitch.tsx";
import type { useAgentView } from "../../../components/AgentPanel/useAgentView.ts";
import { Icon } from "../../../components/Icon/Icon.tsx";
import { close } from "../../../app/route.ts";
import { useDaemon, useDaemonStore } from "../../../hooks/useDaemon.ts";
import { displayName, hostOf, qualified } from "../../../model/present.ts";
import { categoriesOf, resolveCategory } from "../sessions.ts";
import styles from "./SessionActions.module.css";

type Outcome = { state: "idle" } | { state: "busy"; what: string } | { state: "done"; message: string } | { state: "failed"; message: string };

type MenuProps = {
  changes?: string;
  view?: ReturnType<typeof useAgentView>;
  marks?: ReactNode;
};

function SessionMenu({ changes, view, marks, onClose, children }: MenuProps & { onClose: () => void; children: ReactNode }) {
  const id = useId();
  return (
    <div className={styles.toolbar}>
      {changes ? <a href={changes}>Changes</a> : null}
      <button type="button" aria-label="Session actions" title="Session actions" popoverTarget={id}>
        <Icon name="sliders" />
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

export function SessionActions({ session, compact }: { session: Session; compact?: MenuProps }) {
  const store = useDaemonStore();
  const { list } = useDaemon();
  const [outcome, setOutcome] = useState<Outcome>({ state: "idle" });
  const [confirming, setConfirming] = useState(false);
  const [menu, setMenu] = useState(false);
  const host = hostOf(session.host);
  const reviewMetadata = list?.capabilities?.review_metadata !== false;
  const name = displayName(session.name);
  const tabs = categoriesOf(list?.categories ?? []);
  const category = resolveCategory(tabs, session.category);
  const busy = outcome.state === "busy";

  async function run(what: string, action: () => Promise<string>) {
    setMenu(false);
    setOutcome({ state: "busy", what });
    try {
      setOutcome({ state: "done", message: await action() });
    } catch (error) {
      setOutcome({ state: "failed", message: `Could not ${what}: ${error instanceof Error ? error.message : String(error)}` });
    }
  }

  const remove = () => run(`remove ${name}`, async () => {
    setConfirming(false);
    const removed = await store.call(Method.remove, { session: { host: session.host, id: session.id }, name: session.name }, removedSchema, LIFECYCLE_TIMEOUT_MS);
    if (removed.failure) {
      throw new Error(removed.failure);
    }
    close("sessions");
    return [`Removed ${name}.`, ...removed.warnings].join(" ");
  });
  const move = (to: string) => run(`move ${name}`, async () => {
    await store.call(Method.set, { session: qualified(host, session.short_id ?? session.id), setting: "category", value: to }, z.unknown());
    return `Moved ${name} to ${to || "the first category"}.`;
  });
  const refresh = () => run(reviewMetadata ? "refresh its project and pull request" : "refresh its project", async () => {
    await store.call(Method.enrich, { host: session.host, short_id: session.short_id ?? "", name: session.name, force: true }, z.unknown());
    return reviewMetadata ? "Refreshed its project and pull request." : "Refreshed its project.";
  });
  const refreshButton = <button type="button" disabled={busy} onClick={() => void refresh()}>{reviewMetadata ? "Refresh project and PR" : "Refresh project"}</button>;
  const removal = confirming
    ? (
      <span className={styles.confirm} role="alertdialog" aria-label={`Remove ${name}?`}>
        Remove {name} and what runs in it?
        <button type="button" className={styles.danger} onClick={() => void remove()}>Remove</button>
        <button type="button" onClick={() => setConfirming(false)}>Keep</button>
      </span>
    )
    : <button type="button" className={styles.remove} disabled={busy} onClick={() => setConfirming(true)}>Remove…</button>;
  const actions = (
    <div className={styles.actions}>
      <div className={styles.row} role="group" aria-label="Session actions">
        {compact ? null : removal}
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
        {compact ? refreshButton : <details className={styles.more} open={menu} onToggle={(event) => setMenu(event.currentTarget.open)}>
          <summary>More</summary>
          <div className={styles.menu}>{refreshButton}</div>
        </details>}
        {compact ? removal : null}
      </div>
      {outcome.state === "idle"
        ? null
        : (
          <p className={outcome.state === "failed" ? styles.problem : styles.note} role="status">
            {outcome.state === "busy" ? `Working to ${outcome.what}…` : outcome.message}
          </p>
        )}
    </div>
  );
  return compact ? <SessionMenu {...compact} onClose={() => setConfirming(false)}>{actions}</SessionMenu> : actions;
}
