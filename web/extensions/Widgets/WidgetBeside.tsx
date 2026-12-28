import { Effect } from "effect";
import type { ReactNode } from "react";
import type { Agent, Session } from "../../api/contracts.ts";
import { viewHref, type SourceTarget } from "../../app/route-fragment.ts";
import { Icon } from "../../components/Icon/Icon.tsx";
import { useRunEffect } from "../../hooks/effectTasks.ts";
import { useDaemon } from "../../hooks/useDaemon.ts";
import { DESKTOP, useMediaQuery } from "../../hooks/useWide.ts";
import { hostOf } from "../../model/present.ts";
import { newestWidget } from "./newest.ts";
import { useChatWidget } from "./useChatWidget.ts";
import { useWidgets } from "./useWidgets.ts";
import { WidgetFrame } from "./WidgetFrame.tsx";
import styles from "./Widgets.module.css";

type Props = {
  agent: Agent;
  address: string;
  source?: SourceTarget;
};

/** Shows the session's newest widget beside the agent, or as a link where there is no room. */
export function WidgetBeside({
  agent,
  children,
  ...props
}: Props & { children: ReactNode }) {
  const { list } = useDaemon();
  const host = hostOf(agent.host);

  const session = list?.all.find(
    (item) =>
      !item.hidden &&
      item.host === host &&
      item.windows.some((window) =>
        window.panes.some((pane) => pane.id === agent.pane),
      ),
  );

  return (
    <div className={styles.beside}>
      <div className={styles.main}>{children}</div>
      {session ? (
        <Newest
          key={session.host + ":" + session.id}
          session={session}
          {...props}
        />
      ) : null}
    </div>
  );
}

function Newest({
  session,
  address,
  source,
}: Omit<Props, "agent"> & { session: Session }) {
  const run = useRunEffect();
  const wide = useMediaQuery(DESKTOP);
  const { items, refresh } = useWidgets(session);
  const item = newestWidget(items ?? []);
  const chat = useChatWidget(item);

  if (!item || !chat || chat.isHidden) {
    return null;
  }

  const hide = () => run(chat.toggle.pipe(Effect.ignore));

  const link = source ? viewHref("muxsy.widgets", source) : undefined;

  const close = (
    <button
      type="button"
      aria-label={`Hide ${item.title}`}
      title="Hide until it changes"
      onClick={hide}
    >
      <Icon name="close" size="sm" />
    </button>
  );

  if (!wide) {
    return (
      <div className={styles.card}>
        {link ? (
          <a href={link}>
            {item.title}
            <Icon name="chevron" size="sm" />
          </a>
        ) : (
          <span>{item.title}</span>
        )}
        {close}
      </div>
    );
  }

  return (
    <aside className={styles.aside} aria-label={item.title}>
      <header>
        <h3>{item.title}</h3>
        {link ? <a href={link}>Open</a> : null}
        {close}
      </header>
      <WidgetFrame
        key={item.id + ":" + item.revision}
        item={item}
        host={session.host}
        address={address}
        refresh={refresh}
      />
    </aside>
  );
}
