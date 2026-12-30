import { Effect } from "effect";
import { use, useState } from "react";
import { PluginReports } from "../../extensions/loader.ts";
import {
  ErrorCode,
  LIFECYCLE_TIMEOUT_MS,
  LOCAL_HOST,
  Method,
  RpcError,
  restoreReportSchema,
  type SessionList,
} from "../../api/contracts.ts";
import { inNativeApp, tellNativeApp } from "../../app/native.ts";
import { HostField } from "../../components/Form/HostField.tsx";
import { useRunEffect } from "../../hooks/effectTasks.ts";
import { useDaemon, useDaemonStore } from "../../hooks/useDaemon.ts";
import { hostCapabilities, hostOffline } from "../../model/capabilities.ts";
import { PluginSettings } from "./PluginSettings.tsx";
import styles from "./SettingsPage.module.css";

export function SettingsPage() {
  const { list, self } = useDaemon();
  const plugins = use(PluginReports);

  return (
    <div className={styles.page}>
      <h1>Settings</h1>
      {inNativeApp() ? (
        <section className={styles.restore} aria-labelledby="home-heading">
          <h2 id="home-heading">Host</h2>
          <p>
            This app opens {self ?? "one host"}, which shows the hosts it can
            reach. If one is missing, open that host itself.
          </p>
          <div className={styles.controls}>
            <button
              type="button"
              onClick={() => tellNativeApp({ type: "home" })}
            >
              Switch host
            </button>
          </div>
        </section>
      ) : null}
      {plugins.length ? (
        <section className={styles.restore} aria-label="Web plugins">
          <h2>Web plugins</h2>
          {plugins.map((plugin) => (
            <div key={plugin.id}>
              <p>
                <strong>{plugin.id}</strong> ·{" "}
                {plugin.disabled
                  ? "Disabled"
                  : "Selected " + plugin.active.slice(0, 10)}
                {" · Loaded " + (plugin.loaded?.slice(0, 10) ?? "none")}{" "}
                {plugin.problem}
                {plugin.loaded ? (
                  <a
                    href={
                      "/?preview=" + encodeURIComponent(plugin.id) + "#/home"
                    }
                    target="_blank"
                    rel="noopener noreferrer"
                  >
                    Preview with sample data
                  </a>
                ) : null}
              </p>
              <PluginSettings plugin={plugin} />
            </div>
          ))}
          <a href="/?safe=1#/settings">Restart without user plugins</a>
        </section>
      ) : null}
      <section className={styles.restore} aria-labelledby="restore-heading">
        <h2 id="restore-heading">Restore workspace</h2>
        {list ? (
          <RestoreWorkspace list={list} />
        ) : (
          <p role="status">Reading hosts…</p>
        )}
      </section>
    </div>
  );
}

function RestoreWorkspace({ list }: { list: SessionList }) {
  const store = useDaemonStore();

  const hosts = [
    LOCAL_HOST,
    ...list.host_states.map((peer) => peer.name),
  ].filter((name) => hostCapabilities(list, name)?.restore_snapshots !== false);

  const [host, select] = useState(hosts[0]);
  const [busy, setBusy] = useState(false);
  const [message, setMessage] = useState("");
  const run = useRunEffect();
  const unavailable = !host || !hosts.includes(host) || hostOffline(list, host);

  if (!host) {
    return <p>No host supports restoring sessions.</p>;
  }

  function restore() {
    if (unavailable) {
      return;
    }

    setBusy(true);
    setMessage(`Restoring sessions on ${host}…`);
    run(
      store
        .call(
          Method.restore,
          { host },
          restoreReportSchema,
          LIFECYCLE_TIMEOUT_MS,
        )
        .pipe(
          Effect.match({
            onSuccess: (report) =>
              setMessage(
                [
                  `${host}: restored ${report.restored.length}, started ${report.started.length}, skipped ${report.skipped.length} already live.`,
                  ...report.fallbacks.map(
                    (pane) =>
                      `${pane.session}:${pane.window} left as a shell: ${pane.reason}`,
                  ),
                  ...report.failed.map(
                    (failure) => `${failure.session}: ${failure.error}`,
                  ),
                  ...report.warnings,
                ].join(" "),
              ),
            onFailure: (error) =>
              setMessage(
                error instanceof RpcError && error.code === ErrorCode.noSnapshot
                  ? `${host}: no saved layout is pinned. Muxsy keeps the previous layout when tmux restarts. Check that you selected the host where tmux restarted.`
                  : `Could not restore ${host}: ${error.message}`,
              ),
          }),
          Effect.ensuring(Effect.sync(() => setBusy(false))),
        ),
    );
  }

  return (
    <>
      <p>
        Restore missing sessions from the host’s saved layout. Sessions already
        running are left alone.
      </p>
      <div className={styles.controls}>
        <HostField
          list={list}
          hosts={hosts}
          host={host}
          select={(name) => {
            select(name);
            setMessage("");
          }}
          busy={busy}
        />
        <button
          type="button"
          disabled={busy || unavailable}
          onClick={() => void restore()}
        >
          Restore missing sessions
        </button>
      </div>
      {message ? <p role="status">{message}</p> : null}
    </>
  );
}
