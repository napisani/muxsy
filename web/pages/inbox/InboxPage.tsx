import { useLayoutEffect, useRef, useState } from "react";
import { href } from "../../app/route.ts";
import { AgentPanel, type Next } from "../../components/AgentPanel/AgentPanel.tsx";
import { AgentViewSwitch } from "../../components/AgentPanel/AgentViewSwitch.tsx";
import { useAgentView } from "../../components/AgentPanel/useAgentView.ts";
import { useDaemon } from "../../hooks/useDaemon.ts";
import { useNow } from "../../hooks/useNow.ts";
import { Attention } from "../../model/lamp.ts";
import { place, sessionKey } from "../../model/present.ts";
import { folded, inbox, inboxRowName, sectionTitle, type InboxRow as Row } from "./inbox.ts";
import { InboxRow } from "./InboxRow/InboxRow.tsx";
import { useInboxSplit } from "./useInboxSplit.ts";
import styles from "./InboxPage.module.css";

function groups(rows: readonly Row[]): [string, Row[]][] {
  const grouped = new Map<string, Row[]>();
  for (const row of rows) {
    grouped.set(row.section, [...(grouped.get(row.section) ?? []), row]);
  }
  return [...grouped];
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

export function InboxPage({ selected }: { selected?: string }) {
  const { list } = useDaemon();
  const now = useNow();
  const split = useInboxSplit();
  const view = useAgentView("inbox");
  const [showFolded, setShowFolded] = useState(false);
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
  if (!list) {
    return <p className={styles.empty} role="status">Connecting to the daemon…</p>;
  }
  const all = inbox(list);
  const hidden = all.filter((row) => folded(row.section)).length;
  const rows = showFolded ? all : all.filter((row) => !folded(row.section));
  const asked = selected ? all.find((row) => row.address === selected) : undefined;
  const current = asked ?? (split && !selected ? rows[0] : undefined);
  let detail = null;
  if (current) {
    const session = place(list.all)(current.agent);
    const changes = session ? href("changes", sessionKey(session), current.agent.pane, current.address) : undefined;
    detail = <AgentPanel key={current.address} surface="inbox" agent={current.agent} address={current.address} name={inboxRowName(current)} next={nextWaiting(all, current)} fork={href("fork", current.address)} changes={changes} />;
  } else if (selected || split) {
    detail = <p className={styles.empty}>{selected ? "That agent is gone." : "No agents yet."}</p>;
  }
  return (
    <div className={styles.layout}>
      <header className={styles.toolbar}>
        {focused
          ? <a className={styles.back} href={href("inbox")} aria-label="Back to Inbox">← Inbox</a>
          : <h1>Inbox</h1>}
        <AgentViewSwitch {...view} compact />
      </header>
      <section className={styles.list} ref={listing} aria-label="Inbox agents" hidden={focused} tabIndex={-1} onScroll={(event) => {
        if (!focused) {
          scroll.current = event.currentTarget.scrollTop;
        }
      }}>
        {rows.length === 0
          ? <p className={styles.empty}>Nothing needs you. <a href={href("sessions")}>See every session</a></p>
          : groups(rows).map(([section, members]) => (
            <section key={section} aria-labelledby={`section-${section}`}>
              <h2 id={`section-${section}`} className={styles.section}>
                <span>{sectionTitle(section)}</span>
                <span>{members.length}</span>
              </h2>
              <ul className={styles.rows}>
                {members.map((row) => (
                  <InboxRow key={row.address} row={row} now={now} selected={current?.address === row.address} onOpen={() => {
                    openedRow.current = row.address;
                  }} />
                ))}
              </ul>
            </section>
          ))}
        {hidden > 0
          ? (
            <button type="button" className={styles.fold} onClick={() => setShowFolded((shown) => !shown)}>
              {showFolded ? "Hide snoozed and settled" : `Show ${hidden} snoozed or settled`}
            </button>
          )
          : null}
      </section>
      {detail
        ? <section className={styles.detail} ref={panel} aria-label={current ? inboxRowName(current) : "Agent"} tabIndex={-1}>{detail}</section>
        : null}
    </div>
  );
}
