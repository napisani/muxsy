import { Effect } from "effect";
import { useState } from "react";
import { LOCAL_HOST, Method, widgetTemplateSchema, type Session, type Widget } from "../../api/contracts.ts";
import { useRunEffect } from "../../hooks/effectTasks.ts";
import { useDaemon, useDaemonStore } from "../../hooks/useDaemon.ts";
import { useSessionChoice } from "../../hooks/useSessionLayout.ts";
import { qualified, sessionKey } from "../../model/present.ts";
import type { ViewProps } from "../contracts.ts";
import { newestWidget } from "./newest.ts";
import { useWidgets } from "./useWidgets.ts";
import { WidgetFrame } from "./WidgetFrame.tsx";
import { WidgetPicker } from "./WidgetPicker.tsx";
import styles from "./Widgets.module.css";

/** The widget to show: the one chosen, else the newest. */
function useChosen(session: Session, items: readonly Widget[] | undefined) {
  const newest = newestWidget(items ?? []);
  const [selected, select] = useState<string>();
  // What was chosen last time holds until an agent opens or updates another.
  const [left, leave] = useSessionChoice(sessionKey(session), "widget");
  const [lastChosen, newestThen] = left?.split(" ") ?? [];
  // A widget someone opens or updates while another is chosen stays in the list.
  const chosen = selected ?? (newestThen === newest?.id ? lastChosen : undefined);

  return {
    current: items?.find((item) => item.id === chosen) ?? newest,
    choose: (id: string) => {
      select(id);
      leave(`${id} ${newest?.id}`);
    },
  };
}

export default function Widgets({ session, target, address }: ViewProps) {
  const store = useDaemonStore();
  const run = useRunEffect();
  const { list } = useDaemon();
  const { host } = session;
  const key = session.short_id ?? session.id;
  const { items, problem, refresh } = useWidgets(session);
  const { current, choose } = useChosen(session, items);
  const [saved, setSaved] = useState("");

  if (problem) {
    return <p role="status">{problem}</p>;
  }

  if (!items) {
    return <p role="status">Reading widgets…</p>;
  }

  const local = host === LOCAL_HOST;
  const agent = list?.agents.find((item) => qualified(item.host, item.id) === address);

  function save(id: string, revision: number) {
    run(store.call(Method.widgetSave, { id, revision }, widgetTemplateSchema, 10_000).pipe(Effect.match({
      onSuccess: () => { setSaved(""); refresh(); },
      onFailure: ({ message }) => setSaved(message),
    })));
  }

  return <div className={styles.panel}>
    <WidgetPicker items={items} current={current?.id} onSelect={choose}
      local={local ? { session: key, pane: target.pane, run: agent?.id } : undefined}
      onOpen={(id) => {
        choose(id);
        refresh();
      }} />
    {local && current && !current.template
      ? <button type="button" title="Keep this widget to open in any session" onClick={() => save(current.id, current.revision)}>Save</button>
      : null}
    {saved ? <p role="alert">{saved}</p> : null}
    {current ? <WidgetFrame key={current.id + ":" + current.revision} item={current} host={host} address={address} refresh={refresh} /> : null}
  </div>;
}
