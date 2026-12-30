import {
  useEffect,
  useId,
  useLayoutEffect,
  useRef,
  type ReactNode,
} from "react";
import { FeedbackButton } from "./Feedback/Feedback.tsx";
import { HelpButton, HelpDialog } from "./HelpButton.tsx";
import { Icon } from "../components/Icon/Icon.tsx";
import { useDaemon } from "../hooks/useDaemon.ts";
import { useNow } from "../hooks/useNow.ts";
import { anyHostAllows } from "../model/capabilities.ts";
import { ago } from "../model/present.ts";
import { useRegistry } from "../extensions/registry.ts";
import { CommandPalette } from "./Commands/CommandPalette.tsx";
import styles from "./AppShell.module.css";
import { href, type View } from "./route.ts";
import { inNativeApp, tellNativeApp } from "./native.ts";
import { summarize, type Summary } from "./summary.ts";

const tabs: {
  view: View;
  label: string;
  icon: "inbox" | "sessions" | "automations" | "pin";
}[] = [
  { view: "inbox", label: "Inbox", icon: "inbox" },
  { view: "sessions", label: "Sessions", icon: "sessions" },
  { view: "automations", label: "Automations", icon: "automations" },
  { view: "home", label: "Home", icon: "pin" },
];

function lastAnswered(at: string | undefined, now: number) {
  const age = at && now ? ago(at, now) : "";

  if (age === "") {
    return undefined;
  }

  return age === "now" ? "last answered just now" : `last answered ${age} ago`;
}

function HostProblem({
  problem,
  answered,
}: {
  problem?: string;
  answered?: string;
}) {
  const facts = [problem, answered].filter(Boolean);

  return facts.length ? <small>{facts.join(" · ")}</small> : null;
}

function HostStatus({ hosts }: { hosts: Summary["hosts"] }) {
  const id = useId();
  const now = useNow();
  const online = hosts.filter((host) => host.status === "online").length;
  const count = `${online} of ${hosts.length} online`;

  if (!hosts.length) {
    return null;
  }

  return (
    <>
      <button
        type="button"
        className={styles.hosts}
        popoverTarget={id}
        aria-label="Hosts"
        title={count}
        aria-description={count}
      >
        <span
          className={online === hosts.length ? styles.dotUp : styles.dotDown}
          aria-hidden="true"
        />
        Hosts
        <span aria-hidden="true">
          {online}/{hosts.length}
        </span>
      </button>
      <ul id={id} popover="auto" className={styles.hostMenu} aria-label="Hosts">
        {hosts.map((host) => (
          <li key={host.name} className={styles.host}>
            <span
              className={
                host.status === "online" ? styles.dotUp : styles.dotDown
              }
              aria-hidden="true"
            />
            <span>
              {host.name}
              {host.serving && <strong>Serving this page</strong>}
            </span>
            <span>{host.status}</span>
            <HostProblem
              problem={host.problem}
              answered={lastAnswered(host.answered, now)}
            />
          </li>
        ))}
        {inNativeApp() ? (
          <li>
            <button
              type="button"
              className={styles.switchHost}
              onClick={() => tellNativeApp({ type: "home" })}
            >
              Switch host
            </button>
          </li>
        ) : null}
      </ul>
    </>
  );
}

/** within is the list the open view belongs to, as Changes opened from Inbox does. */
export function AppShell({
  view,
  within,
  page,
  inboxDetail,
  children,
}: {
  view: View;
  within: View;
  page?: string;
  inboxDetail: boolean;
  children: ReactNode;
}) {
  const daemon = useDaemon();
  const summary = summarize(daemon);
  const shell = useRef<HTMLDivElement>(null);

  useLayoutEffect(() => {
    const element = shell.current;
    const viewport = window.visualViewport;

    if (!element || !viewport) {
      return;
    }

    const fitViewport = () => {
      // A software keyboard can shrink the visible viewport without changing dvh.
      const fit = viewport.scale === 1 && viewport.height < window.innerHeight;
      element.style.setProperty(
        "--app-height",
        fit ? `${viewport.height}px` : "",
      );
      element.style.setProperty(
        "--app-top",
        fit ? `${viewport.offsetTop}px` : "",
      );
    };

    fitViewport();
    viewport.addEventListener("resize", fitViewport);
    viewport.addEventListener("scroll", fitViewport);
    window.addEventListener("resize", fitViewport);

    return () => {
      viewport.removeEventListener("resize", fitViewport);
      viewport.removeEventListener("scroll", fitViewport);
      window.removeEventListener("resize", fitViewport);
    };
  }, []);

  useEffect(() => {
    tellNativeApp({ type: "badge", count: summary.needsYou });
  }, [summary.needsYou]);

  const visibleTabs = tabs.filter((tab) => {
    switch (tab.view) {
      case "inbox":
        return anyHostAllows(daemon.list, "agent_track");
      case "automations":
        return anyHostAllows(daemon.list, "automations");
      default:
        return true;
    }
  });

  const pages = useRegistry().plugins.filter((plugin) => plugin.page?.nav);

  const nav = (
    <nav className={styles.nav} aria-label="Views">
      {visibleTabs.map((tab) => (
        <a
          key={tab.view}
          href={href(tab.view)}
          className={styles.tab}
          aria-current={
            tab.view === within && !pages.some(({ id }) => page === id)
              ? "page"
              : undefined
          }
        >
          <Icon name={tab.icon} />
          <span>{tab.label}</span>
          {tab.view === "inbox" && summary.needsYou > 0 ? (
            <span
              className={styles.badge}
              aria-label={`${summary.needsYou} need you`}
            >
              {summary.needsYou}
            </span>
          ) : null}
        </a>
      ))}
      {pages.map(({ id, page: entry }) => (
        <a
          key={id}
          className={styles.tab}
          href={href("page", id)}
          aria-current={page === id ? "page" : undefined}
        >
          <Icon name="pin" />
          <span>{entry?.title}</span>
        </a>
      ))}
    </nav>
  );

  return (
    <div
      ref={shell}
      data-view={view}
      className={
        inboxDetail ? `${styles.shell} ${styles.inboxDetail}` : styles.shell
      }
    >
      <a
        className={styles.skip}
        href="#main"
        onClick={(event) => {
          event.preventDefault();
          document.getElementById("main")?.focus();
        }}
      >
        Skip to main content
      </a>
      <header className={styles.header}>
        <div className={styles.top}>
          <span className={styles.word} translate="no">
            muxsy
          </span>
          <div className={styles.wideNav}>{nav}</div>
          <p className={styles.summary} aria-live="polite">
            {summary.agents} {summary.agents === 1 ? "agent" : "agents"}
            {summary.needsYou > 0 ? (
              <>
                {" "}
                · <b>{summary.needsYou} need you</b>
              </>
            ) : null}
            {summary.working > 0 ? ` · ${summary.working} working` : null}
            {summary.unread > 0 ? ` · ${summary.unread} unread` : null}
          </p>
          <HostStatus hosts={summary.hosts} />
          <FeedbackButton />
          <CommandPalette />
          <HelpButton inHeader />
          <a
            className={styles.settings}
            href={href("settings")}
            aria-current={view === "settings" ? "page" : undefined}
            aria-label="Settings"
            title="Settings"
          >
            <Icon name="settings" />
          </a>
        </div>
        {daemon.connection.state === "offline" ? (
          <p className={styles.banner} role="status">
            Reconnecting to the daemon: {daemon.connection.problem}
          </p>
        ) : null}
        {daemon.list?.warnings.map((warning) => (
          <p key={warning} className={styles.banner} role="status">
            {warning}
          </p>
        ))}
      </header>
      <HelpDialog />
      <main id="main" className={styles.main} tabIndex={-1}>
        {children}
      </main>
      <div className={styles.bottomNav}>{nav}</div>
    </div>
  );
}
