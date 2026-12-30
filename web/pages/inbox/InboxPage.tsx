import { Effect, Result } from "effect";
import {
  useCallback,
  useDeferredValue,
  useEffect,
  useLayoutEffect,
  useRef,
  useState,
} from "react";
import {
  Method,
  markResultSchema,
  type SessionList,
} from "../../api/contracts.ts";
import { close, href } from "../../app/route.ts";
import { AgentPanel } from "../../components/AgentPanel/AgentPanel.tsx";
import { ForkLink } from "../../components/AgentPanel/ForkLink.tsx";
import { Marks } from "../../components/Marks/Marks.tsx";
import { useAgentView } from "../../components/AgentPanel/useAgentView.ts";
import {
  FacetChips,
  FacetMenu,
} from "../../components/FacetMenu/FacetMenu.tsx";
import {
  ListOptions,
  ListToolbar,
} from "../../components/ListToolbar/ListToolbar.tsx";
import {
  SessionHeader,
  type Next,
} from "../../components/SessionHeader/SessionHeader.tsx";
import { useResume } from "../../components/SessionHeader/useResume.ts";
import type { OpenSection } from "../../components/SessionHeader/section.ts";
import { Split } from "../../components/Split/Split.tsx";
import {
  AgentGlyph,
  StateIcon,
} from "../../components/StateIcon/StateIcon.tsx";
import { mountEffect, useRunEffect } from "../../hooks/effectTasks.ts";
import { useDaemon, useDaemonStore } from "../../hooks/useDaemon.ts";
import { useSeenOnOpen } from "../../hooks/useSeenOnOpen.ts";
import { useFacetView } from "../../hooks/useFacetView.ts";
import { facets, type Facets } from "../../model/facet.ts";
import { FeedbackDetails } from "../../app/Feedback/Feedback.tsx";
import { usePageKeys } from "../../hooks/usePageKeys.ts";
import { useMetadataRefresh } from "../../hooks/useMetadataRefresh.ts";
import { useNow } from "../../hooks/useNow.ts";
import { TABLET, useMediaQuery } from "../../hooks/useWide.ts";
import { Attention } from "../../model/lamp.ts";
import { hostOf, sessionKey } from "../../model/present.ts";
import {
  bulkMarks,
  filterInbox,
  folded,
  inbox,
  PINNED,
  rowFacets,
  sectionOf,
  inboxRowName,
  type InboxRow as Row,
} from "./inbox.ts";
import {
  AgentActions,
  SessionActions,
} from "../sessions/SessionPanel/SessionActions.tsx";
import { SessionFacts } from "../sessions/SessionPanel/SessionPanel.tsx";
import { InboxRow } from "./InboxRow.tsx";
import { InboxStopped } from "./InboxStopped.tsx";
import styles from "./InboxPage.module.css";

function InboxActions({
  rows,
  filtered,
  filtering,
}: {
  rows: readonly Row[];
  filtered: boolean;
  filtering: boolean;
}) {
  const store = useDaemonStore();
  const run = useRunEffect();
  const [busy, setBusy] = useState(false);
  const [report, setReport] = useState("");
  const metadata = useMetadataRefresh();
  useEffect(() => {
    if (!report || busy) {
      return;
    }

    return mountEffect(
      Effect.sleep(5000).pipe(Effect.andThen(Effect.sync(() => setReport("")))),
    );
  }, [busy, report]);

  function apply(
    action: "seen" | "settle",
    marks: ReturnType<typeof bulkMarks>,
  ) {
    setBusy(true);
    setReport(`Marking ${marks.length}…`);
    run(
      Effect.forEach(
        marks,
        (mark) =>
          store.call(Method.mark, mark, markResultSchema).pipe(Effect.result),
        { concurrency: 4 },
      ).pipe(
        Effect.map((outcomes) => {
          const failed = outcomes.filter(Result.isFailure).length;
          const verb = action === "seen" ? "Marked seen" : "Settled";

          setReport(
            `${verb}: ${marks.length - failed}${failed ? ` · ${failed} failed` : ""}`,
          );
          setBusy(false);
        }),
      ),
    );
  }

  return (
    <>
      <ListOptions label="Inbox actions" icon="more" active={false}>
        <div
          className={styles.bulk}
          role="group"
          aria-label={filtered ? "Search matches" : "All agents"}
        >
          <span>
            Bulk actions · {filtered ? "Search matches" : "All agents"}
          </span>
          <p>
            Seen clears unread and failed results. Settle also hides idle agents
            until their state changes.
          </p>
          {(["seen", "settle"] as const).map((action) => {
            const marks = bulkMarks(rows, action);

            return (
              <button
                key={action}
                type="button"
                disabled={busy || filtering || !marks.length}
                onClick={(event) => {
                  // Disabling the button can cancel its native popover action.
                  event.currentTarget
                    .closest<HTMLElement>("[popover]")
                    ?.hidePopover();
                  apply(action, marks);
                }}
              >
                {action === "seen" ? "Mark all seen" : "Settle all"}{" "}
                <span>{marks.length}</span>
              </button>
            );
          })}
        </div>
        <button
          type="button"
          disabled={metadata.busy}
          onClick={metadata.refresh}
        >
          Refresh all session metadata
        </button>
      </ListOptions>
      {report ? <p role="status">{report}</p> : null}
      {metadata.message ? <p role="status">{metadata.message}</p> : null}
    </>
  );
}

function InboxSections({
  rows,
  rules,
  group,
  narrowedBy,
  now,
  active,
  onOpen,
}: {
  rows: readonly Row[];
  rules: Facets;
  group: string;
  /** What left the list empty, when something did. */
  narrowedBy?: "search" | "filter";
  now: number;
  active?: string;
  onOpen: (address: string) => void;
}) {
  const resume = useResume();

  if (rows.length === 0) {
    return (
      <p className={styles.empty} role="status">
        {narrowedBy ? (
          `No agents match the ${narrowedBy}.`
        ) : (
          <>
            Nothing needs you. <a href={href("sessions")}>See every session</a>
          </>
        )}
      </p>
    );
  }

  const renderRows = (members: readonly Row[]) => (
    <ul className={styles.rows}>
      {members.map((row) => (
        <InboxRow
          key={row.address}
          row={row}
          to={resume(href("inbox", row.address), row.session, {
            pane: row.agent.pane,
            fromAgent: row.address,
          })}
          now={now}
          selected={active === row.address}
          onOpen={() => onOpen(row.address)}
        />
      ))}
    </ul>
  );

  return [...Map.groupBy(rows, (row) => row.section)].map(
    ([section, members]) => (
      <section key={section} aria-labelledby={`section-${section}`}>
        <h2 id={`section-${section}`} className={styles.section}>
          <span>
            {section === PINNED ? "Pinned" : rules.valueTitle("state", section)}
          </span>
          <span>{members.length}</span>
        </h2>
        {group
          ? rules.group(members, rowFacets, group).map((grouped) => (
              <div key={grouped.value}>
                <h3 className={styles.category}>{grouped.title}</h3>
                {renderRows(grouped.rows)}
              </div>
            ))
          : renderRows(members)}
      </section>
    ),
  );
}

// nextWaiting is the agent after current that needs the person, wrapping.
function nextWaiting(rows: readonly Row[], current: Row): Next | undefined {
  const waiting = rows.filter(
    (row) => sectionOf(row.agent) === Attention.needsYou,
  );

  const at = waiting.findIndex((row) => row.address === current.address);
  const next = waiting[(at + 1) % waiting.length];

  if (!next || next.address === current.address) {
    return undefined;
  }

  return {
    href: href("inbox", next.address),
    name: inboxRowName(next),
    kind: next.agent.kind,
  };
}

function InboxHeader({
  row,
  all,
  section,
  compact,
  opened,
}: {
  row?: Row;
  all: readonly Row[];
  section?: string;
  compact: boolean;
  opened: boolean;
}) {
  const view = useAgentView("inbox", row?.session && sessionKey(row.session));

  // On a small screen the other views have the page to themselves.
  if (!row || (compact && section)) {
    return null;
  }

  const { session, agent, address } = row;

  return (
    <SessionHeader
      name={inboxRowName(row)}
      agent={agent}
      address={address}
      view={view}
      section={section}
      chat={href("inbox", address)}
      opened={opened}
      source={
        session
          ? {
              session: sessionKey(session),
              pane: agent.pane,
              fromAgent: address,
            }
          : undefined
      }
      inbox={{
        back: compact ? href("inbox") : undefined,
        next: nextWaiting(all, row),
      }}
      icons={
        <>
          <StateIcon agent={agent} />
          <AgentGlyph kind={agent.kind} />
        </>
      }
      actions={
        session ? (
          <SessionActions
            session={session}
            agent={agent}
            onRemoved={() => close("inbox")}
          >
            <Marks agent={agent} address={address} />
            <ForkLink agent={agent} />
          </SessionActions>
        ) : (
          <AgentActions>
            <Marks agent={agent} address={address} />
            <ForkLink agent={agent} />
          </AgentActions>
        )
      }
      session={session}
    >
      {session ? <SessionFacts session={session} /> : null}
    </SessionHeader>
  );
}

/** On a small screen, opening a row moves focus into it, and coming back returns to the row and its scroll position. */
function useReturnToRow(
  focused: boolean,
  selected: string | undefined,
  loaded: boolean,
) {
  const listing = useRef<HTMLElement>(null);
  const panel = useRef<HTMLElement>(null);
  const scroll = useRef(0);
  const openedRow = useRef<string | undefined>(undefined);
  const wasInDetail = useRef(false);
  const returnedTo = useRef<string | undefined>(undefined);

  const focusRow = useCallback((address: string | undefined) => {
    const links = Array.from(listing.current?.querySelectorAll("a") ?? []);

    const row = links.find(
      (link) => link.getAttribute("href") === href("inbox", address),
    );

    (row ?? listing.current)?.focus({ preventScroll: true });
  }, []);

  useLayoutEffect(() => {
    if (focused && panel.current) {
      returnedTo.current = undefined;
      openedRow.current ??= selected;

      if (!panel.current.contains(document.activeElement)) {
        panel.current.focus({ preventScroll: true });
      }

      wasInDetail.current = true;
    } else if (!selected && wasInDetail.current && listing.current) {
      wasInDetail.current = false;
      listing.current.scrollTop = scroll.current;
      focusRow(openedRow.current);
      returnedTo.current = openedRow.current;
      openedRow.current = undefined;
    }
  }, [focused, selected, loaded, focusRow]);

  // Opening an agent marks it seen, which moves its row to another section
  // and takes the focus with the old one, perhaps after the return.
  useLayoutEffect(() => {
    if (returnedTo.current && document.activeElement === document.body) {
      focusRow(returnedTo.current);
    }
  });

  return {
    listing,
    panel,
    opened: (address: string) => {
      openedRow.current = address;
    },
    scrolled: (top: number) => {
      if (!focused) {
        scroll.current = top;
      }
    },
  };
}

/** R writes to the agent shown, and N opens the next one waiting. */
function useInboxKeys(
  panel: React.RefObject<HTMLElement | null>,
  all: readonly Row[],
  rows: readonly Row[],
  current: Row | undefined,
) {
  usePageKeys((event) => {
    if (!event.shiftKey || event.ctrlKey || event.metaKey || event.altKey) {
      return;
    }

    if (event.key.toLowerCase() === "r") {
      event.preventDefault();
      panel.current?.querySelector("textarea")?.focus();
    }

    if (event.key.toLowerCase() === "n") {
      const first = rows.find(
        (row) => sectionOf(row.agent) === Attention.needsYou,
      );

      const next = current
        ? nextWaiting(all, current)?.href
        : first && href("inbox", first.address);

      if (next) {
        event.preventDefault();
        location.hash = next;
      }
    }
  });
}

function Listing({
  rows,
  matches,
  facetMenu,
  group,
  query,
  onQuery,
  filtering,
  showFolded,
  onFolded,
  asked,
  selected,
  active,
  onOpen,
  focused,
}: {
  rows: readonly Row[];
  matches: readonly Row[];
  facetMenu: Parameters<typeof FacetMenu>[0];
  group: string;
  query: string;
  onQuery: (query: string) => void;
  filtering: boolean;
  showFolded: boolean;
  onFolded: () => void;
  asked?: Row;
  selected?: string;
  active?: string;
  onOpen: (address: string) => void;
  focused: boolean;
}) {
  const now = useNow();
  const { rules, view } = facetMenu;

  const searching = query.trim() !== "";
  const filtered = searching || Object.keys(view.selected).length > 0;
  const narrowedBy = searching ? "search" : "filter";

  const hidden = matches.filter((row) => folded(row.section)).length;

  return (
    <>
      <FeedbackDetails
        grouped={group !== ""}
        filtering={filtered}
        showFolded={showFolded}
        rows={rows.length}
      />
      <h1 className="visually-hidden">Inbox</h1>
      <ListToolbar
        search="Search agents"
        query={query}
        onQuery={onQuery}
        newHref={href("new", hostOf(asked?.agent.host), "inbox", selected)}
        options={
          <>
            <FacetMenu {...facetMenu} />
            <InboxActions
              rows={matches}
              filtered={filtered}
              filtering={filtering}
            />
          </>
        }
      >
        <FacetChips
          {...facetMenu}
          shown={matches.length}
          total={facetMenu.rows.length}
        />
      </ListToolbar>
      <InboxSections
        rows={rows}
        rules={rules}
        group={group}
        narrowedBy={filtered ? narrowedBy : undefined}
        now={now}
        active={active}
        onOpen={onOpen}
      />
      {hidden > 0 ? (
        <button
          type="button"
          className={styles.fold}
          aria-expanded={showFolded}
          onClick={onFolded}
        >
          {showFolded
            ? "Hide snoozed and settled"
            : `Show ${hidden} snoozed or settled`}
        </button>
      ) : null}
      {focused ? null : <InboxStopped />}
    </>
  );
}

/** The inbox's rows: all, those the filter and facets keep, and those shown. */
function useInboxRows(
  list: SessionList | undefined,
  query: string,
  showFolded: boolean,
) {
  const view = useFacetView("inbox");
  const rules = facets(list?.facets ?? []);
  const all = list ? inbox(list) : [];

  const matches = filterInbox(all, query).filter((row) =>
    rules.matches(rowFacets(row), view.selected),
  );

  return {
    all,
    matches,
    rows: showFolded ? matches : matches.filter((row) => !folded(row.section)),
    facetMenu: {
      rules,
      rows: all.map(rowFacets),
      view,
      // The attention sections already group by state.
      grouped: ["state"],
      always: ["category"],
    },
  };
}

/** section is another view of the agent's session, open in place of its chat. */
export function InboxPage({
  selected,
  section,
}: {
  selected?: string;
  section?: OpenSection;
}) {
  const { list } = useDaemon();
  const split = useMediaQuery(TABLET);
  const [showFolded, setShowFolded] = useState(false);
  const [query, setQuery] = useState("");
  const deferredQuery = useDeferredValue(query).trim();
  const focused = !split && selected !== undefined;
  const place = useReturnToRow(focused, selected, list !== undefined);

  const { all, matches, rows, facetMenu } = useInboxRows(
    list,
    deferredQuery,
    showFolded,
  );

  const asked = all.find((row) => row.address === selected);
  useSeenOnOpen(section ? undefined : asked?.address, asked?.agent);

  const current = asked ?? (split && !selected ? rows[0] : undefined);
  useInboxKeys(place.panel, all, rows, current);

  if (!list) {
    return (
      <p className={styles.empty} role="status">
        Connecting to the daemon…
      </p>
    );
  }

  const listed = (
    <Listing
      rows={rows}
      matches={matches}
      facetMenu={facetMenu}
      group={facetMenu.view.group === "state" ? "" : facetMenu.view.group}
      query={query}
      onQuery={setQuery}
      filtering={query.trim() !== deferredQuery}
      showFolded={showFolded}
      onFolded={() => setShowFolded(!showFolded)}
      asked={asked}
      selected={selected}
      active={current?.address}
      onOpen={place.opened}
      focused={focused}
    />
  );

  return (
    <Split
      list={listed}
      listLabel="Inbox agents"
      label={current ? inboxRowName(current) : "Agent"}
      compact={{ as: "page" }}
      hideable={Boolean(current)}
      crowded={Boolean(section)}
      listRef={place.listing}
      detailRef={place.panel}
      onListScroll={(event) => place.scrolled(event.currentTarget.scrollTop)}
      onDetailFocus={(event) => {
        // A split can preview the first agent without a route. Keep it mounted if the keyboard or rotation closes the split.
        if (
          !selected &&
          current &&
          event.target instanceof HTMLTextAreaElement
        ) {
          location.hash = href("inbox", current.address);
        }
      }}
      detail={
        split || selected ? (
          <>
            <InboxHeader
              key={current?.address}
              row={current}
              all={all}
              section={section?.id}
              compact={!split}
              opened={selected !== undefined}
            />
            {section ? (
              section.view
            ) : (
              <InboxChat current={current} selected={selected} />
            )}
          </>
        ) : null
      }
    />
  );
}

function InboxChat({
  current,
  selected,
}: {
  current?: Row;
  selected?: string;
}) {
  if (!current) {
    return (
      <p className={styles.empty}>
        {selected ? "That agent is gone." : "No agent selected."}
      </p>
    );
  }

  const { address, agent, session } = current;

  return (
    <AgentPanel
      key={address}
      surface="inbox"
      agent={agent}
      address={address}
      name={inboxRowName(current)}
      source={
        session
          ? {
              session: sessionKey(session),
              pane: agent.pane,
              fromAgent: address,
            }
          : undefined
      }
    />
  );
}
