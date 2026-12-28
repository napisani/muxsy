import { Schema } from "effect";
import { useId, useState } from "react";
import {
  LOCAL_HOST,
  Method,
  widgetTemplateSchema,
  type Session,
  type Widget,
} from "../../api/contracts.ts";
import { Icon } from "../../components/Icon/Icon.tsx";
import { useDaemon, useDaemonStore } from "../../hooks/useDaemon.ts";
import { useSessionChoice } from "../../hooks/useSessionLayout.ts";
import { qualified, sessionKey } from "../../model/present.ts";
import type { ViewProps } from "../contracts.ts";
import { newestWidget } from "./newest.ts";
import { useWidgetAction } from "./useWidgetAction.ts";
import { useWidgets } from "./useWidgets.ts";
import { useChatWidget } from "./useChatWidget.ts";
import { WidgetFrame } from "./WidgetFrame.tsx";
import { WidgetLibrary } from "./WidgetLibrary.tsx";
import styles from "./Widgets.module.css";

/** The widget to show: the one chosen, else the newest. */
function useChosen(session: Session, items: readonly Widget[] | undefined) {
  const newest = newestWidget(items ?? []);
  const [selected, select] = useState<string>();
  // What was chosen last time holds until an agent opens or updates another.
  const [left, leave] = useSessionChoice(sessionKey(session), "widget");
  const [lastChosen, newestThen] = left?.split(" ") ?? [];

  // A widget someone opens or updates while another is chosen stays in the list.
  const chosen =
    selected ?? (newestThen === newest?.id ? lastChosen : undefined);

  return {
    newest,
    current: items?.find((item) => item.id === chosen) ?? newest,
    choose: (id: string) => {
      select(id);
      leave(`${id} ${newest?.id}`);
    },
  };
}

export default function Widgets(props: ViewProps) {
  return <SessionWidgets key={sessionKey(props.session)} {...props} />;
}

function SessionWidgets({ session, target, address }: ViewProps) {
  const { list } = useDaemon();
  const { host } = session;
  const key = session.short_id ?? session.id;
  const { items, problem, refresh } = useWidgets(session);
  const { current, newest, choose } = useChosen(session, items);
  const [library, showLibrary] = useState(false);

  if (problem) {
    return <p role="status">{problem}</p>;
  }

  if (!items) {
    return <p role="status">Reading widgets…</p>;
  }

  const local = host === LOCAL_HOST;

  const agent = list?.agents.find(
    (item) => qualified(item.host, item.id) === address,
  );

  return (
    <div className={styles.panel}>
      <div className={styles.toolbar}>
        {current ? (
          <select
            aria-label="Widget"
            value={current.id}
            onChange={(event) => choose(event.target.value)}
          >
            {items.map(({ id, title }) => (
              <option key={id} value={id}>
                {title}
              </option>
            ))}
          </select>
        ) : (
          <p>No widgets in this session.</p>
        )}
        {local ? (
          <button type="button" onClick={() => showLibrary(true)}>
            <Icon name="plus" size="sm" /> Add from library
          </button>
        ) : null}
        {current && (local || current === newest) ? (
          <WidgetActions
            key={current.id + ":" + current.revision}
            item={current}
            session={local ? key : undefined}
            newest={current === newest}
            refresh={refresh}
          />
        ) : null}
      </div>
      {library && local ? (
        <WidgetLibrary
          items={items}
          local={{ session: key, pane: target.pane, run: agent?.id }}
          onClose={() => showLibrary(false)}
          onOpen={(id) => {
            choose(id);
            showLibrary(false);
            refresh();
          }}
          refresh={refresh}
        />
      ) : null}
      {current ? (
        <WidgetFrame
          key={current.id + ":" + current.revision}
          item={current}
          host={host}
          address={address}
          refresh={refresh}
        />
      ) : (
        <p className={styles.hint}>
          Ask an agent to show you something as a widget.
        </p>
      )}
    </div>
  );
}

function WidgetActions({
  item,
  session,
  newest,
  refresh,
}: {
  item: Widget;
  session?: string;
  newest: boolean;
  refresh: () => void;
}) {
  const menu = useId();
  const store = useDaemonStore();
  const chat = useChatWidget(newest ? item : undefined);
  const { busy, problem, perform } = useWidgetAction();
  const [removing, confirm] = useState<number>();
  const { id, revision } = item;

  function add() {
    perform(
      store.call(
        Method.widgetSave,
        { id, revision },
        widgetTemplateSchema,
        10_000,
      ),
      refresh,
    );
  }

  function remove() {
    perform(
      store.call(
        Method.widgetRemove,
        { session, id, revision, expected: removing },
        Schema.Struct({}),
        10_000,
      ),
      refresh,
    );
  }

  return (
    <>
      <button
        type="button"
        aria-label="Widget actions"
        title="Widget actions"
        popoverTarget={menu}
      >
        <Icon name="sliders" />
      </button>
      <div
        id={menu}
        className={styles.actions}
        popover="auto"
        onToggle={(event) => {
          if (event.newState === "closed") {
            confirm(undefined);
          }
        }}
      >
        <strong>{item.title}</strong>
        {session && !item.template ? (
          <>
            <button type="button" disabled={busy} onClick={add}>
              Add to library
            </button>
            <p>
              Reuse the title and HTML on this host. Input and state stay here.
            </p>
          </>
        ) : null}
        {item.template ? <p role="status">In widget library</p> : null}
        {chat ? (
          <button
            type="button"
            disabled={busy}
            onClick={() => perform(chat.toggle)}
          >
            {chat.isHidden ? "Show in chat" : "Hide from chat"}
          </button>
        ) : null}
        {session && removing === undefined ? (
          <button
            type="button"
            className={styles.danger}
            disabled={busy}
            onClick={() => confirm(item.version)}
          >
            Remove from session
          </button>
        ) : null}
        {removing !== undefined ? (
          <div
            className={styles.confirm}
            role="group"
            aria-label="Remove from session?"
          >
            <p>Discard this copy and its state? The library won’t change.</p>
            <button
              type="button"
              disabled={busy}
              onClick={() => confirm(undefined)}
            >
              Cancel
            </button>
            <button
              type="button"
              className={styles.danger}
              disabled={busy}
              onClick={remove}
            >
              Discard copy
            </button>
          </div>
        ) : null}
        {problem ? <p role="alert">{problem}</p> : null}
      </div>
    </>
  );
}
