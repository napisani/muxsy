import { Effect } from "effect";
import { useId, type ReactNode } from "react";
import type { Agent, Session } from "../../api/contracts.ts";
import { viewHref, type SourceTarget } from "../../app/route-fragment.ts";
import { useChatWidth } from "../../components/AgentPanel/useChatWidth.ts";
import { Icon } from "../../components/Icon/Icon.tsx";
import { useRunEffect } from "../../hooks/effectTasks.ts";
import { DESKTOP, useMediaQuery } from "../../hooks/useWide.ts";
import { newestWidget } from "./newest.ts";
import { ResizeHandle } from "../../components/ResizeHandle/ResizeHandle.tsx";
import { useAgentSession } from "./useAgentSession.ts";
import { useChatWidget } from "./useChatWidget.ts";
import { useWidgets } from "./useWidgets.ts";
import type { AfterTurn } from "../../components/Conversation/Conversation.tsx";
import { widgetTurns } from "./WidgetTurns.tsx";
import { WidgetFrame } from "./WidgetFrame.tsx";
import styles from "./Widgets.module.css";

type Props = {
  agent: Agent;
  address: string;
  source?: SourceTarget;
  children: (after: AfterTurn | undefined) => ReactNode;
};

/** Shows the session's newest widget beside the agent, or as a link where there is no room. */
export function WidgetBeside({ agent, children, ...props }: Props) {
  const chat = useId();
  const wide = useMediaQuery(DESKTOP);
  const { container, width, handle } = useChatWidth(wide, 0.4);
  const session = useAgentSession(agent);

  return (
    <div
      ref={container}
      className={styles.beside}
      style={{ gridTemplateColumns: `${width}px auto minmax(0, 1fr)` }}
    >
      {session ? (
        <SessionWidgets
          key={session.host + ":" + session.id}
          session={session}
          main={chat}
          handle={
            wide ? (
              <ResizeHandle
                label="Chat"
                controls={chat}
                width={width}
                handle={handle}
              />
            ) : undefined
          }
          {...props}
        >
          {children}
        </SessionWidgets>
      ) : (
        <div id={chat} className={styles.main}>
          {children(undefined)}
        </div>
      )}
    </div>
  );
}

function SessionWidgets({
  main,
  children,
  session,
  address,
  source,
  handle,
}: Omit<Props, "agent"> & {
  session: Session;
  main: string;
  /** Sets the chat's width beside the widget, where both fit. */
  handle?: ReactNode;
}) {
  const { items, refresh } = useWidgets(session);
  const item = newestWidget(items ?? []);
  const chat = useChatWidget(item);

  const run = useRunEffect();
  const shown = item && chat && !chat.isHidden;
  const beside = handle && shown ? item.id : undefined;
  const inline = (items ?? []).filter((entry) => entry.id !== beside);

  const conversation = (
    <div id={main} className={styles.main}>
      {children(widgetTurns(inline, session.host, address, refresh))}
    </div>
  );

  if (!shown) {
    return <>{conversation}</>;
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

  if (!handle) {
    return (
      <>
        {conversation}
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
      </>
    );
  }

  return (
    <>
      {conversation}
      {handle}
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
    </>
  );
}
