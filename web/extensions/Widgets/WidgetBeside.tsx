import { Effect, Option, Schema } from "effect";
import type { ReactNode } from "react";
import type { Agent, Session } from "../../api/contracts.ts";
import { viewHref, type SourceTarget } from "../../app/route-fragment.ts";
import { Icon } from "../../components/Icon/Icon.tsx";
import { useRunEffect } from "../../hooks/effectTasks.ts";
import { useDaemon, useDaemonStore } from "../../hooks/useDaemon.ts";
import { DESKTOP, useMediaQuery } from "../../hooks/useWide.ts";
import { hostOf } from "../../model/present.ts";
import { newestWidget } from "./newest.ts";
import { useWidgets } from "./useWidgets.ts";
import { WidgetFrame } from "./WidgetFrame.tsx";
import styles from "./Widgets.module.css";

const SETTING_HIDDEN = "widgets_hidden";

/** The last revision hidden of each widget; an update shows it again. */
const hiddenSchema = Schema.fromJsonString(Schema.Record(Schema.String, Schema.Int));
const readHidden = Schema.decodeUnknownOption(hiddenSchema);

type Props = {
  agent: Agent; address: string; source?: SourceTarget;
  /** Whether the page has room for a widget beside it on a desktop screen. */
  room: boolean;
};

/** Shows the session's newest widget beside the agent, or as a link where there is no room. */
export function WidgetBeside({ agent, children, ...props }: Props & { children: ReactNode }) {
  const { list } = useDaemon();
  const host = hostOf(agent.host);
  const session = list?.all.find((item) => !item.hidden && item.host === host && item.windows.some((window) => window.panes.some((pane) => pane.id === agent.pane)));

  return <div className={styles.beside}>
    <div className={styles.main}>{children}</div>
    {session ? <Newest session={session} {...props} /> : null}
  </div>;
}

function Newest({ session, address, source, room }: Omit<Props, "agent"> & { session: Session }) {
  const { settings } = useDaemon();
  const store = useDaemonStore();
  const run = useRunEffect();
  const wide = useMediaQuery(DESKTOP);
  const { items, refresh } = useWidgets(session);
  const hidden = Option.getOrElse(readHidden(settings[SETTING_HIDDEN] ?? "{}"), () => ({}));
  const item = newestWidget(items ?? []);

  if (!item || new Map(Object.entries(hidden)).get(item.id) === item.revision) {
    return null;
  }

  const kept = Object.entries(hidden).filter(([id]) => id !== item.id).slice(-49);
  const hide = () => run(store.setSetting(SETTING_HIDDEN, JSON.stringify(Object.fromEntries([...kept, [item.id, item.revision]]))).pipe(Effect.ignore));
  const link = source ? viewHref("muxsy.widgets", source) : undefined;
  const close = <button type="button" aria-label={`Hide ${item.title}`} title="Hide until it changes" onClick={hide}><Icon name="close" size="sm" /></button>;

  if (!wide || !room) {
    return <div className={styles.card}>
      {link ? <a href={link}>{item.title}<Icon name="chevron" size="sm" /></a> : <span>{item.title}</span>}
      {close}
    </div>;
  }

  return <aside className={styles.aside} aria-label={item.title}>
    <header>
      <h3>{item.title}</h3>
      {link ? <a href={link}>Open</a> : null}
      {close}
    </header>
    <WidgetFrame key={item.id + ":" + item.revision} item={item} host={session.host} address={address} refresh={refresh} />
  </aside>;
}
