import { Effect, Schema } from "effect";
import { useEffect, useLayoutEffect, useRef, useState } from "react";
import {
  Method,
  widgetAttentionSchema,
  widgetStateSchema,
  type Widget,
} from "../../api/contracts.ts";
import { useAnnotationDrafts } from "../../components/Annotations/draftContext.ts";
import { mountEffect, useRunEffect } from "../../hooks/effectTasks.ts";
import { useDaemonStore } from "../../hooks/useDaemon.ts";
import { connectFrame, type MergeState, type Ran } from "./bridge.ts";
import { cleanDownloadName, describeSize } from "./downloadName.ts";
import styles from "./Widgets.module.css";

type Offer = { name: string; file: Blob; done: (saved: boolean) => void };

type FrameProps = {
  item: Widget;
  host: string;
  /** Sizes the frame to its document, for a widget drawn in the conversation. */
  fit?: boolean;
  /** The agent its messages go to: the one shown with it. */
  address?: string;
  refresh: () => void;
};

/** A widget in its sandbox. Key it by id and revision: a revision is a new document. */
export function WidgetFrame({
  item,
  host,
  address,
  refresh,
  fit = false,
}: FrameProps) {
  const store = useDaemonStore();
  const run = useRunEffect();
  const { post } = useAnnotationDrafts();
  const bridge = useRef<ReturnType<typeof connectFrame> | undefined>(undefined);
  const [notice, setNotice] = useState("");
  const [error, setError] = useState("");
  const [offer, setOffer] = useState<Offer>();
  const [height, setHeight] = useState<number>();
  const { id, revision } = item;
  const recipient = useRef(address);
  const element = useRef<HTMLIFrameElement>(null);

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

  const merge: MergeState = (patch, done) => {
    run(
      store
        .call(
          Method.widgetState,
          { host, id, revision, patch },
          widgetStateSchema,
          10_000,
        )
        .pipe(
          Effect.match({
            onSuccess: ({ version }) => {
              done(version);
              setNotice("");
              refresh();
            },
            onFailure: () => {
              done(undefined);
              setNotice("Could not update state.");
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

    post(
      recipient.current,
      text,
      { widget: id, wake: item.identity ? true : undefined },
      (problem) => {
        setNotice(problem ? `Not sent: ${problem}` : "");
        done(!problem);
      },
    );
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

  function answerOffer(saved: boolean) {
    if (offer) {
      if (saved) {
        // Saved as bytes of no type, so the page never opens what a widget made.
        const url = URL.createObjectURL(
          new Blob([offer.file], { type: "application/octet-stream" }),
        );

        const link = document.createElement("a");

        link.href = url;
        link.download = offer.name;
        link.click();
        setTimeout(() => URL.revokeObjectURL(url), 60_000);
      }

      offer.done(saved);
      setOffer(undefined);
    }
  }

  function ran(answer: Ran) {
    run(
      store
        .call(
          Method.widgetAnswer,
          { host, ...answer },
          Schema.Struct({}),
          10_000,
        )
        .pipe(Effect.ignore),
    );
  }

  // Holding this call is how the daemon knows the frame is open, and how it
  // hands the frame an agent's code to run.
  useEffect(() => {
    const frame = Array.from(crypto.getRandomValues(new Uint8Array(8)), (n) =>
      n.toString(16).padStart(2, "0"),
    ).join("");

    const attend = Effect.suspend(() =>
      store.call(
        Method.widgetAttend,
        {
          host,
          id,
          revision,
          frame,
          width: element.current?.clientWidth ?? 0,
          height: element.current?.clientHeight ?? 0,
          visible: document.visibilityState === "visible",
        },
        widgetAttentionSchema,
        35_000,
      ),
    ).pipe(
      Effect.tap(({ call, code }) => {
        if (call === undefined || code === undefined) {
          return Effect.void;
        }

        const live = bridge.current;

        return live
          ? Effect.sync(() => live.run(call, code))
          : store
              .call(
                Method.widgetAnswer,
                { host, call, ok: false, error: "The frame has not loaded." },
                Schema.Struct({}),
                10_000,
              )
              .pipe(Effect.ignore);
      }),
      Effect.catch(() => Effect.sleep(3000)),
      Effect.forever,
    );

    const stop = mountEffect(attend);

    return () => {
      stop();
      // The daemon keeps the interrupted call waiting, so say the frame is gone.
      Effect.runFork(
        store
          .call(
            Method.widgetAttend,
            {
              host,
              id,
              revision,
              frame,
              width: 0,
              height: 0,
              visible: false,
              closed: true,
            },
            widgetAttentionSchema,
            10_000,
          )
          .pipe(Effect.ignore),
      );
    };
  }, [store, host, id, revision]);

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
      {offer ? (
        <div className={styles.offer} role="group" aria-label="Save this file?">
          <p>
            Save this file? <strong>{offer.name}</strong> ·{" "}
            {describeSize(offer.file.size)}
          </p>
          <button type="button" onClick={() => answerOffer(false)}>
            Cancel
          </button>
          <button type="button" onClick={() => answerOffer(true)}>
            Save
          </button>
        </div>
      ) : null}
      <iframe
        ref={element}
        style={
          fit && height !== undefined
            ? { height: Math.min(Math.max(height, 80), 1200), flex: "none" }
            : undefined
        }
        title={item.title}
        sandbox="allow-scripts"
        referrerPolicy="no-referrer"
        src="/widget-frame.html"
        onLoad={(event) => {
          const frame = event.currentTarget.contentWindow;

          if (frame && !bridge.current) {
            const { port1, port2 } = new MessageChannel();

            bridge.current = connectFrame(port1, item, {
              merge,
              send,
              report,
              ran,
              download: (name, file, done) =>
                setOffer((waiting) => {
                  if (waiting) {
                    done(false);

                    return waiting;
                  }

                  return { name: cleanDownloadName(name), file, done };
                }),
              resized: setHeight,
            });
            frame.postMessage(item.html, "*", [port2]);
          }
        }}
      />
    </div>
  );
}
