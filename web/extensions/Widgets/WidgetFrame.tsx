import { Effect, Schema } from "effect";
import { useEffect, useLayoutEffect, useRef, useState } from "react";
import { Method, type Widget } from "../../api/contracts.ts";
import { useAnnotationDrafts } from "../../components/Annotations/draftContext.ts";
import { useRunEffect } from "../../hooks/effectTasks.ts";
import { useDaemonStore } from "../../hooks/useDaemon.ts";
import { connectFrame, type WriteState } from "./bridge.ts";
import styles from "./Widgets.module.css";

type FrameProps = {
  item: Widget;
  host: string;
  /** The agent its messages go to: the one shown with it. */
  address?: string;
  refresh: () => void;
};

/** A widget in its sandbox. Key it by id and revision: a revision is a new document. */
export function WidgetFrame({ item, host, address, refresh }: FrameProps) {
  const store = useDaemonStore();
  const run = useRunEffect();
  const { post } = useAnnotationDrafts();
  const bridge = useRef<ReturnType<typeof connectFrame> | undefined>(undefined);
  const [notice, setNotice] = useState("");
  const [error, setError] = useState("");
  const { id, revision } = item;
  const recipient = useRef(address);

  useLayoutEffect(() => {
    recipient.current = address;
  }, [address]);

  useLayoutEffect(
    () => () => {
      bridge.current?.close();
      bridge.current = undefined;
    },
    [],
  );

  useEffect(() => {
    bridge.current?.snapshot(item);
  }, [item]);

  const write: WriteState = (expected, state, done) => {
    run(
      store
        .call(
          Method.widgetState,
          { host, id, revision, expected, state },
          Schema.Struct({}),
          10_000,
        )
        .pipe(
          Effect.match({
            onSuccess: () => {
              done(true);
              setNotice("");
              refresh();
            },
            onFailure: () => {
              done(false);
              setNotice(
                "Could not update state. Check the latest value before trying again.",
              );
              refresh();
            },
          }),
        ),
    );
  };

  function send(text: string, done: (success: boolean) => void) {
    // The bootstrap allows one message a click, but shares its realm with the widget. This the widget cannot fake.
    if (navigator.userActivation && !navigator.userActivation.isActive) {
      done(false);

      return;
    }

    if (!recipient.current) {
      setNotice("No agent here can receive messages.");
      done(false);

      return;
    }

    post(recipient.current, text, { widget: id }, (problem) => {
      setNotice(problem ? `Not sent: ${problem}` : "");
      done(!problem);
    });
  }

  function report(text: string) {
    setError((shown) => shown || text);
    run(
      store
        .call(
          Method.widgetReport,
          { host, id, revision, error: text },
          Schema.Struct({}),
          10_000,
        )
        .pipe(Effect.ignore),
    );
  }

  return (
    <div className={styles.body}>
      {notice ? <p role="status">{notice}</p> : null}
      {error ? (
        <div className={styles.error} role="status">
          <p>This widget hit an error: {error}</p>
          <button
            type="button"
            onClick={() => {
              send(`This widget hit an error: ${error}\nFix it.`, (sent) => {
                if (sent) {
                  setError("");
                }
              });
            }}
          >
            Ask agent to fix it
          </button>
        </div>
      ) : null}
      <iframe
        title={item.title}
        sandbox="allow-scripts"
        referrerPolicy="no-referrer"
        src="/widget-frame.html"
        onLoad={(event) => {
          const frame = event.currentTarget.contentWindow;

          if (frame && !bridge.current) {
            const { port1, port2 } = new MessageChannel();

            bridge.current = connectFrame(port1, item, { write, send, report });
            frame.postMessage(item.html, "*", [port2]);
          }
        }}
      />
    </div>
  );
}
