import { Effect, Schema } from "effect";
import { useDeferredValue, useState } from "react";
import { LIFECYCLE_TIMEOUT_MS, Method, type Session, type SessionList } from "../../api/contracts.ts";
import { close, href } from "../../app/route.ts";
import { ListOptions, ListToolbar } from "../../components/ListToolbar/ListToolbar.tsx";
import { useResume } from "../../components/SessionHeader/useResume.ts";
import type { OpenSection } from "../../components/SessionHeader/section.ts";
import { Split } from "../../components/Split/Split.tsx";
import { useRunEffect } from "../../hooks/effectTasks.ts";
import { useDaemon, useDaemonStore } from "../../hooks/useDaemon.ts";
import { FeedbackDetails } from "../../app/Feedback/Feedback.tsx";
import { TABLET, useMediaQuery } from "../../hooks/useWide.ts";
import { displayName, sessionKey } from "../../model/present.ts";
import { SessionPanel } from "./SessionPanel/SessionPanel.tsx";
import { SessionRow } from "./SessionRow/SessionRow.tsx";
import { SortOrder } from "../../model/preferences.ts";
import { categoriesOf, parseSort, resolveCategory, sortLabel, visibleRows } from "./sessions.ts";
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

function SessionViewOptions({ sort, onSort, fold }: {
  sort: SortOrder; onSort: (order: string) => void;
  /** Whether every session with several windows shows them. */
  fold?: { all: boolean; toggle: () => void };
}) {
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
    <ListOptions label="Session view options" active={sort !== SortOrder.recency || Boolean(fold?.all)}>
      <label>Sort by
        <select value={sort} onChange={(event) => onSort(event.target.value)}>
          {Object.entries(sortLabel).map(([order, label]) => <option key={order} value={order}>{label}</option>)}
        </select>
      </label>
      {fold ? <label><input type="checkbox" checked={fold.all} onChange={fold.toggle} />Show every window</label> : null}
      <button type="button" disabled={busy} onClick={refresh}>Refresh all session metadata</button>
    </ListOptions>
    {message ? <p role="status">{message}</p> : null}
  </>;
}

/** The categories, filter and rows, and what each is set to. */
function useSessionList(list: SessionList | undefined) {
  const { settings } = useDaemon();
  const [query, setQuery] = useState("");
  const deferred = useDeferredValue(query);
  const tabs = categoriesOf(list?.categories ?? []);
  const tab = resolveCategory(tabs, settings[SETTING_CATEGORY]);
  const order = parseSort(settings[SETTING_SORT]);

  return { query, setQuery, deferred, tabs, tab, order, rows: visibleRows(list?.all ?? [], tabs, tab, deferred, order) };
}

function Listing({ list, shown, current, window }: { list: SessionList; shown: ReturnType<typeof useSessionList>; current?: string; window?: string }) {
  const store = useDaemonStore();
  const run = useRunEffect();
  const [unfolded, setUnfolded] = useState<ReadonlySet<string>>(new Set());
  const { query, setQuery, deferred, tabs, tab, order, rows } = shown;
  const counts = countByTab(list.all, tabs);

  const toggle = (key: string) =>
    setUnfolded((current) => {
      const next = new Set(current);

      if (!next.delete(key)) {
        next.add(key);
      }

      return next;
    });

  // foldable are the shown sessions whose windows the row folds, as the
  // picker's every-session's-windows key unfolds them all.
  const foldable = rows.filter((session) => session.windows.length > 1).map((session) => sessionKey(session));
  const resume = useResume();
  const allUnfolded = foldable.length > 0 && foldable.every((key) => unfolded.has(key));

  return (
    <>
      <FeedbackDetails filtering={Boolean(deferred)} rows={rows.length} unfolded={unfolded.size} />
      <h1 className="visually-hidden">Sessions</h1>
      <ListToolbar filter="Filter sessions" query={query} onQuery={setQuery} newHref={href("new")}
        options={<SessionViewOptions sort={order} onSort={(next) => run(store.setSetting(SETTING_SORT, next).pipe(Effect.ignore))}
          fold={foldable.length > 0 ? { all: allUnfolded, toggle: () => setUnfolded(allUnfolded ? new Set() : new Set(foldable)) } : undefined} />}>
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
      </ListToolbar>
      <p className="visually-hidden" role="status">{rows.length} {rows.length === 1 ? "session" : "sessions"}</p>
      {rows.length === 0
        ? <p className={styles.empty}>{deferred ? `No session in ${tab || "this list"} matches “${deferred}”.` : `No sessions in ${tab || "this list"}.`}</p>
        : (
          <ul className={styles.rows}>
            {rows.map((session) => {
              const key = sessionKey(session);

              return (
                <SessionRow
                  key={key}
                  session={session}
                  to={resume(href("sessions", key), session)}
                  agents={list.agents}
                  unfolded={unfolded.has(key)}
                  selected={current === key}
                  window={window}
                  onToggleWindows={() => toggle(key)}
                />
              );
            })}
          </ul>
        )}
    </>
  );
}

/** section is another view of the session, open in place of its chat. */
export function SessionsPage({ selected, window, pane, checkoutNotices, section }: {
  selected?: string; window?: string; pane?: string; checkoutNotices?: readonly string[]; section?: OpenSection;
}) {
  const { list } = useDaemon();
  const wide = useMediaQuery(TABLET);
  const shown = useSessionList(list);

  if (!list) {
    return <p className={styles.empty} role="status">Connecting to the daemon…</p>;
  }

  // A wide screen always shows a session: the one asked for, else the first.
  const asked = selected ? list.all.find((session) => sessionKey(session) === selected) : undefined;
  const current = asked ?? (wide && !selected ? shown.rows[0] : undefined);
  let detail = null;

  if (current) {
    detail = <SessionPanel key={[sessionKey(current), window, pane].join(" ")} session={current} opened={Boolean(asked)}
      {...(asked ? { window, pane } : {})} agents={list.agents} checkoutNotices={checkoutNotices} section={section} />;
  } else if (section) {
    detail = section.view;
  } else if (selected || wide) {
    detail = <p className={styles.empty}>{selected ? "That session is gone." : "No sessions here."}</p>;
  }

  const listing = <Listing list={list} shown={shown} current={current && sessionKey(current)} window={asked ? window : undefined} />;

  return <Split list={listing} listLabel="Sessions list" detail={detail} label={current ? displayName(current.name) : "Session"} hideable={Boolean(current)} crowded={Boolean(section)}
    compact={section ? { as: "page" } : { as: "sheet", onClose: () => close("sessions") }} />;
}
