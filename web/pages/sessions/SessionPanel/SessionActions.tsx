import { useState } from "react";
import { z } from "zod";
import { ErrorCode, LIFECYCLE_TIMEOUT_MS, LOCAL_HOST, Method, RpcError, removedSchema, restoreReportSchema, type Session } from "../../../api/contracts.ts";
import { close } from "../../../app/route.ts";
import { useDaemon, useDaemonStore } from "../../../hooks/useDaemon.ts";
import { hostCapabilities } from "../../../model/capabilities.ts";
import { displayName, hostOf, qualified } from "../../../model/present.ts";
import { categoriesOf, resolveCategory } from "../sessions.ts";
import styles from "./SessionActions.module.css";

type Outcome = { state: "idle" } | { state: "busy"; what: string } | { state: "done"; message: string } | { state: "failed"; message: string };

// restoreSummary says in a line what a restore did, as the picker does.
function restoreSummary(report: z.output<typeof restoreReportSchema>): string {
  const parts = [
    report.restored.length > 0 ? `restored ${report.restored.length}` : "",
    report.started.length > 0 ? `started ${report.started.length}` : "",
    report.skipped.length > 0 ? `skipped ${report.skipped.length} already live` : "",
    report.failed.length > 0 ? `${report.failed.length} failed` : "",
  ].filter(Boolean);
  return parts.length > 0 ? `Restore: ${parts.join(", ")}.` : "Nothing needed restoring.";
}

// SessionActions are what the picker does to a session: remove it, move it to
// a category, refresh its project and pull request, and restore its host's
// sessions after the multiplexer restarted.
export function SessionActions({ session }: { session: Session }) {
  const store = useDaemonStore();
  const { list } = useDaemon();
  const [outcome, setOutcome] = useState<Outcome>({ state: "idle" });
  const [confirming, setConfirming] = useState(false);
  const [menu, setMenu] = useState(false);
  const host = hostOf(session.host);
  const canRestore = hostCapabilities(list, host)?.restore_snapshots !== false;
  const reviewMetadata = list?.capabilities?.review_metadata !== false;
  const hosts = host === LOCAL_HOST ? "this host's" : `${host}'s`;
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
  const restore = () => run(`restore ${hosts} sessions`, async () => {
    try {
      return restoreSummary(await store.call(Method.restore, { host: session.host }, restoreReportSchema, LIFECYCLE_TIMEOUT_MS));
    } catch (error) {
      if (error instanceof RpcError && error.code === ErrorCode.noSnapshot) {
        return "Nothing to restore: no saved layout is pinned.";
      }
      throw error;
    }
  });

  return (
    <div className={styles.actions}>
      <div className={styles.row} role="group" aria-label="Session actions">
        {confirming
          ? (
            <span className={styles.confirm} role="alertdialog" aria-label={`Remove ${name}?`}>
              Remove {name} and what runs in it?
              <button type="button" className={styles.danger} onClick={() => void remove()}>Remove</button>
              <button type="button" onClick={() => setConfirming(false)}>Keep</button>
            </span>
          )
          : <button type="button" disabled={busy} onClick={() => setConfirming(true)}>Remove…</button>}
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
        <details className={styles.more} open={menu} onToggle={(event) => setMenu(event.currentTarget.open)}>
          <summary>More</summary>
          <div className={styles.menu}>
            <button type="button" disabled={busy} onClick={() => void refresh()}>{reviewMetadata ? "Refresh project and PR" : "Refresh project"}</button>
            {canRestore ? <button type="button" disabled={busy} onClick={() => void restore()}>Restore {hosts} sessions</button> : null}
          </div>
        </details>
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
}
