import { Effect, Schema } from "effect";
import { useDeferredValue, useState } from "react";
import { LIFECYCLE_TIMEOUT_MS, Method, type Session } from "../../api/contracts.ts";
import { close, href } from "../../app/route.ts";
import { Icon } from "../../components/Icon/Icon.tsx";
import { ListFilter } from "../../components/ListFilter/ListFilter.tsx";
import { Split } from "../../components/Split/Split.tsx";
import { useRunEffect } from "../../hooks/effectTasks.ts";
import { useDaemon, useDaemonStore } from "../../hooks/useDaemon.ts";
import { FeedbackDetails } from "../../app/Feedback/Feedback.tsx";
import { useWide } from "../../hooks/useWide.ts";
import { displayName, sessionKey } from "../../model/present.ts";
import { SessionPanel } from "./SessionPanel/SessionPanel.tsx";
import { SessionRow } from "./SessionRow/SessionRow.tsx";
import { categoriesOf, nextSort, parseSort, resolveCategory, sortLabel, visibleRows } from "./sessions.ts";
import styles from "./SessionsPage.module.css";

// countByTab is how many visible sessions each category tab holds.
function countByTab(sessions: readonly Session[], tabs: readonly string[]): Map<string, number> {
  const counts = new Map<string, number>();

  for (const session of sessions) {
    if (!session.hidden) {
      const resolved = resolveCategory(tabs, session.category);
      counts.set(resolved, (counts.get(resolved) ?? 0) + 1);
    }
  }

  return counts;
}

const SETTING_SORT = "sort";
const SETTING_CATEGORY = "category";

function MetadataRefresh() {
  const store = useDaemonStore();
  const run = useRunEffect();
  const [busy, setBusy] = useState(false);
  const [message, report] = useState("");

  function refresh() {
    setBusy(true);
    report("Refreshing metadata for all sessions…");
    run(store.call(Method.refreshMetadata, {}, Schema.Struct({
      failed: Schema.Number, already_running: Schema.Boolean,
    }), LIFECYCLE_TIMEOUT_MS).pipe(Effect.match({
      onSuccess: ({ already_running, failed }) => {
        setBusy(false);

        if (already_running) {
          report("A metadata refresh is already running.");
        } else {
          report(failed ? `Metadata refresh failed for ${failed} session${failed === 1 ? "" : "s"}.` : "Refreshed metadata for all sessions.");
        }
      },
      onFailure: ({ message }) => { setBusy(false); report(`Could not refresh session metadata: ${message}`); },
    })));
  }

  return <>
    <button type="button" className={styles.refresh} title="Refresh all session metadata" aria-label="Refresh all session metadata" disabled={busy} onClick={refresh}>
      <Icon name="refresh" />
    </button>
    {message ? <p className={styles.notice} role="status">{message}</p> : null}
  </>;
}

function ListBar({ count, foldable, allUnfolded, onFoldAll, sort, onSort }: {
  count: number;
  foldable: boolean;
  allUnfolded: boolean;
  onFoldAll: () => void;
  sort: string;
  onSort: () => void;
}) {
  return (
    <div className={styles.bar}>
      <span role="status">{count} {count === 1 ? "session" : "sessions"}</span>
      <span className={styles.barActions}>
        <a className={styles.sort} href={href("new")}>+ New</a>
        {foldable
          ? <button type="button" className={styles.sort} aria-pressed={allUnfolded} onClick={onFoldAll}>{allUnfolded ? "Fold all" : "Unfold all"}</button>
          : null}
        <button type="button" className={styles.sort} aria-label={`${sort}: change the sort order`} onClick={onSort}>
          <Icon name="sort" size="sm" />
          {sort}
        </button>
      </span>
    </div>
  );
}

export function SessionsPage({ selected, window, pane, checkoutNotices }: { selected?: string; window?: string; pane?: string; checkoutNotices?: readonly string[] }) {
  const store = useDaemonStore();
  const run = useRunEffect();
  const { list, settings } = useDaemon();
  const wide = useWide();
  const [query, setQuery] = useState("");
  const deferredQuery = useDeferredValue(query);
  const [unfolded, setUnfolded] = useState<ReadonlySet<string>>(new Set());

  if (!list) {
    return <p className={styles.empty} role="status">Connecting to the daemon…</p>;
  }

  const tabs = categoriesOf(list.categories);
  const tab = resolveCategory(tabs, settings[SETTING_CATEGORY]);
  const order = parseSort(settings[SETTING_SORT]);
  const rows = visibleRows(list.all, tabs, tab, deferredQuery, order);
  const counts = countByTab(list.all, tabs);

  const toggle = (key: string) =>
    setUnfolded((current) => {
      const next = new Set(current);

      if (!next.delete(key)) {
        next.add(key);
      }

      return next;
    });

  // A wide screen always shows a session: the one asked for, else the first.
  const asked = selected ? list.all.find((session) => sessionKey(session) === selected) : undefined;
  const current = asked ?? (wide && !selected ? rows[0] : undefined);
  let detail = null;

  if (current) {
    detail = <SessionPanel key={[sessionKey(current), window, pane].join(" ")} session={current} opened={Boolean(asked)}
      {...(asked ? { window, pane } : {})} agents={list.agents} checkoutNotices={checkoutNotices} />;
  } else if (selected || wide) {
    detail = <p className={styles.empty}>{selected ? "That session is gone." : "No sessions here."}</p>;
  }

  // foldable are the shown sessions whose windows the row folds, as the
  // picker's every-session's-windows key unfolds them all.
  const foldable = rows.filter((session) => session.windows.length > 1).map((session) => sessionKey(session));
  const allUnfolded = foldable.length > 0 && foldable.every((key) => unfolded.has(key));

  const listing = (
    <>
      <FeedbackDetails filtering={Boolean(deferredQuery)} rows={rows.length} unfolded={unfolded.size} />
      <h1 className="visually-hidden">Sessions</h1>
      <div className={styles.toolbar}>
      {tabs.length > 1
        ? (
          <nav className={styles.tabs} aria-label="Categories">
            {tabs.map((name) => (
              <button
                key={name}
                type="button"
                className={styles.tab}
                aria-pressed={name === tab}
                onClick={() => run(store.setSetting(SETTING_CATEGORY, name).pipe(Effect.ignore))}
              >
                {name}
                <span className={styles.count}>{counts.get(name) ?? 0}</span>
              </button>
            ))}
          </nav>
        )
        : null}
      <div className={styles.tools}>
        <div className={styles.filter}>
          <ListFilter label="Filter sessions" placeholder="Name, PR or host" query={query} onChange={setQuery} />
          <MetadataRefresh />
        </div>
        <ListBar
          count={rows.length}
          foldable={foldable.length > 0}
          allUnfolded={allUnfolded}
          onFoldAll={() => setUnfolded(allUnfolded ? new Set() : new Set(foldable))}
          sort={sortLabel[order]}
          onSort={() => run(store.setSetting(SETTING_SORT, nextSort(order)).pipe(Effect.ignore))}
        />
      </div>
      </div>
      {rows.length === 0
        ? <p className={styles.empty}>{deferredQuery ? `No session in ${tab || "this list"} matches “${deferredQuery}”.` : `No sessions in ${tab || "this list"}.`}</p>
        : (
          <ul className={styles.rows}>
            {rows.map((session) => {
              const key = sessionKey(session);

              return (
                <SessionRow
                  key={key}
                  session={session}
                  agents={list.agents}
                  unfolded={unfolded.has(key)}
                  selected={current !== undefined && sessionKey(current) === key && (wide || asked !== undefined)}
                  window={asked ? window : undefined}
                  onToggleWindows={() => toggle(key)}
                />
              );
            })}
          </ul>
        )}
    </>
  );

  return <Split list={listing} detail={detail} label={current ? displayName(current.name) : "Session"} onClose={() => close("sessions")} />;
}
