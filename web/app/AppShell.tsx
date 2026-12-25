import { useLayoutEffect, useRef, type ReactNode } from "react";
import { FeedbackButton } from "./Feedback/Feedback.tsx";
import { HelpButton, HelpDialog } from "./HelpButton.tsx";
import { Icon } from "../components/Icon/Icon.tsx";
import { useDaemon } from "../hooks/useDaemon.ts";
import { anyHostAllows } from "../model/capabilities.ts";
import styles from "./AppShell.module.css";
import { href, type View } from "./route.ts";
import { summarize, type Summary } from "./summary.ts";

const tabs: { view: View; label: string; icon: "inbox" | "sessions" | "automations" }[] = [
  { view: "inbox", label: "Inbox", icon: "inbox" },
  { view: "sessions", label: "Sessions", icon: "sessions" },
  { view: "automations", label: "Automations", icon: "automations" },
];

type Host = Summary["hosts"][number];

function HostItem({ host }: { host: Host }) {
  return (
    <li className={host.down ? `${styles.host} ${styles.hostDown}` : styles.host} title={host.down ? `Offline: ${host.problem ?? "unreachable"}` : "Online"}>
      <span className={host.down ? styles.dotDown : styles.dotUp} aria-hidden="true" />
      {host.name}
      <span className={styles.offline}>{host.down ? "offline" : null}</span>
      <span className="visually-hidden">{host.down ? "" : ", online"}</span>
    </li>
  );
}

// HostStatus is every host's link: by name on a wide screen; on a narrow one,
// a count that opens the list, so no host is ever cut off. A host that is
// down is a hollow dot and says so, not only in red.
function HostStatus({ hosts }: { hosts: readonly Host[] }) {
  const down = hosts.filter((host) => host.down).length;
  let label = `${hosts.length - down} of ${hosts.length} hosts online`;

  if (down === 0) {
    label = hosts.length === 1 ? (hosts[0]?.name ?? "") : `${hosts.length} hosts online`;
  }

  return (
    <>
      <ul className={styles.hosts} aria-label="Hosts">
        {hosts.map((host) => <HostItem key={host.name} host={host} />)}
      </ul>
      <details className={styles.hostsNarrow}>
        <summary>
          <span className={down > 0 ? styles.dotDown : styles.dotUp} aria-hidden="true" />
          {label}
        </summary>
        <ul className={styles.hostMenu} aria-label="Hosts">
          {hosts.map((host) => <HostItem key={host.name} host={host} />)}
        </ul>
      </details>
    </>
  );
}

/** within is the list the open view belongs to, as Changes opened from Inbox does. */
export function AppShell({ view, within, inboxDetail, children }: { view: View; within: View; inboxDetail: boolean; children: ReactNode }) {
  const daemon = useDaemon();
  const summary = summarize(daemon.list, daemon.self);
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
      element.style.setProperty("--app-height", fit ? `${viewport.height}px` : "");
      element.style.setProperty("--app-top", fit ? `${viewport.offsetTop}px` : "");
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

  const visibleTabs = tabs.filter((tab) => {
    switch (tab.view) {
      case "inbox": return anyHostAllows(daemon.list, "agent_track");
      case "automations": return anyHostAllows(daemon.list, "automations");
      default: return true;
    }
  });

  const nav = (
    <nav className={styles.nav} aria-label="Views">
      {visibleTabs.map((tab) => (
        <a key={tab.view} href={href(tab.view)} className={styles.tab} aria-current={tab.view === within ? "page" : undefined}>
          <Icon name={tab.icon} />
          <span>{tab.label}</span>
          {tab.view === "inbox" && summary.needsYou > 0
            ? <span className={styles.badge} aria-label={`${summary.needsYou} need you`}>{summary.needsYou}</span>
            : null}
        </a>
      ))}
    </nav>
  );

  return (
    <div ref={shell} data-view={view} className={inboxDetail ? `${styles.shell} ${styles.inboxDetail}` : styles.shell}>
      <a className={styles.skip} href="#main" onClick={(event) => {
        event.preventDefault();
        document.getElementById("main")?.focus();
      }}>Skip to main content</a>
      <header className={styles.header}>
        <div className={styles.top}>
          <span className={styles.word} translate="no">muxsy</span>
          <div className={styles.wideNav}>{nav}</div>
          <HostStatus hosts={summary.hosts} />
          <FeedbackButton />
          <HelpButton inHeader />
          <a className={styles.settings} href={href("settings")} aria-current={view === "settings" ? "page" : undefined} aria-label="Settings" title="Settings">
            <Icon name="settings" />
          </a>
        </div>
        <p className={styles.summary} aria-live="polite">
          {summary.agents} {summary.agents === 1 ? "agent" : "agents"}
          {summary.needsYou > 0 ? <> · <b>{summary.needsYou} need you</b></> : null}
          {summary.working > 0 ? ` · ${summary.working} working` : null}
          {summary.unread > 0 ? ` · ${summary.unread} unread` : null}
        </p>
        {daemon.connection.state === "offline"
          ? <p className={styles.banner} role="status">Reconnecting to the daemon: {daemon.connection.problem}</p>
          : null}
        {daemon.list?.warnings.map((warning) => <p key={warning} className={styles.banner} role="status">{warning}</p>)}
      </header>
      <HelpDialog />
      <main id="main" className={styles.main} tabIndex={-1}>{children}</main>
      <div className={styles.bottomNav}>{nav}</div>
    </div>
  );
}
