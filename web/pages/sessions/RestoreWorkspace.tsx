import { useState } from "react";
import { ErrorCode, LIFECYCLE_TIMEOUT_MS, LOCAL_HOST, Method, RpcError, restoreReportSchema, type SessionList } from "../../api/contracts.ts";
import { useDaemonStore } from "../../hooks/useDaemon.ts";
import { hostCapabilities } from "../../model/capabilities.ts";
import styles from "./SessionsPage.module.css";

export function RestoreWorkspace({ list }: { list: SessionList }) {
  const store = useDaemonStore();
  const hosts = [LOCAL_HOST, ...list.host_states.map((peer) => peer.name)].filter((name) => hostCapabilities(list, name)?.restore_snapshots !== false);
  const [selected, select] = useState(LOCAL_HOST);
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");
  const host = hosts.includes(selected) ? selected : hosts[0];
  if (!host) {
    return null;
  }

  async function restore() {
    setBusy(true);
    setMessage(`Restoring sessions on ${host}…`);
    try {
      const report = await store.call(Method.restore, { host }, restoreReportSchema, LIFECYCLE_TIMEOUT_MS);
      setMessage([
        `${host}: restored ${report.restored.length}, started ${report.started.length}, skipped ${report.skipped.length} already live.`,
        ...report.fallbacks.map((pane) => `${pane.session}:${pane.window} left as a shell: ${pane.reason}`),
        ...report.failed.map((failure) => `${failure.session}: ${failure.error}`),
        ...report.warnings,
      ].join(" "));
    } catch (error) {
      setMessage(error instanceof RpcError && error.code === ErrorCode.noSnapshot
        ? `${host}: no saved layout is pinned.`
        : `Could not restore ${host}: ${error instanceof Error ? error.message : String(error)}`);
    } finally {
      setBusy(false);
    }
  }

  return (
    <details className={styles.restore}>
      <summary>Restore workspace</summary>
      <label>Host <select value={host} disabled={busy} onChange={(event) => select(event.target.value)}>
        {hosts.map((name) => <option key={name}>{name}</option>)}
      </select></label>
      <button type="button" disabled={busy} onClick={() => void restore()}>Restore missing sessions</button>
      {message ? <p role="status">{message}</p> : null}
    </details>
  );
}
