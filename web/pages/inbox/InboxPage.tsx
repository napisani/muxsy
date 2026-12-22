import { Effect, Result } from "effect";
import { useDeferredValue, useEffect, useId, useLayoutEffect, useRef, useState } from "react";
import { Method, markResultSchema, type SessionList } from "../../api/contracts.ts";
import { close, href } from "../../app/route.ts";
import { AgentPanel, type Next } from "../../components/AgentPanel/AgentPanel.tsx";
import { AgentViewSwitch } from "../../components/AgentPanel/AgentViewSwitch.tsx";
import { useAgentView } from "../../components/AgentPanel/useAgentView.ts";
import { Icon } from "../../components/Icon/Icon.tsx";
import { ListFilter } from "../../components/ListFilter/ListFilter.tsx";
import { mountEffect, useRunEffect } from "../../hooks/effectTasks.ts";
import { useDaemon, useDaemonStore } from "../../hooks/useDaemon.ts";
import { useSeenOnOpen } from "../../hooks/useSeenOnOpen.ts";
import { FeedbackButton, FeedbackDetails } from "../../app/Feedback/Feedback.tsx";
import { usePageKeys } from "../../hooks/usePageKeys.ts";
import { useNow } from "../../hooks/useNow.ts";
import { Attention } from "../../model/lamp.ts";
import { hostOf, place, sessionKey } from "../../model/present.ts";
import { bulkMarks, filterInbox, folded, inbox, inboxCategoryIndex, inboxCategoryName, inboxRowName, sectionTitle, type InboxRow as Row } from "./inbox.ts";
import { SessionActions } from "../sessions/SessionPanel/SessionActions.tsx";
import { SessionFacts } from "../sessions/SessionPanel/SessionPanel.tsx";
import { InboxRow } from "./InboxRow/InboxRow.tsx";
import { InboxStopped } from "./InboxStopped.tsx";
import { useInboxSplit } from "./useInboxSplit.ts";
import styles from "./InboxPage.module.css";

const SETTING_INBOX_GROUPING = "inbox_group_by_category";

function InboxViewOptions({ grouped, view, rows, filtered, filtering }: {
  grouped: boolean;
  view: ReturnType<typeof useAgentView>;
  rows: readonly Row[];
  filtered: boolean;
  filtering: boolean;
}) {
  const id = useId();
  const store = useDaemonStore();
  const run = useRunEffect();
  const [problem, setProblem] = useState(false);
  const [busy, setBusy] = useState(false);
  const [report, setReport] = useState("");
  useEffect(() => {
    if (!report || busy) {
      return;
    }

    return mountEffect(Effect.sleep(5000).pipe(Effect.andThen(Effect.sync(() => setReport("")))));
  }, [busy, report]);

  function apply(action: "seen" | "settle", marks: ReturnType<typeof bulkMarks>) {
    // Disabling the button can cancel its native popover action.
    document.getElementById(id)?.hidePopover();
    setBusy(true);
    setReport(`Marking ${marks.length}…`);
    run(Effect.forEach(marks, (mark) => store.call(Method.mark, mark, markResultSchema).pipe(Effect.result), { concurrency: 4 }).pipe(
      Effect.map((outcomes) => {
        const failed = outcomes.filter(Result.isFailure).length;
        const verb = action === "seen" ? "Marked seen" : "Settled";

        setReport(`${verb}: ${marks.length - failed}${failed ? ` · ${failed} failed` : ""}`);
        setBusy(false);
      }),
    ));
  }

  const toggle = () => {
    setProblem(false);
    run(store.setSetting(SETTING_INBOX_GROUPING, grouped ? "off" : "on").pipe(
      Effect.catch(() => Effect.sync(() => setProblem(true))),
    ));
  };

  return (
    <>
      <button type="button" className={styles.optionsButton} popoverTarget={id} aria-label="Inbox view options" title="Inbox view options" data-active={grouped || view.mode === "terminal"}>
        <Icon name="sliders" />
      </button>
      <div id={id} className={styles.options} popover="auto" role="group" aria-label="Inbox view options">
        <AgentViewSwitch {...view} popoverTarget={id} />
        <label><input type="checkbox" checked={grouped} onChange={toggle} />Group by category</label>
        <div className={styles.bulk} role="group" aria-label={filtered ? "Search matches" : "All agents"}>
          <span>Bulk actions · {filtered ? "Search matches" : "All agents"}</span>
          <p>Seen clears unread and failed results. Settle also hides idle agents until their state changes.</p>
          {(["seen", "settle"] as const).map((action) => {
            const marks = bulkMarks(rows, action);

            return (
              <button key={action} type="button"
                disabled={busy || filtering || !marks.length} onClick={() => void apply(action, marks)}>
                {action === "seen" ? "Mark all seen" : "Settle all"} <span>{marks.length}</span>
              </button>
            );
          })}
        </div>
      </div>
      {report ? <p role="status">{report}</p> : null}
      {problem ? <p role="alert">Could not remember Inbox grouping.</p> : null}
    </>
  );
}

function InboxSections({ rows, categories, filtered, now, active, onOpen }: {
  rows: readonly Row[];
  categories?: readonly string[];
  filtered: boolean;
  now: number;
  active?: string;
  onOpen: (address: string) => void;
}) {
  if (rows.length === 0) {
    return <p className={styles.empty} role="status">
      {filtered ? "No agents match the filter." : <>Nothing needs you. <a href={href("sessions")}>See every session</a></>}
    </p>;
  }

  const renderRows = (members: readonly Row[]) => (
    <ul className={styles.rows}>
      {members.map((row) => (
        <InboxRow key={row.address} row={row} now={now} selected={active === row.address} onOpen={() => onOpen(row.address)} />
      ))}
    </ul>
  );

  return [...Map.groupBy(rows, (row) => row.section)].map(([section, members]) => (
    <section key={section} aria-labelledby={`section-${section}`}>
      <h2 id={`section-${section}`} className={styles.section}>
        <span>{sectionTitle(section)}</span>
        <span>{members.length}</span>
      </h2>
      {categories
        ? [...Map.groupBy(members, (row) => inboxCategoryIndex(row, categories))].map(([index, group]) => (
          <div key={index}>
            <h3 className={styles.category}>{inboxCategoryName(categories, index)}</h3>
            {renderRows(group)}
          </div>
        ))
        : renderRows(members)}
    </section>
  ));
}

// nextWaiting is the agent after current that needs the person, wrapping.
function nextWaiting(rows: readonly Row[], current: Row): Next | undefined {
  const waiting = rows.filter((row) => row.section === Attention.needsYou);
  const at = waiting.findIndex((row) => row.address === current.address);
  const next = waiting[(at + 1) % waiting.length];

  if (!next || next.address === current.address) {
    return undefined;
  }

  return { href: href("inbox", next.address), name: inboxRowName(next), kind: next.agent.kind };
}

function inboxDetail(current: Row | undefined, selected: string | undefined, split: boolean, all: readonly Row[], list: SessionList) {
  let detail = null;

  if (current) {
    const session = place(list.all)(current.agent);
    const changes = session ? href("changes", sessionKey(session), current.agent.pane, current.address) : undefined;
    detail = <AgentPanel key={current.address} surface="inbox" agent={current.agent} address={current.address} name={inboxRowName(current)} next={nextWaiting(all, current)} fork={href("fork", current.address)} changes={changes}
      details={session ? <SessionFacts session={session} /> : undefined}
      actions={session ? <SessionActions session={session} onRemoved={() => close("inbox")} /> : undefined} />;
  } else if (selected || split) {
    detail = <p className={styles.empty}>{selected ? "That agent is gone." : "No agent selected."}</p>;
  }

  return detail;
}

export function InboxPage({ selected }: { selected?: string }) {
  const { list, settings } = useDaemon();
  const grouped = settings[SETTING_INBOX_GROUPING] === "on";
  const now = useNow();
  const split = useInboxSplit();
  const view = useAgentView("inbox");
  const [showFolded, setShowFolded] = useState(false);
  const [query, setQuery] = useState("");
  const deferredQuery = useDeferredValue(query).trim();
  const listing = useRef<HTMLElement>(null);
  const panel = useRef<HTMLElement>(null);
  const scroll = useRef(0);
  const openedRow = useRef<string | undefined>(undefined);
  const wasInDetail = useRef(false);
  const focused = !split && selected !== undefined;
  const loaded = list !== undefined;

  useLayoutEffect(() => {
    if (focused && panel.current) {
      openedRow.current ??= selected;

      if (!panel.current.contains(document.activeElement)) {
        panel.current.focus({ preventScroll: true });
      }

      wasInDetail.current = true;
    } else if (!selected && wasInDetail.current && listing.current) {
      wasInDetail.current = false;
      const links = Array.from(listing.current.querySelectorAll("a"));
      const row = links.find((link) => link.getAttribute("href") === href("inbox", openedRow.current));
      listing.current.scrollTop = scroll.current;
      (row ?? listing.current).focus({ preventScroll: true });
      openedRow.current = undefined;
    }
  }, [focused, selected, loaded]);

  const all = list ? inbox(list, grouped) : [];
  const asked = all.find((row) => row.address === selected);
  useSeenOnOpen(asked?.address, asked?.agent);

  const categories = grouped ? list?.categories : undefined;
  const matches = filterInbox(all, deferredQuery);
  const hidden = matches.filter((row) => folded(row.section)).length;
  const rows = showFolded ? matches : matches.filter((row) => !folded(row.section));
  const current = asked ?? (split && !selected ? rows[0] : undefined);

  usePageKeys((event) => {
    if (!event.shiftKey || event.ctrlKey || event.metaKey || event.altKey) {
      return;
    }

    if (event.key.toLowerCase() === "r") {
      event.preventDefault();
      panel.current?.querySelector("textarea")?.focus();
    }

    if (event.key.toLowerCase() === "n") {
      const first = rows.find((row) => row.section === Attention.needsYou);
      const next = current ? nextWaiting(all, current)?.href : first && href("inbox", first.address);

      if (next) {
        event.preventDefault();
        location.hash = next;
      }
    }
  });

  if (!list) {
    return <p className={styles.empty} role="status">Connecting to the daemon…</p>;
  }

  const detail = inboxDetail(current, selected, split, all, list);

  return (
    <div className={styles.layout}>
      <FeedbackDetails grouped={grouped} filtering={Boolean(deferredQuery)} showFolded={showFolded} rows={rows.length} />
      <header className={styles.toolbar}>
        {focused ? (
          <>
            <a className={styles.back} href={href("inbox")} aria-label="Back to Inbox">← Inbox</a>
            <FeedbackButton />
            <AgentViewSwitch {...view} compact />
          </>
        ) : (
          <>
            <h1>Inbox</h1>
            <div className={styles.filter}>
              <ListFilter label="Filter agents" placeholder="Filter" query={query} onChange={setQuery} />
              <a className={styles.create} href={href("new", hostOf(asked?.agent.host), "inbox", selected)} aria-label="New session" title="New session">
                <Icon name="plus" />
              </a>
              <InboxViewOptions grouped={grouped} view={view} rows={matches} filtered={Boolean(deferredQuery)} filtering={query.trim() !== deferredQuery} />
            </div>
          </>
        )}
      </header>
      <section className={styles.list} ref={listing} aria-label="Inbox agents" hidden={focused} tabIndex={-1} onScroll={(event) => {
        if (!focused) {
          scroll.current = event.currentTarget.scrollTop;
        }
      }}>
        <InboxSections rows={rows} categories={categories} filtered={deferredQuery !== ""} now={now} active={current?.address} onOpen={(address) => {
          openedRow.current = address;
        }} />
        {hidden > 0
          ? (
            <button type="button" className={styles.fold} onClick={() => setShowFolded((shown) => !shown)}>
              {showFolded ? "Hide snoozed and settled" : `Show ${hidden} snoozed or settled`}
            </button>
          )
          : null}
        {focused ? null : <InboxStopped />}
      </section>
      {detail
        ? (
          <section className={styles.detail} ref={panel} aria-label={current ? inboxRowName(current) : "Agent"} tabIndex={-1}
            onFocus={(event) => {
              // A split can preview the first agent without a route. Keep it mounted if the keyboard or rotation closes the split.
              if (!selected && current && event.target instanceof HTMLTextAreaElement) {
                location.hash = href("inbox", current.address);
              }
            }}>
            {detail}
          </section>
        )
        : null}
    </div>
  );
}
